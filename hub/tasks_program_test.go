package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type listedTask struct {
	ID, Title, State, Note, Lead, Project, By, Parent string
	Threads                                           []string
	Pulls                                             []struct {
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

// staysAt looks for a while: the task must not move.
func staysAt(h *engineHub, id, state string) {
	h.t.Helper()
	if watchFor(time.Second, func() bool {
		return slices.ContainsFunc(listTasks(h), func(task listedTask) bool { return task.ID == id && (task.State != state || task.Note != "") })
	}) {
		h.t.Fatalf("it moved from %s by itself: %+v", state, listTasks(h))
	}
}

func linkPull(h *engineHub, thread string) {
	h.t.Helper()
	link := fmt.Sprintf(`{"key":"links/%s","value":{"threadId":%q,"worktrees":[],"prs":[{"number":12,"title":"T","head":"feature","base":"main","worktree":null,"at":"2026-12-12T10:00:00Z","repository":"acme/app","url":null,"state":"open"}]}}`, thread, thread)
	if _, rerr := contractCaller(h.t, h.run)(realHubTrade(h.t, h.run, "code"), "data.set", link); rerr != nil {
		h.t.Fatalf("data.set: %+v", rerr)
	}
}

// A task's state is its own: its thread runs, asks, is answered, ends, fails or is deleted, and its pull request is merged,
// and none of that moves it. What the pull request does is said on its link.
func TestTasksKeepTheirStateWhateverTheirThreadsDo(t *testing.T) {
	t.Parallel()
	root, bin := t.TempDir(), standInGh(t)
	h := startTasksWorld(t, root, bin)

	asks := addedTask(h, "/question Sign-in is slow")
	_, thread := tasksStarted(h, asks, `,"provider":"mock"`)
	row := asked(t, h, thread)
	staysAt(h, asks, "working")
	answer(t, h, thread, row.Request.RequestID, fmt.Sprintf(`"answers":{%q:["Blue"]}`, row.Request.Questions[0].ID))
	until(t, "the thread rests", func() bool { return standsAt(t, h, thread).Thread.Status == "idle" })
	staysAt(h, asks, "working")

	// Set by hand it stays set, however the thread goes on.
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"todo"}`, asks))
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/wait"}`, thread))
	staysAt(h, asks, "todo")
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	staysAt(h, asks, "todo")

	fails := addedTask(h, "/error Out of credit.")
	_, second := tasksStarted(h, fails, `,"provider":"mock"`)
	until(t, "it stopped", func() bool { return standsAt(t, h, second).Thread.Status == "failed" })
	staysAt(h, fails, "working")

	pull := addedTask(h, "/wait Sign-out")
	_, third := tasksStarted(h, pull, `,"provider":"mock"`)
	linkPull(h, third)
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, third))
	task := tasksUntil(h, pull, "its pull request", func(task listedTask) bool { return len(task.Pulls) == 1 })
	if task.State != "working" || task.Pulls[0].State != "open" || task.Pulls[0].Number != 12 {
		t.Fatalf("ended with a pull request open: %+v", task)
	}
	until(t, "the thread rests", func() bool { return standsAt(t, h, third).Thread.Status == "idle" })

	before := string(h.must("tasks.list", `{}`))
	h.run.Close()
	h = startTasksWorld(t, root, bin)
	tasksUntil(h, pull, "the same after a restart", func(listedTask) bool { return string(h.must("tasks.list", `{}`)) == before })
	h.run.Close()

	// Merged while the hub was down: the first look after a start says so, on the link alone.
	if err := os.WriteFile(filepath.Join(bin, "merged"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h = startTasksWorld(t, root, bin)
	task = tasksUntil(h, pull, "merged", func(task listedTask) bool { return task.Pulls[0].State == "merged" })
	if task.State != "working" || !slices.Contains(task.happened(), "Pull request #12 merged") {
		t.Fatalf("merged: %+v %v", task, task.happened())
	}

	h.must("threads.delete", fmt.Sprintf(`{"threadId":%q}`, third))
	task = tasksUntil(h, pull, "without its thread", func(task listedTask) bool { return len(task.Threads) == 0 })
	if task.State != "working" {
		t.Fatalf("a deleted thread moved it: %+v", task)
	}
}

// A link is only a link: two threads on two tasks, each on both, and unlinked again. A chat that leads or rests moves nothing.
func TestTasksAndThreadsAreOnlyLinked(t *testing.T) {
	t.Parallel()
	h := startTasksWorld(t, t.TempDir(), standInGh(t))
	chat := mockChat(t, h, "/say Ready")
	until(t, "the chat rests", func() bool { return isIdle(t, h, chat) && strings.Contains(rowsOf(h, chat), "Ready") })
	other := mockChat(t, h, "/wait")

	first := taskIn(h, "tasks.add", fmt.Sprintf(`{"title":"Launch at midday","thread":%q}`, chat))
	second := addedTask(h, "Write the post")
	for _, params := range []string{
		fmt.Sprintf(`{"task":%q,"thread":%q}`, first.ID, other),
		fmt.Sprintf(`{"task":%q,"thread":%q}`, second, chat),
		fmt.Sprintf(`{"task":%q,"thread":%q}`, second, other),
	} {
		taskIn(h, "tasks.change", params)
	}
	for _, task := range listTasks(h) {
		if task.State != "todo" || !slices.Equal(task.Threads, []string{chat, other}) && !slices.Equal(task.Threads, []string{other, chat}) {
			t.Fatalf("two threads on two tasks: %+v", task)
		}
	}
	left := taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"unlink":%q}`, second, chat))
	if !slices.Equal(left.Threads, []string{other}) || left.State != "todo" {
		t.Fatalf("unlinked: %+v", left)
	}
	back := taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"thread":%q}`, second, chat))
	if len(back.Threads) != 2 {
		t.Fatalf("linked again: %+v", back)
	}
}

