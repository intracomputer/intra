package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type listedTask struct {
	ID, Title, State, Note, Lead, Project, By string
	Asks                                      bool
	Threads                                   []string
	Pulls                                     []struct {
		Number     int
		State, URL string
	}
	Happened []struct{ What string }
}

func (task listedTask) happened() []string {
	said := make([]string, len(task.Happened))
	for i, one := range task.Happened {
		said[i] = one.What
	}
	return said
}

func listTasks(h *engineHub) []listedTask {
	h.t.Helper()
	var list struct{ Tasks []listedTask }
	if err := json.Unmarshal(h.must("tasks.list", `{}`), &list); err != nil {
		h.t.Fatal(err)
	}
	return list.Tasks
}

func taskIn(h *engineHub, method, params string) listedTask {
	h.t.Helper()
	var out struct{ Task listedTask }
	if err := json.Unmarshal(h.must(method, params), &out); err != nil || out.Task.ID == "" {
		h.t.Fatalf("%s %s: %v", method, params, err)
	}
	return out.Task
}

// tasksUntil waits for the list to say so of one task, which it does by itself.
func tasksUntil(h *engineHub, id, what string, is func(listedTask) bool) listedTask {
	h.t.Helper()
	var found listedTask
	defer func() {
		if h.t.Failed() {
			h.t.Logf("the task: %+v", found)
		}
	}()
	until(h.t, "the list says "+what, func() bool {
		for _, task := range listTasks(h) {
			if task.ID == id {
				found = task
				return is(task)
			}
		}
		return false
	})
	return found
}

func tasksStarted(h *engineHub, task, more string) (listedTask, string) {
	h.t.Helper()
	var out struct {
		Task   listedTask
		Thread string
	}
	if err := json.Unmarshal(h.must("tasks.start", fmt.Sprintf(`{"task":%q%s}`, task, more)), &out); err != nil || out.Thread == "" {
		h.t.Fatalf("tasks.start: %v", err)
	}
	return out.Task, out.Thread
}

func addedTask(h *engineHub, title string) string {
	h.t.Helper()
	return taskIn(h, "tasks.add", fmt.Sprintf(`{"title":%q}`, title)).ID
}

