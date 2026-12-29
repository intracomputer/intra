package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type gitHub struct {
	t   *testing.T
	run *Running
}

// startGitHub serves a delivery whose only plug-in is the Git package.
func startGitHub(t *testing.T) *gitHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	plugins := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "plugins/git"), filepath.Join(plugins, "git")); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &gitHub{t: t, run: run}
}

func (h *gitHub) raw(method, params string) (json.RawMessage, *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}) {
	h.t.Helper()
	return contractCaller(h.t, h.run)(h.run.Person, method, params)
}

func (h *gitHub) must(method, params string) json.RawMessage {
	h.t.Helper()
	out, rerr := h.raw(method, params)
	if rerr != nil {
		h.t.Fatalf("%s %s: %+v", method, params, rerr)
	}
	return out
}

func (h *gitHub) mustErr(method, params string) (int, string) {
	h.t.Helper()
	out, rerr := h.raw(method, params)
	if rerr == nil {
		h.t.Fatalf("%s %s: want an error, got %s", method, params, out)
	}
	return rerr.Code, rerr.Message
}

type gitStatusOut struct {
	Cwd       string  `json:"cwd"`
	Branch    *string `json:"branch"`
	Oid       *string `json:"oid"`
	Upstream  *string `json:"upstream"`
	Ahead     int64   `json:"ahead"`
	Behind    int64   `json:"behind"`
	Pushed    bool    `json:"pushed"`
	State     *string `json:"state"`
	Conflicts int64   `json:"conflicts"`
	Changes   int64   `json:"changes"`
	Added     int64   `json:"added"`
	Removed   int64   `json:"removed"`
	Folder    string  `json:"folder"`
	Files     []struct {
		Path     string `json:"path"`
		OldPath  string `json:"oldPath"`
		Index    string `json:"index"`
		Worktree string `json:"worktree"`
		Status   string `json:"status"`
		Stage    string `json:"stage"`
		Add      int64  `json:"add"`
		Del      int64  `json:"del"`
		Staged   bool   `json:"staged"`
	} `json:"files"`
}

func gitStatus(t *testing.T, h *gitHub, cwd string) gitStatusOut {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"cwd": cwd})
	var out gitStatusOut
	raw := h.must("git.status", string(params))
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("git.status: %s (%v)", raw, err)
	}
	return out
}

func fileStatusOf(t *testing.T, status gitStatusOut, path string) struct {
	Path     string `json:"path"`
	OldPath  string `json:"oldPath"`
	Index    string `json:"index"`
	Worktree string `json:"worktree"`
	Status   string `json:"status"`
	Stage    string `json:"stage"`
	Add      int64  `json:"add"`
	Del      int64  `json:"del"`
	Staged   bool   `json:"staged"`
} {
	t.Helper()
	for _, f := range status.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no status for %s in %+v", path, status.Files)
	return status.Files[0]
}