// makeLead keeps that chat as a lead, as tasks.lead keeps one.
func makeLead(t *testing.T, h *engineHub, lead string) {
	t.Helper()
	record := fmt.Sprintf(`{"key":"lead/%s","value":{"thread":%q,"all":false,"file":"/nowhere/lead.md","at":"2026-01-01T00:00:00Z"}}`, lead, lead)
	if _, rerr := contractCaller(t, h.run)(realHubTrade(t, h.run, "tasks"), "data.set", record); rerr != nil {
		t.Fatalf("data.set: %+v", rerr)
	}
}

// What an agent may and may not do with the list. A thread a lead starts gets no task by itself.
func TestTasksKeepAgentsToTheirPart(t *testing.T) {
	t.Parallel()
	h := startTasksWorld(t, t.TempDir(), standInGh(t))
	lead := mockChat(t, h, "hello")
	followUntilIdle(t, h, lead)
	makeLead(t, h, lead)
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
	refused("tasks_change", fmt.Sprintf(`{"task":%q,"state":"suggested"}`, asked.ID), "are the person")
	// What the person was shown before an agent changed its words doesn't start as something else.
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"body":"And push it"}`, asked.ID))
	if _, rerr := h.raw("tasks.start", fmt.Sprintf(`{"task":%q,"shown":"Tidy the readme\n","provider":"mock"}`, asked.ID)); rerr == nil || !strings.Contains(fmt.Sprintf("%+v", rerr), "read them again") {
		t.Fatalf("started as what it no longer says: %+v", rerr)
	}

	offered := made("tasks_suggest", `{"title":"Sign-out is slow, too","why":"The same check runs there"}`)
	if again := made("tasks_suggest", `{"title":"sign out is slow TOO!","why":"Seen again"}`); again.ID != offered.ID || offered.State != "suggested" {
		t.Fatalf("the same suggestion twice: %+v and %+v", offered, again)
	}
	refused("tasks_start", fmt.Sprintf(`{"task":%q}`, offered.ID), "only suggested")
	refused("tasks_suggest", `{"title":"Tidy up","why":"It is a mess","project":"/work/intra\n\n\nx"}`, "on one line")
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

	// Started by the lead without a task: it gets none.
	toolAnswer(t, agent.tool("threads_start", `{"provider":"mock","cwd":null,"title":"Read the logs","text":"/wait"}`))
	if watchFor(3*time.Second, func() bool { return len(listTasks(h)) != 1 }) {
		t.Fatalf("a lead's thread got a task: %+v", listTasks(h))
	}

	// Started for a task: under the lead, linked to it, and in progress.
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
	if !strings.Contains(rowsOf(h, started.Thread), "This is task "+task.ID) {
		t.Errorf("the thread is not told to keep its task true: %s", rowsOf(h, started.Thread))
	}
	// An agent sets To do, In progress and Done, with a thread on it or not.
	for _, state := range []string{"done", "todo", "working", "done"} {
		if set := made("tasks_change", fmt.Sprintf(`{"task":%q,"state":%q}`, task.ID, state)); set.State != state || len(set.Threads) != 1 {
			t.Fatalf("an agent set %s: %+v", state, set)
		}
	}
	staysAt(h, task.ID, "done")
}

// A sub-issue is a task with a parent. A circle is refused, however deep; a dismissed parent leaves its sub-issues by
// themselves, and Undo gives the whole back; its parent neither closes nor opens by itself.
func TestATaskHasSubIssues(t *testing.T) {
	t.Parallel()
	h := startTasksWorld(t, t.TempDir(), standInGh(t))
	top := addedTask(h, "Phone app")
	under := func(title, parent string) string {
		t.Helper()
		made := taskIn(h, "tasks.add", fmt.Sprintf(`{"title":%q,"parent":%q}`, title, parent))
		if made.Parent != parent {
			t.Fatalf("%s is part of %q", title, made.Parent)
		}
		return made.ID
	}
	one, two, three := under("one", top), under("two", top), under("three", top)
	deep := under("deep", one)
	for _, circle := range [][2]string{{top, top}, {top, one}, {top, deep}, {one, deep}} {
		if _, said := h.mustErr("tasks.change", fmt.Sprintf(`{"task":%q,"parent":%q}`, circle[0], circle[1])); !strings.Contains(said, "can't be part of itself") {
			t.Errorf("%v: %s", circle, said)
		}
	}
	if _, said := h.mustErr("tasks.add", `{"title":"x","parent":"T-999"}`); !strings.Contains(said, "no task") {
		t.Errorf("a parent that is not there: %s", said)
	}

	stand := func(want ...string) {
		t.Helper()
		got := []string{}
		for _, task := range listTasks(h) {
			if task.Parent == top && task.State == "todo" {
				got = append(got, task.Title)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("sub-issues: %v, not %v", got, want)
		}
	}
	// The first one first.
	stand("one", "two", "three")
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"before":%q}`, three, one))
	stand("three", "one", "two")
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"before":""}`, three))
	stand("one", "two", "three")
	// Among its parent's, whatever their state.
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"done"}`, two))
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"before":%q}`, three, two))
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"todo"}`, two))
	stand("one", "three", "two")
	if _, said := h.mustErr("tasks.change", fmt.Sprintf(`{"task":%q,"before":%q}`, deep, two)); !strings.Contains(said, "no sub-issue") {
		t.Errorf("before one of another parent: %s", said)
	}

	for _, id := range []string{one, two, three} {
		taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"done"}`, id))
	}
	staysAt(h, top, "todo")

	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"dismissed"}`, top))
	for _, task := range listTasks(h) {
		if task.ID == one && task.Parent != "" || task.ID == deep && task.Parent != one {
			t.Fatalf("under a dismissed parent: %+v", task)
		}
	}
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"state":"todo"}`, top))
	if back := tasksUntil(h, one, "its parent again", func(listedTask) bool { return true }); back.Parent != top {
		t.Fatalf("Undo of the parent's dismissal: %+v", back)
	}
	if left := taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"parent":""}`, one)); left.Parent != "" {
		t.Fatalf("by itself: %+v", left)
	}
}