// startTasksWorld is a real hub with Tasks and Code, whose gh is a stand-in: it cannot reach GitHub until the file
// `merged` is there, and then says the pull request is merged.
//
// On Linux a fifth running program is never answered (seen without Tasks too), so these keep to four: Tasks, Code, the
// agents and the terminal. Threads with no project need no git.
func startTasksWorld(t *testing.T, root, bin string) *engineHub {
	t.Helper()
	return startEngineHubAt(t, root, map[string][]string{"code": {"PATH=" + bin + ":/usr/bin:/bin"}},
		"plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
}

func standInGh(t *testing.T) string {
	t.Helper()
	bin := realTemp(t)
	script := `#!/bin/sh
case "$*" in
"api graphql"*) [ -f "` + bin + `/merged" ] || exit 1
  echo '{"data":{"pr0":{"byNumber":{"state":"MERGED","number":12,"url":"https://github.com/acme/app/pull/12","title":"T","headRefName":"feature","baseRefName":"main","createdAt":"2026-12-12T10:00:00Z"}}}}' ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// A task is written down and started, and from then on says by itself what its thread does: runs, asks, is answered,
// failed, ended. An open pull request holds it, and after a restart the list is the same.
func TestTasksFollowTheirThreads(t *testing.T) {
	t.Parallel()
	root, bin := t.TempDir(), standInGh(t)
	h := startTasksWorld(t, root, bin)

	asks := addedTask(h, "/question Sign-in is slow")
	if list := listTasks(h); len(list) != 1 || list[0].State != "todo" || list[0].By != "person" {
		t.Fatalf("a new task: %+v", list)
	}
	_, thread := tasksStarted(h, asks, `,"provider":"mock"`)
	task := tasksUntil(h, asks, "it asks", func(task listedTask) bool { return task.Asks })
	if task.State != "working" || task.Note != "Asks you: Which colour?" {
		t.Fatalf("a thread that asks: %+v", task)
	}
	row := asked(t, h, thread)
	answer(t, h, thread, row.Request.RequestID, fmt.Sprintf(`"answers":{%q:["Blue"]}`, row.Request.Questions[0].ID))
	task = tasksUntil(h, asks, "done", func(task listedTask) bool { return task.State == "done" })
	if task.Asks || task.Note != "" || !slices.Equal(task.happened(), []string{"You asked for it", "Thread started", "Asked you", "You answered", "Done"}) {
		t.Fatalf("answered and ended: %+v %v", task, task.happened())
	}

	// It goes on: the task is working again, without anybody saying so.
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/wait"}`, thread))
	tasksUntil(h, asks, "working again", func(task listedTask) bool { return task.State == "working" && !task.Asks })
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	tasksUntil(h, asks, "done again", func(task listedTask) bool { return task.State == "done" })

	fails := addedTask(h, "/error Out of credit.")
	tasksStarted(h, fails, `,"provider":"mock"`)
	task = tasksUntil(h, fails, "it stopped", func(task listedTask) bool { return task.Asks })
	if task.State != "working" || task.Note != "Stopped: Out of credit." {
		t.Fatalf("a thread that failed: %+v", task)
	}

	// A pull request linked to its thread holds a task that has ended. The link is kept as Code keeps one.
	pull := addedTask(h, "/wait Sign-out")
	_, third := tasksStarted(h, pull, `,"provider":"mock"`)
	tasksUntil(h, pull, "it works", func(task listedTask) bool { return task.State == "working" })
	link := fmt.Sprintf(`{"key":"links/%s","value":{"threadId":%q,"worktrees":[],"prs":[{"number":12,"title":"T","head":"feature","base":"main","worktree":null,"at":"2026-12-12T10:00:00Z","repository":"acme/app","url":null,"state":"open"}]}}`, third, third)
	if _, rerr := contractCaller(t, h.run)(realHubTrade(t, h.run, "code"), "data.set", link); rerr != nil {
		t.Fatalf("data.set: %+v", rerr)
	}
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, third))
	task = tasksUntil(h, pull, "its pull request", func(task listedTask) bool { return len(task.Pulls) == 1 })
	if task.State != "working" || task.Pulls[0].State != "open" || task.Pulls[0].Number != 12 {
		t.Fatalf("ended with a pull request open: %+v", task)
	}
	until(t, "the thread rests", func() bool { return standsAt(t, h, third).Thread.Status == "idle" })

	before := string(h.must("tasks.list", `{}`))
	h.run.Close()
	h = startTasksWorld(t, root, bin)
	tasksUntil(h, pull, "the same after a restart", func(listedTask) bool { return string(h.must("tasks.list", `{}`)) == before })
	h.run.Close()

	// Merged while the hub was down: the first look after a start says so.
	if err := os.WriteFile(filepath.Join(bin, "merged"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h = startTasksWorld(t, root, bin)
	task = tasksUntil(h, pull, "merged and done", func(task listedTask) bool { return task.State == "done" })
	if task.Pulls[0].State != "merged" || !slices.Contains(task.happened(), "Pull request #12 merged") {
		t.Fatalf("merged: %+v %v", task, task.happened())
	}
}

// A chat that rests when a task is joined to it did nothing for the task yet: the task is to do, and only what the chat
// does from then on moves it.
func TestATaskJoinedToAChatAtRestIsToDo(t *testing.T) {
	t.Parallel()
	h := startTasksWorld(t, t.TempDir(), standInGh(t))
	chat := mockChat(t, h, "/say Ready")
	until(t, "the chat rests", func() bool { return isIdle(t, h, chat) && strings.Contains(rowsOf(h, chat), "Ready") })
	broken := mockChat(t, h, "/error Out of credit.")
	until(t, "the other stopped", func() bool { return standsAt(t, h, broken).Thread.Status == "failed" })

	added := taskIn(h, "tasks.add", fmt.Sprintf(`{"title":"Launch at midday","thread":%q}`, chat))
	changed := taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"thread":%q}`, addedTask(h, "Write the post"), chat))
	stopped := taskIn(h, "tasks.add", fmt.Sprintf(`{"title":"Mend the clip","thread":%q}`, broken))
	for _, task := range []listedTask{added, changed, stopped} {
		if said := task.happened(); task.State != "todo" || task.Asks || len(said) != 2 || !strings.HasPrefix(said[1], "Joined to ") {
			t.Fatalf("joined to a chat at rest: %+v %v", task, said)
		}
	}

	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/wait"}`, chat))
	tasksUntil(h, added.ID, "it works", func(task listedTask) bool { return task.State == "working" })
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, chat))
	for _, task := range []listedTask{added, changed} {
		tasksUntil(h, task.ID, "done", func(task listedTask) bool { return task.State == "done" })
	}
	if left := tasksUntil(h, stopped.ID, "still to do", func(listedTask) bool { return true }); left.State != "todo" {
		t.Fatalf("the one whose chat did not go on: %+v", left)
	}
}

