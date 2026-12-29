package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// A thread's worktree starts from the picked base; with none, from the checkout's HEAD, as an
// agent starting a helper on its own branch expects, unless the default branch is asked for. A
// reused worktree that moved since the pick starts nothing.
func TestANewWorktreeStartsFromThePickedBase(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	commit := func(name string) string {
		writeTree(t, project, map[string]string{name + ".txt": name + "\n"})
		gitRun(t, project, "add", "-A")
		gitRun(t, project, "commit", "-qm", name)
		return gitRun(t, project, "rev-parse", "HEAD")
	}
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	main := commit("main")
	gitRun(t, project, "switch", "-q", "-c", "release")
	release := commit("release")
	gitRun(t, project, "switch", "-q", "-c", "work", "main")
	work := commit("work")

	started := func(method, params string) string {
		var out struct {
			Thread struct {
				Cwd string `json:"cwd"`
			} `json:"thread"`
		}
		raw := h.must(method, params)
		if err := json.Unmarshal(raw, &out); err != nil || out.Thread.Cwd == "" {
			t.Fatalf("%s: %s (%v)", method, raw, err)
		}
		return out.Thread.Cwd
	}
	picked := started("code.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"workspace":"worktree","base":"release","title":"Picked"}`, project))
	if at := gitRun(t, picked, "rev-parse", "HEAD"); at != release {
		t.Fatalf("a picked base: %s, want release %s", at, release)
	}
	asked := started("code.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"workspace":"worktree","fromDefaultBranch":true,"title":"Default"}`, project))
	if at := gitRun(t, asked, "rev-parse", "HEAD"); at != main {
		t.Fatalf("the default branch asked for: %s, want %s", at, main)
	}
	helper := started("code.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"workspace":"worktree","title":"Helper"}`, project))
	if at := gitRun(t, helper, "rev-parse", "HEAD"); at != work {
		t.Fatalf("code.start with no base: %s, want HEAD %s", at, work)
	}
	direct := started("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/helper"},"title":"Helper"}`, project))
	if at := gitRun(t, direct, "rev-parse", "HEAD"); at != work {
		t.Fatalf("threads.start with no base: %s, want HEAD %s", at, work)
	}

	branch := gitRun(t, picked, "branch", "--show-current")
	gitRun(t, picked, "switch", "-q", "-c", "hotfix")
	moved := fmt.Sprintf(`{"provider":"mock","cwd":%q,"expectBranch":%q,"title":"Reuse"}`, picked, branch)
	if code, msg := h.mustErr("threads.start", moved); code == 0 || !strings.Contains(msg, "worktree_moved: hotfix") {
		t.Fatalf("a moved worktree: %d %q", code, msg)
	}
	if cwd := started("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"expectBranch":"hotfix","title":"Reuse"}`, picked)); cwd != picked {
		t.Fatalf("reuse starts in %s, want %s", cwd, picked)
	}
}