// A data folder from an app that worked states out: every task keeps its state, and what waited for a lead is told once.
func TestATaskKeptBeforeOpensAsItWas(t *testing.T) {
	t.Parallel()
	root, bin := t.TempDir(), standInGh(t)
	h := startTasksWorld(t, root, bin)
	lead := mockChat(t, h, "/say Ready")
	until(t, "the lead is ready", func() bool { return isIdle(t, h, lead) && strings.Contains(rowsOf(h, lead), "Ready") })
	h.must("tasks.lead", fmt.Sprintf(`{"thread":%q,"on":true}`, lead))
	done := mockChat(t, h, "/say Fixed it")
	until(t, "the thread rests", func() bool { return isIdle(t, h, done) && strings.Contains(rowsOf(h, done), "Fixed it") })
	set := func(key, value string) {
		t.Helper()
		params := fmt.Sprintf(`{"key":%q,"value":%s}`, key, value)
		if _, rerr := contractCaller(t, h.run)(realHubTrade(t, h.run, "tasks"), "data.set", params); rerr != nil {
			t.Fatalf("data.set: %+v", rerr)
		}
	}
	states := map[string]string{"T-1": "todo", "T-2": "working", "T-3": "done", "T-4": "suggested", "T-5": "working"}
	for id, state := range states {
		asks, note, threads := false, "", "[]"
		if id == "T-5" {
			asks, note = true, "Asks you: which colour?"
		}
		if id == "T-3" {
			threads = fmt.Sprintf(`[%q]`, done)
		}
		set("task/"+id, fmt.Sprintf(`{"id":%q,"title":"Kept %s","body":"","state":%q,"asks":%t,"note":%q,"when":"","lead":%q,"project":"","threads":%s,"pulls":[],"by":"app","at":"2026-12-01T09:00:00Z","changedAt":"2026-12-01T09:00:00Z","happened":[{"at":"2026-12-01T09:00:00Z","kind":"asked","what":"Asked you"}]}`, id, id, state, asks, note, lead, threads))
	}
	set("wake/"+lead, fmt.Sprintf(`{"news":[{"task":"T-3","what":"done","pull":0,"at":%d}]}`, time.Now().UnixMilli()))
	h.run.Close()

	h = startLeads(t, root)
	if !watchFor(15*time.Second, func() bool { return len(wakesOf(t, h, lead)) > 0 }) {
		t.Fatal("what waited was not told")
	}
	if told := wakesOf(t, h, lead)[0].Data.Text; !strings.Contains(told, "[thread "+done+"] finished.") || !strings.Contains(told, "Fixed it") {
		t.Errorf("told: %s", told)
	}
	if watchFor(3*time.Second, func() bool { return len(wakesOf(t, h, lead)) != 1 }) {
		t.Error("told twice")
	}
	kept := listTasks(h)
	if len(kept) != len(states) {
		t.Fatalf("kept: %+v", kept)
	}
	for _, task := range kept {
		if task.State != states[task.ID] {
			t.Errorf("%s was %s and is %s", task.ID, states[task.ID], task.State)
		}
	}
}