func TestGitRoutes(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	base := t.TempDir()
	remote := filepath.Join(base, "origin.git")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, base, "init", "-q", "--bare", "-b", "main", remote)
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Git Test")
	gitRun(t, project, "config", "user.email", "git@test.local")
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "first")
	gitRun(t, project, "remote", "add", "origin", remote)

	// Outside a repo: an empty status, no error (Code's bar reads every thread folder).
	plain := t.TempDir()
	outside := gitStatus(t, h, plain)
	if outside.Branch != nil || len(outside.Files) != 0 || outside.Changes != 0 {
		t.Fatalf("git.status outside a repo: %+v", outside)
	}

	// Push publishes the branch and sets its upstream.
	pushOut := h.must("git.push", fmt.Sprintf(`{"cwd":%q}`, project))
	var pushed struct {
		Branch string `json:"branch"`
	}
	if err := json.Unmarshal(pushOut, &pushed); err != nil || pushed.Branch != "main" {
		t.Fatalf("git.push: %s (%v)", pushOut, err)
	}
	localSHA := gitRun(t, project, "rev-parse", "HEAD")
	if remoteSHA := gitRun(t, base, "--git-dir", remote, "rev-parse", "refs/heads/main"); remoteSHA != localSHA {
		t.Fatalf("remote main %s, want %s", remoteSHA, localSHA)
	}

	// Status reports branch, upstream, per-path states, stage and line counts.
	writeTree(t, project, map[string]string{"a.txt": "two\n", "new.txt": "alpha\nbeta\n"})
	status := gitStatus(t, h, project)
	if status.Branch == nil || *status.Branch != "main" || status.Upstream == nil || *status.Upstream != "origin/main" || status.Ahead != 0 || status.Behind != 0 {
		t.Fatalf("git.status branch/upstream: %+v", status)
	}
	modified := fileStatusOf(t, status, "a.txt")
	if modified.Index != "unchanged" || modified.Worktree != "modified" || modified.Status != "modified" || modified.Stage != "none" || modified.Add != 1 || modified.Del != 1 || modified.Staged {
		t.Fatalf("a.txt status: %+v", modified)
	}
	untracked := fileStatusOf(t, status, "new.txt")
	if untracked.Status != "untracked" || untracked.Stage != "none" || untracked.Add != 2 || untracked.Staged {
		t.Fatalf("new.txt status: %+v", untracked)
	}
	if status.Added != 3 || status.Removed != 1 || status.Changes != 2 {
		t.Fatalf("totals: %+v", status)
	}

	// Stage and unstage one path, then all.
	h.must("git.stage", fmt.Sprintf(`{"cwd":%q,"paths":["a.txt"]}`, project))
	status = gitStatus(t, h, project)
	modified = fileStatusOf(t, status, "a.txt")
	if modified.Index != "modified" || modified.Worktree != "unchanged" || modified.Stage != "all" || !modified.Staged {
		t.Fatalf("a.txt after stage: %+v", modified)
	}
	h.must("git.unstage", fmt.Sprintf(`{"cwd":%q,"paths":["a.txt"]}`, project))
	status = gitStatus(t, h, project)
	if fileStatusOf(t, status, "a.txt").Stage != "none" {
		t.Fatalf("a.txt after unstage: %+v", status.Files)
	}
	h.must("git.stage", fmt.Sprintf(`{"cwd":%q,"all":true}`, project))
	status = gitStatus(t, h, project)
	if !fileStatusOf(t, status, "a.txt").Staged || !fileStatusOf(t, status, "new.txt").Staged {
		t.Fatalf("stage all: %+v", status.Files)
	}
	h.must("git.unstage", fmt.Sprintf(`{"cwd":%q,"all":true}`, project))
	status = gitStatus(t, h, project)
	if fileStatusOf(t, status, "a.txt").Staged || fileStatusOf(t, status, "new.txt").Staged {
		t.Fatalf("unstage all: %+v", status.Files)
	}

	// Commit staged work, then push it ahead of the remote.
	h.must("git.stage", fmt.Sprintf(`{"cwd":%q,"paths":["a.txt"]}`, project))
	if code, msg := h.mustErr("git.commit", fmt.Sprintf(`{"cwd":%q,"message":"  "}`, project)); code != invalidParams || !strings.Contains(msg, "message") {
		t.Fatalf("git.commit empty message: %d %q", code, msg)
	}
	commitOut := h.must("git.commit", fmt.Sprintf(`{"cwd":%q,"message":"Update a"}`, project))
	var committed struct {
		Sha string `json:"sha"`
	}
	if err := json.Unmarshal(commitOut, &committed); err != nil || len(committed.Sha) != 40 {
		t.Fatalf("git.commit: %s (%v)", commitOut, err)
	}
	if subject := gitRun(t, project, "log", "-1", "--format=%s"); subject != "Update a" {
		t.Fatalf("commit subject %q", subject)
	}
	status = gitStatus(t, h, project)
	if status.Ahead != 1 || status.Changes != 1 || len(status.Files) != 1 || status.Files[0].Path != "new.txt" {
		t.Fatalf("after commit: %+v", status)
	}
	h.must("git.push", fmt.Sprintf(`{"cwd":%q}`, project))
	if remoteSHA := gitRun(t, base, "--git-dir", remote, "rev-parse", "refs/heads/main"); remoteSHA != committed.Sha {
		t.Fatalf("remote after push %s, want %s", remoteSHA, committed.Sha)
	}
	if status = gitStatus(t, h, project); status.Ahead != 0 || status.Behind != 0 {
		t.Fatalf("after push: %+v", status)
	}

	// Branch list and switch: create, list, switch back, refuse a bad name.
	branchesOut := h.must("git.branches", fmt.Sprintf(`{"cwd":%q}`, project))
	var branches struct {
		Branches []struct {
			Name     string  `json:"name"`
			Remote   bool    `json:"remote"`
			Current  bool    `json:"current"`
			Subject  string  `json:"subject"`
			Upstream *string `json:"upstream"`
		} `json:"branches"`
	}
	if err := json.Unmarshal(branchesOut, &branches); err != nil {
		t.Fatalf("git.branches: %s (%v)", branchesOut, err)
	}
	if len(branches.Branches) == 0 || branches.Branches[0].Name != "main" || !branches.Branches[0].Current || branches.Branches[0].Subject != "Update a" {
		t.Fatalf("git.branches: %+v", branches.Branches)
	}
	switchOut := h.must("git.switch", fmt.Sprintf(`{"cwd":%q,"branch":"feature","create":true}`, project))
	var switched struct {
		Branch string `json:"branch"`
	}
	if err := json.Unmarshal(switchOut, &switched); err != nil || switched.Branch != "feature" {
		t.Fatalf("git.switch create: %s (%v)", switchOut, err)
	}
	if got := gitRun(t, project, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature" {
		t.Fatalf("branch after switch %q", got)
	}
	branchesOut = h.must("git.branches", fmt.Sprintf(`{"cwd":%q}`, project))
	if err := json.Unmarshal(branchesOut, &branches); err != nil {
		t.Fatalf("git.branches: %s (%v)", branchesOut, err)
	}
	currentFound := false
	for _, b := range branches.Branches {
		if b.Name == "feature" && b.Current {
			currentFound = true
		}
	}
	if !currentFound {
		t.Fatalf("git.branches after create: %+v", branches.Branches)
	}
	// Make feature diverge before switching back, so a later dirty switch is a real overwrite.
	writeTree(t, project, map[string]string{"a.txt": "feature\n"})
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "feature change")
	h.must("git.switch", fmt.Sprintf(`{"cwd":%q,"branch":"main"}`, project))
	if code, _ := h.mustErr("git.switch", fmt.Sprintf(`{"cwd":%q,"branch":"bad..name"}`, project)); code != invalidParams {
		t.Fatalf("git.switch bad name: code %d", code)
	}
	// A branch switch that would overwrite local edits is refused as dirty.
	writeTree(t, project, map[string]string{"a.txt": "conflicting\n"})
	if code, msg := h.mustErr("git.switch", fmt.Sprintf(`{"cwd":%q,"branch":"feature"}`, project)); code == 0 || !strings.Contains(strings.ToLower(msg), "dirty") {
		t.Fatalf("git.switch dirty: %d %q", code, msg)
	}
}

