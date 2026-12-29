package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// gitProject is a repository with one commit, and the call arguments that name it.
func gitProject(t *testing.T) (dir string, in func(rest string) string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "config", "user.name", "Git Test")
	gitRun(t, dir, "config", "user.email", "git@test.local")
	writeTree(t, dir, map[string]string{"a.txt": "one\n", ".gitignore": "secret/\n"})
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "first")
	return dir, inFolder(dir)
}

func inFolder(dir string) func(string) string {
	return func(rest string) string {
		if rest != "" {
			rest = "," + rest
		}
		return fmt.Sprintf(`{"cwd":%q%s}`, dir, rest)
	}
}

func paths(names ...string) string {
	raw, _ := json.Marshal(names)
	return `"paths":` + string(raw)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func hook(t *testing.T, repo, name, script string) {
	t.Helper()
	path := filepath.Join(repo, ".git", "hooks", name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Odd names and renames keep their identity through status, stage and unstage.
func TestGitOddPathsAndRenames(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	const odd, moved = `dir with space/a "quoted" çé ✓.txt`, `renamed *[1].txt`
	writeTree(t, repo, map[string]string{odd: "x\ny\n", "old name.txt": "1\n2\n3\n4\n5\n"})
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-qm", "files")

	gitRun(t, repo, "mv", "old name.txt", moved)
	writeTree(t, repo, map[string]string{odd: "x\nz\n", "new dir/é.txt": "n", "secret/key": "k"})

	status := gitStatus(t, h, repo)
	if f := fileStatusOf(t, status, moved); f.OldPath != "old name.txt" || f.Status != "renamed" || f.Stage != "all" {
		t.Fatalf("rename: %+v", f)
	}
	if f := fileStatusOf(t, status, odd); f.Status != "modified" || f.Add != 1 || f.Del != 1 {
		t.Fatalf("odd name: %+v", f)
	}
	if f := fileStatusOf(t, status, "new dir/é.txt"); f.Status != "untracked" || f.Add != 1 {
		t.Fatalf("untracked: %+v", f)
	}

	h.must("git.unstage", in(paths(moved)))
	if staged := gitRun(t, repo, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("unstaging a rename left %q staged", staged)
	}
	h.must("git.stage", in(paths(moved, "old name.txt", odd)))
	if f := fileStatusOf(t, gitStatus(t, h, repo), moved); f.Status != "renamed" || f.Stage != "all" {
		t.Fatalf("restaged rename: %+v", f)
	}
	h.must("git.stage", in(paths(moved)))

}

func TestGitUnbornDetachedAndWorktrees(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	unborn := t.TempDir()
	in := inFolder(unborn)
	gitRun(t, unborn, "init", "-q", "-b", "trunk")
	writeTree(t, unborn, map[string]string{"a.txt": "a\n", "sub/b.txt": "b\n"})
	h.must("git.stage", in(`"all":true`))
	if s := gitStatus(t, h, unborn); s.Branch == nil || *s.Branch != "trunk" || s.Oid != nil || s.Added != 2 {
		t.Fatalf("unborn: %+v", s)
	}
	writeTree(t, unborn, map[string]string{"a.txt": "changed after staging\n"})
	h.must("git.unstage", in(paths("a.txt")))
	h.must("git.unstage", in(`"all":true`))
	if left := gitRun(t, unborn, "diff", "--cached", "--name-only"); left != "" {
		t.Fatalf("unstage before the first commit left %q", left)
	}
	h.must("git.branches", in(""))

	repo, at := gitProject(t)
	held := filepath.Join(filepath.Dir(repo), "held tree")
	gitRun(t, repo, "worktree", "add", "-q", "--detach", held)
	if s := gitStatus(t, h, held); s.Branch != nil || s.Oid == nil {
		t.Fatalf("detached: %+v", s)
	}
	if _, msg := h.mustErr("git.push", inFolder(held)("")); !strings.HasPrefix(msg, "detached:") {
		t.Fatalf("push detached: %q", msg)
	}
	if _, msg := h.mustErr("git.push", at("")); !strings.HasPrefix(msg, "no_remote:") {
		t.Fatalf("push with no remote: %q", msg)
	}
}

// A merge or rebase the person has open is read as such and survives unstage all.
func TestGitKeepsAMergeOrRebaseInProgress(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	gitRun(t, repo, "switch", "-q", "-c", "other")
	writeTree(t, repo, map[string]string{"a.txt": "theirs\n"})
	gitRun(t, repo, "commit", "-qam", "theirs")
	gitRun(t, repo, "switch", "-q", "main")
	writeTree(t, repo, map[string]string{"a.txt": "ours\n"})
	gitRun(t, repo, "commit", "-qam", "ours")

	gitMayFail(t, repo, "merge", "other")
	s := gitStatus(t, h, repo)
	if s.State == nil || *s.State != "merge" || s.Conflicts != 1 || fileStatusOf(t, s, "a.txt").Index != "unmerged" {
		t.Fatalf("merge: %+v", s)
	}
	h.must("git.unstage", in(`"all":true`))
	if !exists(filepath.Join(repo, ".git/MERGE_HEAD")) || gitStatus(t, h, repo).Conflicts != 1 {
		t.Fatal("unstage all touched the merge or its conflict")
	}
	gitRun(t, repo, "merge", "--abort")

	gitMayFail(t, repo, "rebase", "other")
	if s := gitStatus(t, h, repo); s.State == nil || *s.State != "rebase" {
		t.Fatalf("rebase: %+v", s)
	}
}

func TestGitRefusalsAreSaidPlainly(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	base := t.TempDir()
	remote, other := filepath.Join(base, "origin.git"), filepath.Join(base, "other")
	gitRun(t, base, "init", "-q", "--bare", "-b", "main", remote)
	gitRun(t, repo, "remote", "add", "origin", remote)
	h.must("git.push", in(""))

	gitRun(t, base, "clone", "-q", remote, other)
	writeTree(t, other, map[string]string{"a.txt": "other\n"})
	gitRun(t, other, "-c", "user.name=o", "-c", "user.email=o@x", "commit", "-qam", "other")
	gitRun(t, other, "push", "-q")
	writeTree(t, repo, map[string]string{"a.txt": "mine\n"})
	gitRun(t, repo, "commit", "-qam", "mine")
	if _, msg := h.mustErr("git.push", in("")); !strings.HasPrefix(msg, "rejected:") {
		t.Fatalf("a rejected push: %q", msg)
	}
	login := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(login.Close)
	gitRun(t, repo, "config", "credential.helper", "")
	gitRun(t, repo, "remote", "set-url", "origin", login.URL+"/x.git")
	if _, msg := h.mustErr("git.push", in("")); !strings.HasPrefix(msg, "auth:") {
		t.Fatalf("a remote needing a login: %q", msg)
	}

	writeTree(t, repo, map[string]string{"b.txt": "b\n", ".git/index.lock": ""})
	gitStatus(t, h, repo)
	if _, msg := h.mustErr("git.stage", in(`"all":true`)); !strings.HasPrefix(msg, "locked:") || !strings.Contains(msg, "index.lock") {
		t.Fatalf("a held index.lock: %q", msg)
	}
	if !exists(filepath.Join(repo, ".git/index.lock")) {
		t.Fatal("another process's index.lock was removed")
	}
	if err := os.Remove(filepath.Join(repo, ".git/index.lock")); err != nil {
		t.Fatal(err)
	}

	h.must("git.stage", in(`"all":true`))
	hook(t, repo, "pre-commit", "echo lint found a problem in b.txt; echo and on stderr >&2; exit 1")
	_, msg := h.mustErr("git.commit", in(`"message":"b"`))
	if !strings.Contains(msg, "lint found a problem in b.txt") || !strings.Contains(msg, "and on stderr") {
		t.Fatalf("a failing hook's output: %q", msg)
	}
	hook(t, repo, "pre-commit", "sleep 30 & exit 0")
	h.must("git.commit", in(`"message":"#12 keeps its hash"`))
	if subject := gitRun(t, repo, "log", "-1", "--format=%s"); subject != "#12 keeps its hash" {
		t.Fatalf("subject %q", subject)
	}
	if _, msg := h.mustErr("git.commit", in(`"message":"again"`)); !strings.HasPrefix(msg, "nothing_staged:") {
		t.Fatalf("an empty commit: %q", msg)
	}
}

// Writes on one repository wait their turn, and a very large status is listed.
func TestGitManyWritesAndManyFiles(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	files := map[string]string{}
	for i := range 3000 {
		files[fmt.Sprintf("many/a file with quite a long name, number %05d.txt", i)] = "x\n"
	}
	writeTree(t, repo, files)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("many/a file with quite a long name, number %05d.txt", i)
			if _, rerr := h.raw("git.stage", in(paths(name))); rerr != nil {
				t.Errorf("concurrent stage: %+v", rerr)
			}
		}()
	}
	wg.Wait()
	if s := gitStatus(t, h, repo); s.Changes != 3000 {
		t.Fatalf("changes %d", s.Changes)
	}
}

// A caller that hangs up stops git and its hooks, and the next write is not locked out.
func TestGitCancelStopsTheCommitAndItsHook(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	writeTree(t, repo, map[string]string{"a.txt": "two\n"})
	h.must("git.stage", in(`"all":true`))
	pidFile := filepath.Join(t.TempDir(), "pid")
	tidied := pidFile + ".tidied"
	hook(t, repo, "pre-commit", "trap 'sleep 0.3; touch "+tidied+"; exit 1' TERM; echo $$ > "+pidFile+"; sleep 60 & wait")

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"git.commit","params":`+in(`"message":"slow"`)+`}`))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	var pid int
	eventually(t, "the hook to start", func() bool {
		raw, err := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil && pid > 0
	})
	cancel()
	<-done
	eventually(t, "the hook to die", func() bool { return syscall.Kill(pid, 0) != nil })
	if !exists(tidied) {
		t.Fatal("the hook was killed before it could tidy up")
	}
	eventually(t, "git to let go of its lock", func() bool { return !exists(filepath.Join(repo, ".git/index.lock")) })
	hook(t, repo, "pre-commit", "exit 0")
	h.must("git.commit", in(`"message":"after"`))
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func gitMayFail(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Run()
}

func TestGitDiffReadsNothingOutsideTheCheckout(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	outside := t.TempDir()
	writeTree(t, outside, map[string]string{"secret.txt": "PRIVATE\n"})
	for _, born := range []bool{true, false} {
		repo, in := gitProject(t)
		if !born {
			if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
				t.Fatal(err)
			}
			gitRun(t, repo, "init", "-q", "-b", "main")
		}
		for link, target := range map[string]string{"out": outside, "inner": ".git", "file-link": filepath.Join(outside, "secret.txt")} {
			if err := os.Symlink(target, filepath.Join(repo, link)); err != nil {
				t.Fatal(err)
			}
		}
		for _, path := range []string{".git/config", ".GIT/config", "inner/config", "out/secret.txt", "out/missing/x"} {
			if code, message := h.mustErr("git.diff", in(`"path":`+strconv0(path))); code != invalidParams {
				t.Fatalf("born=%v %s: %d %s", born, path, code, message)
			}
		}
		if raw := string(h.must("git.diff", in(`"path":"file-link"`))); strings.Contains(raw, "PRIVATE") {
			t.Fatalf("born=%v a link's target was read: %s", born, raw)
		}
	}
}