// A PR thread's push either moves the PR's branch or fails, whatever push.default says: it
// never reports success after pushing its own pr/N branch beside the PR.
func TestAPrWorktreePushMovesThePrOrFails(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	remote, project := filepath.Join(base, "remote.git"), filepath.Join(base, "app")
	gitRun(t, base, "init", "-q", "--bare", "-b", "main", remote)
	writeTree(t, remote, map[string]string{"intra-prs.json": `{"prs":[{"number":7,"title":"Resume","head":"feature","base":"main"}]}`})
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")
	gitRun(t, project, "remote", "add", "origin", remote)
	gitRun(t, project, "push", "-q", "origin", "main", "main:feature")

	var opened struct {
		Thread struct {
			ID  string `json:"id"`
			Cwd string `json:"cwd"`
		} `json:"thread"`
	}
	raw := h.must("code.pr-open", fmt.Sprintf(`{"cwd":%q,"number":7,"provider":"mock"}`, project))
	if err := json.Unmarshal(raw, &opened); err != nil || opened.Thread.Cwd == "" {
		t.Fatalf("code.pr-open: %s (%v)", raw, err)
	}
	writeTree(t, opened.Thread.Cwd, map[string]string{"fix.txt": "fix\n"})
	gitRun(t, opened.Thread.Cwd, "add", "-A")
	gitRun(t, opened.Thread.Cwd, "commit", "-qm", "fix")
	push := fmt.Sprintf(`{"cwd":%q}`, opened.Thread.Cwd)
	before := gitRun(t, remote, "rev-parse", "feature")
	for _, mode := range []string{"simple", "current", "matching", "nothing"} {
		gitRun(t, project, "config", "push.default", mode)
		if out, rerr := h.raw("git.push", push); rerr == nil {
			t.Fatalf("push.default=%s: push claimed success: %s", mode, out)
		}
		if heads := gitRun(t, remote, "for-each-ref", "--format=%(refname:short)", "refs/heads"); heads != "feature\nmain" {
			t.Fatalf("push.default=%s left %q on the remote", mode, heads)
		}
		if at := gitRun(t, remote, "rev-parse", "feature"); at != before {
			t.Fatalf("push.default=%s moved the PR", mode)
		}
	}
	gitRun(t, project, "config", "push.default", "upstream")
	h.must("git.push", push)
	if at := gitRun(t, remote, "rev-parse", "feature"); at != gitRun(t, opened.Thread.Cwd, "rev-parse", "HEAD") {
		t.Fatalf("push.default=upstream did not update the PR")
	}

	thread := fmt.Sprintf(`{"threadId":%q}`, opened.Thread.ID)
	writeTree(t, opened.Thread.Cwd, map[string]string{"new.txt": "brand new\n"})
	diff := string(h.must("code.pr-diff", thread))
	for _, want := range []string{`"path":"fix.txt"`, `"path":"new.txt"`, "+brand new"} {
		if !strings.Contains(diff, want) {
			t.Fatalf("code.pr-diff without %s: %s", want, diff)
		}
	}
	if staged := gitRun(t, opened.Thread.Cwd, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("reading the PR diff staged %q", staged)
	}
	h.must("code.pr-comment", fmt.Sprintf(`{"threadId":%q,"path":"fix.txt","line":1,"body":"why"}`, opened.Thread.ID))
	h.must("code.pr-act", fmt.Sprintf(`{"threadId":%q,"action":"push"}`, opened.Thread.ID))
	if at := gitRun(t, remote, "rev-parse", "feature"); at != gitRun(t, opened.Thread.Cwd, "rev-parse", "HEAD") {
		t.Fatalf("Push fix did not move the PR")
	}
	if subject := gitRun(t, remote, "log", "-1", "--format=%s", "feature"); subject != "Address review comments on PR #7" {
		t.Fatalf("Push fix committed %q", subject)
	}

	// An agent opens a pull request with its own chat's permission, so its chat may message the new one.
	asks := startedIn(t, h.must("threads.start", `{"provider":"mock","cwd":null,"title":"Asks","permission":"ask"}`))
	agent := chatToken(t, h, asks)
	reviewed, rerr := contractCaller(t, h.run)(agent, "code.pr-open", fmt.Sprintf(`{"cwd":%q,"number":7,"provider":"mock"}`, project))
	if rerr != nil {
		t.Fatalf("an agent's code.pr-open: %+v", *rerr)
	}
	toolAnswer(t, toolAs(t, h, agent, "threads_send", fmt.Sprintf(`{"threadId":%q,"text":"/say hi"}`, startedIn(t, reviewed))))

	clone := fmt.Sprintf(`{"url":%q,"parent":%q,"name":"copy"}`, remote, base)
	h.must("code.clone", clone)
	if at := gitRun(t, filepath.Join(base, "copy"), "rev-parse", "--abbrev-ref", "HEAD"); at != "main" {
		t.Fatalf("the clone is on %q", at)
	}
	if _, msg := h.mustErr("code.clone", clone); !strings.Contains(msg, "already exists") {
		t.Fatalf("cloning over a folder: %q", msg)
	}
	if _, msg := h.mustErr("code.clone", fmt.Sprintf(`{"url":%q,"parent":%q,"name":"gone"}`, base+"/nowhere", base)); !strings.HasPrefix(msg, "git clone: ") {
		t.Fatalf("a failed clone: %q", msg)
	}
	if _, err := os.Stat(filepath.Join(base, "gone")); !os.IsNotExist(err) {
		t.Fatalf("a failed clone left a folder: %v", err)
	}
}