// A new Mac has no git: a folder there is one like any other, also one that came with a repository, and nothing fails.
func TestAMacWithoutGitReadsItsFolders(t *testing.T) {
	dir := repositoryOf(t, map[string]string{"a.txt": "a\n"})
	shell := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\necho /bin\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", "/bin")
	h := startGitHub(t)
	if _, said := h.mustErr("git.clone", fmt.Sprintf(`{"url":"https://github.com/example/site.git","name":"site","parent":%q}`, t.TempDir())); !strings.Contains(said, "no_git") {
		t.Fatalf("this hub found a git: %s", said)
	}
	for _, route := range []string{"git.head", "git.status"} {
		if out := h.must(route, fmt.Sprintf(`{"cwd":%q}`, dir)); strings.Contains(string(out), `"main"`) {
			t.Errorf("%s: %s", route, out)
		}
	}
}

// What the branch picker reads and switches: the default branch and the worktree holding a
// branch, a remote branch switched to as a tracking one, and a branch another worktree holds.
func TestGitBranchesForThePicker(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	remote, project, held := filepath.Join(base, "remote.git"), filepath.Join(base, "app"), filepath.Join(base, "held")
	gitRun(t, base, "init", "-q", "--bare", "-b", "main", remote)
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Git Test")
	gitRun(t, project, "config", "user.email", "git@test.local")
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")
	gitRun(t, project, "remote", "add", "origin", remote)
	gitRun(t, project, "push", "-q", "-u", "origin", "main")
	gitRun(t, project, "push", "-q", "origin", "main:rework")
	gitRun(t, project, "remote", "set-head", "origin", "main")
	gitRun(t, project, "worktree", "add", "-q", "-b", "release", held)
	gitRun(t, project, "switch", "-q", "-c", "work")

	var listed struct {
		Root     string `json:"root"`
		Branches []struct {
			Name     string `json:"name"`
			Current  bool   `json:"current"`
			Default  bool   `json:"default"`
			Worktree string `json:"worktree"`
		} `json:"branches"`
	}
	out := h.must("git.branches", fmt.Sprintf(`{"cwd":%q}`, project))
	if err := json.Unmarshal(out, &listed); err != nil || listed.Root != project {
		t.Fatalf("git.branches: %s (%v)", out, err)
	}
	if len(listed.Branches) != 4 || listed.Branches[0].Name != "work" || !listed.Branches[0].Current ||
		listed.Branches[1].Name != "main" || !listed.Branches[1].Default {
		t.Fatalf("current then default first: %s", out)
	}
	for _, b := range listed.Branches {
		if b.Name == "release" && b.Worktree != held {
			t.Fatalf("release is held by %s: %s", held, out)
		}
	}
	if code, msg := h.mustErr("git.switch", fmt.Sprintf(`{"cwd":%q,"branch":"release"}`, project)); code == 0 || !strings.Contains(msg, "in_worktree: "+held) {
		t.Fatalf("switch to a held branch: %d %q", code, msg)
	}
	out = h.must("git.switch", fmt.Sprintf(`{"cwd":%q,"branch":"origin/rework"}`, project))
	if !strings.Contains(string(out), `"rework"`) {
		t.Fatalf("switch to a remote branch: %s", out)
	}
	if upstream := gitRun(t, project, "rev-parse", "--abbrev-ref", "rework@{upstream}"); upstream != "origin/rework" {
		t.Fatalf("rework tracks %q", upstream)
	}

	out = h.must("git.branches", fmt.Sprintf(`{"cwd":%q,"project":%q}`, held, project))
	if err := json.Unmarshal(out, &listed); err != nil || listed.Root != project {
		t.Fatalf("from a worktree the root is still the project checkout's: %s (%v)", out, err)
	}

	head := gitRun(t, project, "rev-parse", "HEAD")
	var refs strings.Builder
	for i := range 500 {
		fmt.Fprintf(&refs, "create refs/heads/topic/number-%03d %s\n", i, head)
	}
	gitRunStdin(t, project, refs.String(), "update-ref", "--stdin")
	out = h.must("git.branches", fmt.Sprintf(`{"cwd":%q}`, project))
	if err := json.Unmarshal(out, &listed); err != nil || len(listed.Branches) < 500 {
		t.Fatalf("500 branches are all listed: %d (%v)", len(listed.Branches), err)
	}
}