// The person puts what is to do in an order of their own and gives a task to another lead; its threads stay where they are. An agent may not.
func TestThePersonOrdersTasksAndGivesThemAway(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	h := startTasksWorld(t, folder, standInGh(t))
	leads := []string{mockChat(t, h, "hello"), mockChat(t, h, "hello")}
	for _, lead := range leads {
		followUntilIdle(t, h, lead)
		h.must("tasks.lead", fmt.Sprintf(`{"thread":%q,"on":true}`, lead))
	}
	ids := map[string]string{}
	for _, title := range []string{"one", "two", "three", "four"} {
		ids[title] = taskIn(h, "tasks.add", fmt.Sprintf(`{"title":%q,"lead":%q}`, title, leads[0])).ID
	}
	stand := func(want string) {
		t.Helper()
		titles := []string{}
		for _, task := range listTasks(h) {
			if task.State == "todo" {
				titles = append(titles, task.Title)
			}
		}
		if got := strings.Join(titles, " "); got != want {
			t.Fatalf("to do: %s, not %s", got, want)
		}
	}
	over := func(title, before string) {
		t.Helper()
		taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"before":%q}`, ids[title], ids[before]))
	}
	stand("four three two one")
	over("one", "three")
	stand("four one three two")
	over("four", "")
	stand("one three two four")
	over("two", "one")
	stand("two one three four")
	// The same gap again and again: there is always room.
	for range 25 {
		over("three", "one")
		over("two", "one")
	}
	stand("three two one four")
	ids["five"] = taskIn(h, "tasks.add", `{"title":"five"}`).ID
	stand("five three two one four")

	var started struct{ Thread string }
	// The stand-in agent works on only when these are its first words.
	taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"title":"/wait one"}`, ids["one"]))
	if err := json.Unmarshal(h.must("tasks.start", fmt.Sprintf(`{"task":%q}`, ids["one"])), &started); err != nil {
		t.Fatal(err)
	}
	stands := func() string {
		var at struct{ Thread struct{ LeadID string } }
		_ = json.Unmarshal(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, started.Thread)), &at)
		return at.Thread.LeadID
	}
	if at := stands(); at != leads[0] {
		t.Fatalf("started under %q", at)
	}
	for _, to := range []string{leads[1], leads[0], ""} {
		if given := taskIn(h, "tasks.change", fmt.Sprintf(`{"task":%q,"lead":%q}`, ids["one"], to)); given.Lead != to || given.State != "working" {
			t.Fatalf("given to %q: %+v", to, given)
		}
		if at := stands(); at != leads[0] {
			t.Fatalf("its thread is linked to it and stays where it is, not under %q", at)
		}
	}

	for params, why := range map[string]string{
		fmt.Sprintf(`{"task":%q,"lead":%q}`, ids["two"], started.Thread): "is no lead",
		fmt.Sprintf(`{"task":%q,"before":%q}`, ids["two"], ids["one"]):   "is not to do",
		fmt.Sprintf(`{"task":%q,"before":""}`, ids["one"]):               "only tasks to do",
	} {
		if _, said := h.mustErr("tasks.change", params); !strings.Contains(said, why) {
			t.Errorf("%s: %s", params, said)
		}
	}
	agent := bossOf(t, h, leads[0])
	for _, params := range []string{fmt.Sprintf(`{"task":%q,"lead":%q}`, ids["two"], leads[1]), fmt.Sprintf(`{"task":%q,"before":""}`, ids["two"])} {
		if raw := agent.tool("tasks_change", params); !strings.Contains(raw, "are the person") {
			t.Errorf("an agent did %s: %s", params, raw)
		}
	}
	stand("five three two four")

	// It is kept.
	h.run.Close()
	h = startTasksWorld(t, folder, standInGh(t))
	stand("five three two four")
}
