package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"

	terminalset "intra/contract/generated/terminal"
)

// A removed project takes the chats that are named to the archive, and nothing of those runs on: no shell, and no
// room of their browser scripts. Every other chat goes on, also one of the same project.
func TestARemovedProjectArchivesItsChatsAndEndsWhatRanInThem(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	waitForRoute(t, env.run, "browser.agent-activity")
	h := &engineHub{t: t, run: env.run}
	start := func(title, folder string) string {
		return startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"title":%q,"text":"/stream 3"}`, folder, title)))
	}
	// A chat whose agent gives a task to another, in a chat of its own.
	withChild := func(title, folder string) (parent, child string) {
		parent = start(title, folder)
		return parent, bossOf(t, h, parent).delegate("Child", "/stream 1").ChildThreadID
	}
	parent, child := withChild("With a child", env.project)
	elsewhere, stays := withChild("Elsewhere", t.TempDir())
	loose := start("Loose", env.project)
	until(t, "the chats are idle", func() bool {
		return isIdle(t, h, parent) && isIdle(t, h, loose) && isIdle(t, h, child) && isIdle(t, h, stays) && isIdle(t, h, elsewhere)
	})

	browser := env.run.Programs.Program("browser", "routes").PID()
	rooms := func() (count int) {
		out, _ := exec.Command("/bin/ps", "-axo", "ppid=,command=").Output()
		for line := range strings.Lines(string(out)) {
			if fields := strings.Fields(line); fields[0] == strconv.Itoa(browser) && strings.Contains(line, "script-room") {
				count++
			}
		}
		return count
	}
	shells := map[string]int{}
	for _, chat := range []string{parent, loose, child, elsewhere, stays} {
		id := shellOf(chat)
		h.must(terminalset.RouteTerminalStart, fmt.Sprintf(`{"id":%q,"cwd":%q}`, id, env.project))
		h.must(terminalset.RouteTerminalWrite, fmt.Sprintf(`{"id":%q,"text":"echo pid=$$.\n"}`, id))
		until(t, "the shell says its pid", func() bool {
			var out terminalset.TerminalReadOutput
			_ = json.Unmarshal(h.must(terminalset.RouteTerminalRead, fmt.Sprintf(`{"id":%q,"after":0}`, id)), &out)
			if found := regexp.MustCompile(`pid=(\d+)\.`).FindStringSubmatch(out.Text); found != nil {
				shells[chat], _ = strconv.Atoi(found[1])
			}
			return shells[chat] > 0
		})
		if text, failed := runScript(t, env.run, env.run.book.IssueThreadAgent(chat), `1`); failed {
			t.Fatalf("a script: %s", text)
		}
	}
	if got := rooms(); got != 5 {
		t.Fatalf("%d rooms, not one for each chat", got)
	}

	var listed struct {
		Projects []struct{ ID, WorkspaceRoot string }
	}
	project := func() string {
		listed.Projects = nil
		if err := json.Unmarshal(h.must("projects.list", `{}`), &listed); err != nil {
			t.Fatal(err)
		}
		for _, one := range listed.Projects {
			if strings.HasSuffix(one.WorkspaceRoot, env.project) {
				return one.ID
			}
		}
		return ""
	}
	id := project()
	if id == "" {
		t.Fatalf("no project at %s: %+v", env.project, listed.Projects)
	}
	out := string(h.must("projects.remove", fmt.Sprintf(`{"commandId":"remove","projectId":%q,"threadIds":[%q]}`, id, parent)))
	if !strings.Contains(out, fmt.Sprintf(`"threadIds":[%q]`, parent)) {
		t.Fatalf("what went: %s", out)
	}

	if left := project(); left != "" {
		t.Error("the project is still listed")
	}
	if !isArchived(t, h, parent) {
		t.Error("the chat that stood in it is not in the archive")
	}
	until(t, "its shell is gone", func() bool { return syscall.Kill(shells[parent], 0) != nil })
	until(t, "only the other chats' rooms are left", func() bool { return rooms() == 4 })
	for _, chat := range []string{loose, child, elsewhere, stays} {
		if isArchived(t, h, chat) || syscall.Kill(shells[chat], 0) != nil {
			t.Errorf("another chat or its shell went too: %s", chat)
		}
	}
	// Its folder opened again has the same project back.
	if back := string(h.must("projects.open", fmt.Sprintf(`{"workspaceRoot":%q}`, env.project))); !strings.Contains(back, id) || project() != id {
		t.Errorf("opened again: %s", back)
	}
}

func isArchived(t *testing.T, h *engineHub, chat string) bool {
	t.Helper()
	var out struct {
		Threads []struct {
			ID       string `json:"id"`
			Archived bool   `json:"archived"`
		} `json:"threads"`
	}
	if err := json.Unmarshal(h.must("threads.list", `{}`), &out); err != nil {
		t.Fatal(err)
	}
	for _, one := range out.Threads {
		if one.ID == chat {
			return one.Archived
		}
	}
	t.Fatalf("no chat %s", chat)
	return false
}

// Removing a project takes no worktree with it, whatever is in it, and changes nothing in the project's own folder; one
// chat at work keeps the project and every chat of it as they were.
func TestARemovedProjectLeavesEveryFileWhereItIs(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	project := tempFolder(t)
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	writeTree(t, project, map[string]string{"a.txt": "one\n", ".gitignore": ".env\n"})
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")
	writeTree(t, project, map[string]string{"mine.txt": "not committed\n"})

	start := func(params string) (chat, folder string) {
		t.Helper()
		var made struct{ Thread struct{ ID, Cwd string } }
		raw := h.must("threads.start", params)
		if err := json.Unmarshal(raw, &made); err != nil || made.Thread.ID == "" {
			t.Fatalf("threads.start: %s (%v)", raw, err)
		}
		return made.Thread.ID, made.Thread.Cwd
	}
	clean, cleanTree := start(fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/clean"},"title":"Clean"}`, project))
	dirty, dirtyTree := start(fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/dirty"},"title":"Dirty"}`, project))
	writeTree(t, dirtyTree, map[string]string{"draft.txt": "not committed\n", ".env": "KEY=made-up\n"})
	busy, _ := start(fmt.Sprintf(`{"provider":"mock","cwd":%q,"title":"Busy","text":"/stream 200"}`, project))

	var listed struct {
		Projects []struct{ ID, WorkspaceRoot string }
	}
	if err := json.Unmarshal(h.must("projects.list", `{}`), &listed); err != nil || len(listed.Projects) != 1 {
		t.Fatalf("projects.list: %+v (%v)", listed, err)
	}
	id := listed.Projects[0].ID
	whole := func(when string) {
		t.Helper()
		for _, file := range []string{
			filepath.Join(project, "a.txt"), filepath.Join(project, "mine.txt"), filepath.Join(cleanTree, "a.txt"),
			filepath.Join(dirtyTree, "a.txt"), filepath.Join(dirtyTree, "draft.txt"), filepath.Join(dirtyTree, ".env"),
		} {
			if !exists(file) {
				t.Errorf("%s: %s is gone", when, file)
			}
		}
	}

	if _, msg := h.mustErr("projects.remove", fmt.Sprintf(`{"commandId":"r1","projectId":%q,"threadIds":[%q,%q,%q]}`, id, clean, dirty, busy)); !strings.Contains(msg, "“Busy” is still at work") {
		t.Fatalf("with a chat at work: %q", msg)
	}
	if isArchived(t, h, clean) || isArchived(t, h, dirty) || !strings.Contains(string(h.must("projects.list", `{}`)), fmt.Sprintf(`"projects":[{"id":%q`, id)) {
		t.Fatal("a refused removal changed something")
	}
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, busy))
	until(t, "the busy chat rests", func() bool { return isIdle(t, h, busy) })

	h.must("projects.remove", fmt.Sprintf(`{"commandId":"r2","projectId":%q,"threadIds":[%q,%q]}`, id, clean, dirty))
	if !isArchived(t, h, clean) || !isArchived(t, h, dirty) || isArchived(t, h, busy) {
		t.Fatal("not exactly the named chats are in the archive")
	}
	whole("removed")
	for _, chat := range []string{clean, dirty} {
		if out := string(h.must("threads.archive", fmt.Sprintf(`{"threadId":%q,"archived":false}`, chat))); strings.Contains(out, "worktreeMissing") {
			t.Errorf("brought back: %s", out)
		}
	}
	whole("brought back")
}