// A status poll never writes the index, even when a file's time changed.
func TestGitStatusLeavesTheIndexAlone(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, _ := gitProject(t)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(repo, "a.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(repo, ".git/index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	gitStatus(t, h, repo)
	if after, _ := os.ReadFile(index); string(after) != string(before) {
		t.Fatal("git.status rewrote the index")
	}
}

// git.diff is one file against HEAD, or against empty when HEAD has nothing of it; git.grep
// finds the first matching line of each file it may show.
func TestGitDiffAndGrep(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	diff := func(path string) (string, bool) {
		var out struct {
			Diff      string `json:"diff"`
			Truncated bool   `json:"truncated"`
		}
		raw := h.must("git.diff", in(`"path":`+strconv0(path)))
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out.Diff, out.Truncated
	}
	if text, _ := diff("a.txt"); text != "" {
		t.Fatalf("an unchanged file: %q", text)
	}
	writeTree(t, repo, map[string]string{"a.txt": "two\n", "new dir/é.txt": "// TODO: name this well\n", "secret/k": "TODO: hidden\n"})
	gitRun(t, repo, "add", "a.txt")
	writeTree(t, repo, map[string]string{"a.txt": "three\n"})
	if text, _ := diff("a.txt"); !strings.Contains(text, "-one\n+three") {
		t.Fatalf("staged and unstaged together: %q", text)
	}
	if text, _ := diff("new dir/é.txt"); !strings.Contains(text, "+// TODO: name this well") {
		t.Fatalf("an untracked file: %q", text)
	}
	if status := gitRun(t, repo, "diff", "--cached", "--name-only"); status != "a.txt" {
		t.Fatalf("diff touched the index: %q", status)
	}
	writeTree(t, repo, map[string]string{"big.txt": strings.Repeat("0123456789\n", 30000)})
	if text, truncated := diff("big.txt"); !truncated || len(text) > 200_000 {
		t.Fatalf("a huge diff: %d %v", len(text), truncated)
	}
	if code, _ := h.mustErr("git.diff", in(`"path":"../outside"`)); code != invalidParams {
		t.Fatalf("a path outside: %d", code)
	}

	found := string(h.must("git.grep", in(`"pattern":"(TODO|FIXME)[:(]"`)))
	if found != `{"matches":[{"path":"new dir/é.txt","line":1,"text":"// TODO: name this well"}]}` {
		t.Fatalf("grep: %s", found)
	}
	if none := string(h.must("git.grep", in(`"pattern":"TODO","paths":["a.txt"]`))); none != `{"matches":[]}` {
		t.Fatalf("grep in one file: %s", none)
	}
}

// From a folder inside a repository, status says where that folder sits, since its paths are
// the repository's: a screen rooted at the folder needs both to open a changed file.
func TestGitStatusSaysWhereTheFolderSits(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	project := t.TempDir()
	gitRun(t, project, "init", "-q", "-b", "main")
	writeTree(t, project, map[string]string{"app/a.txt": "one\n", "other/x.txt": "one\n"})

	top := gitStatus(t, h, project)
	sub := gitStatus(t, h, filepath.Join(project, "app"))
	if top.Folder != "" || sub.Folder != "app/" || len(sub.Files) != len(top.Files) || sub.Files[0].Path != "app/a.txt" {
		t.Fatalf("git.status folder: top %q, sub %q %+v", top.Folder, sub.Folder, sub.Files)
	}
}