// What an agent may and may not do with the list, and what a lead starts, which gets a task by itself.
func TestTasksKeepAgentsToTheirPart(t *testing.T) {
	t.Parallel()
	h := startTasksWorld(t, t.TempDir(), standInGh(t))
	lead := mockChat(t, h, "hello")
	followUntilIdle(t, h, lead)
	// As tasks.lead keeps one.
	record := fmt.Sprintf(`{"key":"lead/%s","value":{"thread":%q,"all":false,"file":"/nowhere/lead.md","at":"2026-01-01T00:00:00Z"}}`, lead, lead)
	if _, rerr := contractCaller(t, h.run)(realHubTrade(t, h.run, "tasks"), "data.set", record); rerr != nil {
		t.Fatalf("data.set: %+v", rerr)
	}
	agent := bossOf(t, h, lead)
	made := func(tool, arguments string) listedTask {
		t.Helper()
		var out struct{ Task listedTask }
		if err := json.Unmarshal(toolAnswer(t, agent.tool(tool, arguments)), &out); err != nil {
			t.Fatal(err)
		}
		return out.Task
	}
	refused := func(tool, arguments, words string) {
		t.Helper()
		if raw := agent.tool(tool, arguments); !strings.Contains(raw, words) {
			t.Errorf("%s %s: %s, want %q", tool, arguments, raw, words)
		}
	}

	asked := made("tasks_add", `{"title":"Tidy the readme"}`)
	if asked.Lead != lead || asked.By != "agent" || asked.State != "todo" {
		t.Fatalf("a lead's own task: %+v", asked)
	}
	refused("tasks_change", fmt.Sprintf(`{"task":%q,"state":"dismissed"}`, asked.ID), "are the person")
	if done := made("tasks_change", fmt.Sprintf(`{"task":%q,"state":"done"}`, asked.ID)); done.State != "done" {
		t.Fatalf("done on a task with no thread: %+v", done)
	}

	offered := made("tasks_suggest", `{"title":"Sign-out is slow, too","why":"The same check runs there"}`)
	if again := made("tasks_suggest", `{"title":"sign out is slow TOO!","why":"Seen again"}`); again.ID != offered.ID || offered.State != "suggested" {
		t.Fatalf("the same suggestion twice: %+v and %+v", offered, again)
	}
	refused("tasks_start", fmt.Sprintf(`{"task":%q}`, offered.ID), "only suggested")
	refused("tasks_change", fmt.Sprintf(`{"task":%q,"state":"done"}`, offered.ID), "only suggested")
	refused("tasks_change", fmt.Sprintf(`{"task":%q,"title":"Something else"}`, offered.ID), "only suggested")
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"dismissed"}`, offered.ID))
	var after struct{ Dismissed bool }
	_ = json.Unmarshal(toolAnswer(t, agent.tool("tasks_suggest", `{"title":"Sign-out is slow too","why":"Still"}`)), &after)
	if !after.Dismissed || slices.ContainsFunc(listTasks(h), func(task listedTask) bool { return task.ID == offered.ID }) {
		t.Fatal("a dismissed suggestion came back")
	}
	// Undo gives it back whole, with why it was suggested; and its number is its project's letters, or T for none.
	if back := taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"suggested"}`, offered.ID)); back.State != "suggested" || back.Note != "The same check runs there" || !strings.Contains(back.ID, "-") {
		t.Fatalf("Undo of a dismissal: %+v", back)
	}
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"dismissed"}`, offered.ID))

	// Started by the lead without a task: it gets one, titled as the thread.
	toolAnswer(t, agent.tool("threads_start", `{"provider":"mock","cwd":null,"title":"Read the logs","text":"/wait"}`))
	var own listedTask
	until(t, "the lead's thread gets a task", func() bool {
		for _, task := range listTasks(h) {
			if task.By == "app" {
				own = task
				return true
			}
		}
		return false
	})
	if own.Title != "Read the logs" || own.Lead != lead || own.State != "working" || len(own.Threads) != 1 {
		t.Fatalf("the app's task: %+v", own)
	}
	refused("tasks_change", fmt.Sprintf(`{"task":%q,"state":"done"}`, own.ID), "Send the thread on")

	// Started for a task: under the lead, and only the one task.
	task := made("tasks_add", `{"title":"/wait Faster sign-in"}`)
	var started struct{ Thread string }
	if err := json.Unmarshal(toolAnswer(t, agent.tool("tasks_start", fmt.Sprintf(`{"task":%q}`, task.ID))), &started); err != nil || started.Thread == "" {
		t.Fatalf("tasks_start: %v", err)
	}
	var under struct{ Thread struct{ LeadID string } }
	_ = json.Unmarshal(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, started.Thread)), &under)
	if under.Thread.LeadID != lead {
		t.Fatalf("the thread is under %q, not its lead", under.Thread.LeadID)
	}
	tasksUntil(h, task.ID, "it works", func(task listedTask) bool { return task.State == "working" })
	if mine := listTasks(h); len(mine) != 3 {
		t.Fatalf("one ask, one task: %+v", mine)
	}

	// A thread that is deleted takes its task back to do.
	h.must("threads.delete", fmt.Sprintf(`{"threadId":%q}`, started.Thread))
	tasksUntil(h, task.ID, "to do again", func(task listedTask) bool { return task.State == "todo" && len(task.Threads) == 0 })
}