func gitRunStdin(t *testing.T, dir, stdin string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// A thread's worktree goes with it when archived, unless its work is not safe or another thread
// works there; archiving again retries.
func TestArchivingAThreadRemovesOnlyASafeWorktree(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")

	dest := ""
	start := func(params string) string {
		var out struct {
			Thread struct {
				ID  string `json:"id"`
				Cwd string `json:"cwd"`
			} `json:"thread"`
		}
		raw := h.must("threads.start", params)
		if err := json.Unmarshal(raw, &out); err != nil || out.Thread.ID == "" {
			t.Fatalf("threads.start: %s (%v)", raw, err)
		}
		if dest == "" {
			dest = out.Thread.Cwd
		}
		return out.Thread.ID
	}
	first := start(fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/one"},"title":"One"}`, project))
	second := start(fmt.Sprintf(`{"provider":"mock","cwd":%q,"title":"Two"}`, gitRun(t, dest, "rev-parse", "--show-toplevel")))
	archive := func(thread string) string { return fmt.Sprintf(`{"threadId":%q,"archived":true}`, thread) }

	h.must("threads.archive", archive(second))
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("removed under another thread: %v", err)
	}
	writeTree(t, dest, map[string]string{"new.txt": "unsaved\n"})
	if out := h.must("threads.archive", archive(first)); !strings.Contains(string(out), `"worktreeKept":"It has uncommitted or untracked work."`) {
		t.Fatalf("unsaved work: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dest, "new.txt")); err != nil {
		t.Fatalf("unsaved work is gone: %v", err)
	}
	if err := os.Remove(filepath.Join(dest, "new.txt")); err != nil {
		t.Fatal(err)
	}
	// Somebody works here as a project of its own: with the folder itself, or with one inside it.
	writeTree(t, dest, map[string]string{"inside/b.txt": "two\n"})
	gitRun(t, dest, "add", "-A")
	gitRun(t, dest, "commit", "-qm", "inside")
	gitRun(t, project, "merge", "-q", "--ff-only", "intra/one")
	for i, root := range []string{dest, filepath.Join(dest, "inside")} {
		h.must("projects.create", fmt.Sprintf(`{"commandId":"c%d","projectId":"p%d","title":"Added","workspaceRoot":%q}`, i, i, root))
		h.must("threads.archive", archive(first))
		if !exists(root) {
			t.Fatalf("removed under the project at %s", root)
		}
		// Out of the sidebar it is still theirs, and may be opened again.
		h.must("projects.remove", fmt.Sprintf(`{"commandId":"d%d","projectId":"p%d","threadIds":[]}`, i, i))
		h.must("threads.archive", archive(first))
		if !exists(root) {
			t.Fatalf("removed under the project that was taken out of the sidebar at %s", root)
		}
	}
}

// A thread that comes back from the archive finds its worktree as it was, on its branch.
func TestAnArchivedThreadComesBackWithItsWorktree(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	project := tempFolder(t)
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")
	var made struct {
		Thread struct{ ID, Cwd string }
	}
	raw := h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/one"},"title":"One"}`, project))
	if err := json.Unmarshal(raw, &made); err != nil || made.Thread.Cwd == "" {
		t.Fatalf("threads.start: %s (%v)", raw, err)
	}
	dest := made.Thread.Cwd
	set := func(more string) string {
		return string(h.must("threads.archive", fmt.Sprintf(`{"threadId":%q,%s}`, made.Thread.ID, more)))
	}
	stands := func(when string) {
		t.Helper()
		if on := gitRun(t, dest, "branch", "--show-current"); on != "intra/one" {
			t.Fatalf("%s: on %q", when, on)
		}
	}

	set(`"archived":true`)
	if exists(dest) {
		t.Fatal("it stayed after its thread was archived")
	}
	if out := set(`"archived":false`); strings.Contains(out, "worktreeMissing") {
		t.Fatalf("brought back: %s", out)
	}
	stands("brought back")

	set(`"archived":true`)
	gitRun(t, project, "switch", "-q", "intra/one")
	if out := set(`"archived":false`); !strings.Contains(out, `"worktreeMissing":"Its branch is open in another folder. `) || !strings.Contains(out, `"archived":false`) {
		t.Fatalf("its branch is open elsewhere: %s", out)
	}
	gitRun(t, project, "switch", "-q", "main")
	set(`"archived":true`)
	set(`"archived":false`)
	stands("once its branch is free")
}

// What runs in a chat's worktree ends before anybody looks at what would be lost: a file written as a program ends is
// found, and a program that goes on keeps the folder.
func TestAWorktreeGoesOnlyOnceItsProgramsHaveEnded(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t, "plugins/terminal")
	project := tempFolder(t)
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")
	// A chat in a worktree of its own, whose shell runs `script` there until it says it does.
	at := func(name, script string) (chat, dest string) {
		t.Helper()
		var made struct{ Thread struct{ ID, Cwd string } }
		raw := h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/%s"},"title":%q}`, project, name, name))
		if err := json.Unmarshal(raw, &made); err != nil || made.Thread.Cwd == "" {
			t.Fatalf("threads.start: %s (%v)", raw, err)
		}
		file := filepath.Join(tempFolder(t), "script")
		if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		id := shellOf(made.Thread.ID)
		h.must("terminal.start", fmt.Sprintf(`{"id":%q,"cwd":%q}`, id, made.Thread.Cwd))
		h.must("terminal.write", fmt.Sprintf(`{"id":%q,"text":%q}`, id, "/bin/sh "+file+"\n"))
		until(t, name+" runs", func() bool {
			return strings.Contains(string(h.must("terminal.read", fmt.Sprintf(`{"id":%q,"after":0}`, id))), "at-work")
		})
		return made.Thread.ID, made.Thread.Cwd
	}
	archive := func(chat string) string {
		return string(h.must("threads.archive", fmt.Sprintf(`{"threadId":%q,"archived":true}`, chat)))
	}

	chat, dest := at("writes", "trap 'sleep 0.3; echo last > last.txt; exit' HUP TERM\necho at-\"work\"\nwhile :; do sleep 0.05; done\n")
	if out := archive(chat); !strings.Contains(out, "uncommitted or untracked work") || !exists(filepath.Join(dest, "last.txt")) {
		t.Fatalf("what it wrote as it ended: %s", out)
	}
	chat, dest = at("ends", "echo at-\"work\"\nexec sleep 60\n")
	if out := archive(chat); strings.Contains(out, "worktreeKept") || exists(dest) {
		t.Fatalf("one that ends: %s", out)
	}
	chat, dest = at("stays", "trap '' HUP TERM\n/usr/bin/nohup sleep 30 >/dev/null 2>&1 &\necho $! > ../pid-stays\necho at-\"work\"\nwait\n")
	pid, err := os.ReadFile(filepath.Join(filepath.Dir(dest), "pid-stays"))
	if err != nil {
		t.Fatal(err)
	}
	loose, err := strconv.Atoi(strings.TrimSpace(string(pid)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(loose, syscall.SIGKILL) }()
	if out := archive(chat); !strings.Contains(out, `"worktreeKept":"A program still runs in it."`) || !exists(filepath.Join(dest, "a.txt")) {
		t.Fatalf("one that goes on: %s", out)
	}
	if err := syscall.Kill(loose, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if out := archive(chat); strings.Contains(out, "worktreeKept") || exists(dest) {
		t.Fatalf("archived again once it ended: %s", out)
	}
}

// Only the repositories the person added to a project get a worktree in a thread's folder. Code links the one
// it adds to its chat, and finds a chat by its title or its folder.
func TestAThreadsFolderHoldsOnlyTheProjectsRepositories(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api", "web", "other"} {
		dir := filepath.Join(project, name)
		writeTree(t, dir, map[string]string{"a.txt": name + "\n"})
		gitRun(t, dir, "init", "-q", "-b", "main")
		gitRun(t, dir, "config", "user.name", "Engine Test")
		gitRun(t, dir, "config", "user.email", "engine@test.local")
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-qm", "init")
	}
	h.must("projects.create", fmt.Sprintf(`{"commandId":"c1","projectId":"p1","title":"Several","workspaceRoot":%q,"trackedFolders":[{"path":%q,"name":"api"},{"path":%q,"name":"web"}]}`,
		project, filepath.Join(project, "api"), filepath.Join(project, "web")))
	start := func(repository string) string {
		return fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"branch":"intra/task","repositories":[%q]},"title":"Task"}`, project, repository)
	}
	// An agent may start a thread with a worktree, never one of a repository outside the
	// project's own list, nor in a folder of its choosing.
	agent := mintAgentToken(t, h.run)
	for _, outside := range []string{"other", "../elsewhere", project} {
		_, refused := contractCaller(t, h.run)(agent, "threads.start", start(outside))
		if refused == nil || !strings.Contains(refused.Message, "not one of the project's repositories") {
			t.Fatalf("an agent's %s: %+v", outside, refused)
		}
	}
	chosen := filepath.Join(t.TempDir(), "chosen")
	_, _ = contractCaller(t, h.run)(agent, "threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"worktree":{"dest":%q,"branch":"intra/chosen"},"title":"Chosen"}`, filepath.Join(project, "other"), chosen))
	if _, err := os.Stat(chosen); !os.IsNotExist(err) {
		t.Fatalf("a caller chose the worktree's folder: %v", err)
	}
	var started struct {
		Thread struct {
			ID  string `json:"id"`
			Cwd string `json:"cwd"`
		} `json:"thread"`
	}
	raw := h.must("threads.start", start("api"))
	if err := json.Unmarshal(raw, &started); err != nil || started.Thread.Cwd == "" {
		t.Fatalf("threads.start: %s (%v)", raw, err)
	}
	root := started.Thread.Cwd
	add := func(repository string) string { return fmt.Sprintf(`{"cwd":%q,"repository":%q}`, root, repository) }
	if _, msg := h.mustErr("threads.worktree-add", add("other")); !strings.Contains(msg, "not one of the project's repositories") {
		t.Fatalf("adding a repository outside the list: %q", msg)
	}
	link := func(repository string) string {
		return fmt.Sprintf(`{"threadId":%q,"cwd":%q,"repository":%q}`, started.Thread.ID, root, repository)
	}
	if _, msg := h.mustErr("code.worktree-add", link("other")); !strings.Contains(msg, "not one of the project's repositories") {
		t.Fatalf("Code adding a repository outside the list: %q", msg)
	}
	h.mustErr("code.worktree-add", link(""))
	linked := string(h.must("code.worktree-add", link("web")))
	if !strings.Contains(linked, strconv.Quote(filepath.Join(root, "web"))) || !strings.Contains(linked, `"intra/task"`) {
		t.Fatalf("the chat is not linked to its new worktree: %s", linked)
	}
	if on := gitRun(t, filepath.Join(root, "web"), "branch", "--show-current"); on != "intra/task" {
		t.Fatalf("the added repository is on %q", on)
	}

	// One of its worktrees is not removed under the chat that works in the whole folder.
	inner := startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"title":"Inner"}`, filepath.Join(root, "web"))))
	h.must("threads.archive", fmt.Sprintf(`{"threadId":%q,"archived":true}`, inner))
	if !exists(filepath.Join(root, "web/a.txt")) {
		t.Fatal("a chat's repository went with another chat")
	}
	h.must("threads.delete", fmt.Sprintf(`{"threadId":%q}`, inner))

	h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"title":"Something else"}`, t.TempDir()))
	found := func(query string) string {
		var out struct{ Threads []struct{ Title string } }
		raw := h.must("code.search", fmt.Sprintf(`{"query":%q}`, query))
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("code.search: %s (%v)", raw, err)
		}
		titles := []string{}
		for _, thread := range out.Threads {
			titles = append(titles, thread.Title)
		}
		slices.Sort(titles)
		return strings.Join(titles, ", ")
	}
	for query, want := range map[string]string{" tASk ": "Task", strings.ToUpper(root): "Task", "": "Chosen, Something else, Task", "nowhere": ""} {
		if got := found(query); got != want {
			t.Errorf("searching %q finds %q, not %q", query, got, want)
		}
	}
}
