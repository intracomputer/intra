package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gitAnswer decodes one call's result.
func gitAnswer[T any](h *gitHub, method, params string) (out T) {
	h.t.Helper()
	raw := h.must(method, params)
	if err := json.Unmarshal(raw, &out); err != nil {
		h.t.Fatalf("%s: %s (%v)", method, raw, err)
	}
	return out
}

// gitOrigin gives a project an origin that somebody else pushed one more commit to.
func gitOrigin(t *testing.T, repo string) (origin, theirs string) {
	t.Helper()
	base := tempFolder(t)
	origin, other := filepath.Join(base, "origin.git"), filepath.Join(base, "other")
	gitRun(t, base, "init", "-q", "--bare", "-b", "main", origin)
	gitRun(t, repo, "remote", "add", "origin", origin)
	gitRun(t, repo, "push", "-q", "-u", "origin", "main")
	gitRun(t, base, "clone", "-q", origin, other)
	writeTree(t, other, map[string]string{"theirs.txt": "theirs\n"})
	gitRun(t, other, "add", "-A")
	gitRun(t, other, "-c", "user.name=o", "-c", "user.email=o@x", "commit", "-qm", "theirs")
	gitRun(t, other, "push", "-q")
	return origin, gitRun(t, other, "rev-parse", "HEAD")
}

// What a pull request is read and answered with: origin's address and commit, a fetch that leaves
// the person's branches alone, and a push of HEAD to a branch of another name.
func TestGitRemoteFetchAndPushTo(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	type remote struct {
		Root     string
		URL, OID *string
	}
	if at := gitAnswer[remote](h, "git.remote", in("")); at.Root != repo || at.URL != nil || at.OID != nil {
		t.Fatalf("no origin: %+v", at)
	}
	origin, theirs := gitOrigin(t, repo)
	mine := gitRun(t, repo, "rev-parse", "HEAD")
	if at := gitAnswer[remote](h, "git.remote", in(`"branch":"main"`)); at.URL == nil || *at.URL != origin || at.OID == nil || *at.OID != mine {
		t.Fatalf("before the fetch: %+v", at)
	}
	h.must("git.fetch", in(`"branches":["main"]`))
	if at := gitAnswer[remote](h, "git.remote", in(`"branch":"main"`)); at.OID == nil || *at.OID != theirs {
		t.Fatalf("after the fetch: %+v", at)
	}
	if gitRun(t, repo, "rev-parse", "main") != mine {
		t.Fatal("a fetch moved the person's branch")
	}
	for _, bad := range []string{`"branches":[]`, `"branches":["main:main"]`, `"branches":["a b"]`} {
		if code, msg := h.mustErr("git.fetch", in(bad)); code != invalidParams {
			t.Fatalf("%s: %d %s", bad, code, msg)
		}
	}
	h.must("git.push", in(`"to":"topic/new"`))
	if got := gitRun(t, repo, "--git-dir", origin, "rev-parse", "refs/heads/topic/new"); got != mine {
		t.Fatalf("pushed %s, want %s", got, mine)
	}
}

// Everything a chat changed, new files included, against origin's branch or a commit; the index stays.
func TestGitCompareTellsWhatChanged(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	first := gitRun(t, repo, "rev-parse", "HEAD")
	gitOrigin(t, repo)
	gitRun(t, repo, "fetch", "-q")
	writeTree(t, repo, map[string]string{"b.txt": "b\n"})
	gitRun(t, repo, "add", "b.txt")
	gitRun(t, repo, "commit", "-qm", "b")
	writeTree(t, repo, map[string]string{"a.txt": "two\nthree\n", "new dir/é.txt": "x\ny\n", "big.txt": strings.Repeat("0123456789\n", 30000)})
	index, _ := os.ReadFile(filepath.Join(repo, ".git/index"))
	type file struct {
		Path, Diff     string
		Added, Removed int
		Truncated      bool
	}
	type compared struct{ Files []file }
	for _, against := range []string{`"base":"main"`, `"since":"` + first + `"`} {
		files := gitAnswer[compared](h, "git.compare", in(against)).Files
		told := ""
		for _, f := range files {
			told += fmt.Sprintf("%s +%d -%d %v;", f.Path, f.Added, f.Removed, f.Truncated)
		}
		if told != "a.txt +2 -1 false;b.txt +1 -0 false;big.txt +30000 -0 true;new dir/é.txt +2 -0 false;" {
			t.Fatalf("%s: %s", against, told)
		}
		if !strings.Contains(files[0].Diff, "-one\n+two\n+three") || !strings.Contains(files[3].Diff, "+x\n+y") || len(files[2].Diff) > 200_000 {
			t.Fatalf("%s: %+v", against, files[0])
		}
	}
	if after, _ := os.ReadFile(filepath.Join(repo, ".git/index")); string(after) != string(index) {
		t.Fatal("git.compare wrote the index")
	}
	h.mustErr("git.compare", in(`"base":"nowhere"`))
	h.mustErr("git.compare", in(`"since":"--output=x"`))
}

func TestGitCloneLeavesNothingWhenItFails(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, _ := gitProject(t)
	parent := tempFolder(t)
	ask := func(url, name string) string {
		return fmt.Sprintf(`{"url":%q,"parent":%q,"name":%q}`, url, parent, name)
	}
	made := gitAnswer[struct{ Path string }](h, "git.clone", ask(repo, "app"))
	if made.Path != filepath.Join(parent, "app") || !exists(filepath.Join(made.Path, "a.txt")) {
		t.Fatalf("cloned: %+v", made)
	}
	if code, msg := h.mustErr("git.clone", ask(repo, "app")); code != invalidParams || !strings.Contains(msg, "already exists") {
		t.Fatalf("over a folder: %d %s", code, msg)
	}
	h.mustErr("git.clone", ask(filepath.Join(parent, "nothing"), "gone"))
	if exists(filepath.Join(parent, "gone")) || !exists(filepath.Join(made.Path, "a.txt")) {
		t.Fatal("a failed clone left its folder, or took another")
	}
	for _, bad := range []string{ask("--upload-pack=x", "x"), ask(repo, "../x"), ask(repo, ".."), ask(repo, "-x"), ask(repo, "")} {
		if code, msg := h.mustErr("git.clone", bad); code != invalidParams {
			t.Fatalf("%s: %d %s", bad, code, msg)
		}
	}
}

// Keeping or throwing away a variant: a merge that would conflict or lose work changes nothing, and
// a confirmed throw-away takes the branch too, but never a folder that isn't ours.
func TestGitMergeAndDiscardAWorktree(t *testing.T) {
	t.Parallel()
	h := startGitHub(t)
	repo, in := gitProject(t)
	type merged struct {
		Merged       bool
		Into, Reason string
		Files        []string
	}
	merge := func(dest string) merged {
		return gitAnswer[merged](h, "git.merge", fmt.Sprintf(`{"path":%q,"message":"Keep it"}`, dest))
	}
	folder := tempFolder(t)
	tree := func(name string) string {
		dest := filepath.Join(folder, name)
		h.add(in(fmt.Sprintf(`"dest":%q,"branch":"v/%s"`, dest, name)))
		return dest
	}
	one, two := tree("one"), tree("two")
	if got := merge(one); got.Merged || got.Reason != "already" {
		t.Fatalf("nothing to merge: %+v", got)
	}
	writeTree(t, one, map[string]string{"a.txt": "ours\n"})
	if got := merge(one); got.Reason != "dirty" {
		t.Fatalf("unsaved work: %+v", got)
	}
	gitRun(t, one, "commit", "-qam", "ours")
	writeTree(t, repo, map[string]string{"loose.txt": "l\n"})
	if got := merge(one); got.Reason != "source-dirty" {
		t.Fatalf("unsaved work in the source: %+v", got)
	}
	gitRun(t, repo, "clean", "-fdq")
	if got := merge(one); !got.Merged || got.Into != "main" || gitRun(t, repo, "log", "-1", "--format=%s") != "Keep it" {
		t.Fatalf("merged: %+v", got)
	}
	writeTree(t, two, map[string]string{"a.txt": "theirs\n"})
	gitRun(t, two, "commit", "-qam", "theirs")
	head := gitRun(t, repo, "rev-parse", "HEAD")
	if got := merge(two); got.Reason != "conflicts" || len(got.Files) != 1 || got.Files[0] != "a.txt" || gitRun(t, repo, "rev-parse", "HEAD") != head {
		t.Fatalf("a conflict: %+v", got)
	}
	if got := merge(repo); got.Reason != "not-ours" {
		t.Fatalf("not ours: %+v", got)
	}

	writeTree(t, two, map[string]string{"unsaved.txt": "u\n"})
	discard := func(path string) removal {
		return gitAnswer[removal](h, "git.worktree-remove", fmt.Sprintf(`{"path":%q,"discard":true}`, path))
	}
	if got := discard(two); !got.Removed || exists(two) || gitRun(t, repo, "branch", "--list", "v/two") != "" {
		t.Fatalf("thrown away: %+v", got)
	}
	if got := discard(repo); got.Removed || got.Reason != "not-ours" || !exists(filepath.Join(repo, "a.txt")) {
		t.Fatalf("somebody else's folder: %+v", got)
	}
}
