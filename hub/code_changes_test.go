package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sevenURL = "https://github.com/acme/api/pull/7"

// A chat whose command commits in one repository, opens a pull request there and works in a worktree of another, both far
// from the chat's own folder.
func startWideChat(t *testing.T) (w codeWorld, base, thread string) {
	t.Helper()
	base = realTemp(t)
	repo := func(name, tree, branch string) {
		at := filepath.Join(base, name)
		if err := os.MkdirAll(at, 0o755); err != nil {
			t.Fatal(err)
		}
		as := []string{"-c", "user.name=t", "-c", "user.email=t@t"}
		gitRun(t, at, "init", "-q", "-b", "main")
		gitRun(t, at, append(as, "commit", "-q", "--allow-empty", "-m", "one")...)
		gitRun(t, at, "remote", "add", "origin", "git@github.com:acme/"+name+".git")
		gitRun(t, at, "update-ref", "refs/remotes/origin/main", "main")
		gitRun(t, at, "worktree", "add", "-q", "-b", branch, filepath.Join(base, tree))
		writeTree(t, filepath.Join(base, tree), map[string]string{"new.txt": "a\nb\n"})
		gitRun(t, filepath.Join(base, tree), "add", "-A")
		gitRun(t, filepath.Join(base, tree), append(as, "commit", "-qm", "two")...)
	}
	repo("api", "api-one", "wip/one")
	repo("web", "web-two", "wip/two")
	// Read, never written in: not the chat's.
	repo("docs", "docs-three", "wip/three")

	// T3's recording of one command, with this chat's command and what it printed in its place.
	script := fmt.Sprintf("T=%s; cd $T/api-one && git commit -am x && gh pr create --fill; git -C $T/web-two commit -m y; git -C $T/docs-three log", base)
	recorded, err := os.ReadFile(recordingOf(t, "t3code/command_output_streaming/claude_transcript"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(recorded)), "\n")
	for i, line := range lines {
		var step map[string]any
		if err := json.Unmarshal([]byte(line), &step); err != nil {
			t.Fatal(err)
		}
		if step["type"] != "emit_inbound" {
			continue
		}
		var put func(any) any
		put = func(v any) any {
			switch v := v.(type) {
			case map[string]any:
				for k, one := range v {
					v[k] = put(one)
				}
			case []any:
				for k, one := range v {
					v[k] = put(one)
				}
			case string:
				if strings.HasPrefix(v, "for i in 1 2 3 4;") {
					return script
				}
				if strings.Contains(v, "stream line 4") {
					return sevenURL
				}
			}
			return v
		}
		changed, _ := json.Marshal(put(step))
		lines[i] = string(changed)
	}
	recording := filepath.Join(base, "recording.ndjson")
	if err := os.WriteFile(recording, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	test, _ := filepath.Abs("../plugins/agents/test")
	w = codeWorld{bin: filepath.Join(base, "bin"), calls: filepath.Join(base, "calls")}
	if err := os.MkdirAll(w.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	w.engineHub = startEngineHubEnv(t, map[string][]string{
		"code": {"PATH=" + w.bin + ":/usr/bin:/bin"},
		"agents": {
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"), "INTRA_CLAUDE_MANIFEST_URL=",
			"CLAUDE_RECORDING=" + recording,
		},
	}, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
	w.command(t, "gh", "exit 1")
	thread = startClaude(t, w.engineHub, "do it")
	claudeRows(t, w.engineHub, thread)
	return w, base, thread
}

// A chat's list fills itself. Later the pull request is merged and the worktree is gone.
func TestAChatListsWhatItChangedInEveryRepository(t *testing.T) {
	t.Parallel()
	w, base, thread := startWideChat(t)
	const url = sevenURL
	pull := func(state, closed string) string {
		return fmt.Sprintf(`{"state":%q,"mergedAt":%s,"closedAt":%s,"createdAt":"2026-12-12T10:00:00Z","headRepository":{"nameWithOwner":"acme/api"},"number":7,"url":%q,"title":"One","isDraft":false,"headRefName":"wip/one","baseRefName":"main","additions":2,"deletions":0,"last":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]}}`, state, closed, closed, url)
	}
	w.command(t, "gh", fmt.Sprintf("cat <<'END'\n{\"data\":{\"pr0\":{\"byNumber\":%s},\"pr1\":{\"ofBranch\":{\"nodes\":[%s]}},\"pr2\":{\"ofBranch\":{\"nodes\":[]}}}}\nEND", pull("OPEN", "null"), pull("OPEN", "null")))

	type answer struct {
		Links struct {
			Worktrees []struct {
				Path, Branch, Repo, Repository string
				Added                          int
				Gone                           bool
			}
			Prs []struct {
				Number                           int
				Repository, State, Checks, Title string
			}
		}
	}
	changes := func() (got answer) {
		t.Helper()
		raw := w.must("code.changes", fmt.Sprintf(`{"threadId":%q}`, thread))
		if err := json.Unmarshal(raw, &got); err != nil || len(got.Links.Worktrees) != 2 || len(got.Links.Prs) != 1 {
			log, _ := os.ReadFile(w.calls)
			t.Fatalf("code.changes: %s (%v)\n%s", raw, err, log)
		}
		return got
	}
	got := changes()
	api, web, pr := got.Links.Worktrees[0], got.Links.Worktrees[1], got.Links.Prs[0]
	if api.Path != filepath.Join(base, "api-one") || api.Branch != "wip/one" || api.Repo != "api" || api.Repository != "acme/api" || api.Added != 2 || api.Gone {
		t.Errorf("the first checkout: %+v", api)
	}
	if web.Path != filepath.Join(base, "web-two") || web.Branch != "wip/two" || web.Repository != "acme/web" || web.Gone {
		t.Errorf("the second checkout: %+v", web)
	}
	if pr.Number != 7 || pr.Repository != "acme/api" || pr.State != "open" || pr.Checks != "failure" || pr.Title != "One" {
		t.Errorf("the pull request: %+v", pr)
	}

	// One line's diff: a checkout's own, with what is not saved in a commit yet, and an open pull request's from its checkout.
	diff := func(of string) string {
		t.Helper()
		return string(w.must("code.change-diff", fmt.Sprintf(`{"threadId":%q,%s}`, thread, of)))
	}
	const seven = `"repository":"acme/api","number":7`
	writeTree(t, api.Path, map[string]string{"unsaved.txt": "c\n"})
	contains(t, "the checkout's diff", json.RawMessage(diff(fmt.Sprintf(`"path":%q`, web.Path))), `"kept":true`, `"path":"new.txt","added":2,"removed":0`, `+a\n+b`)
	contains(t, "the open pull request's diff", json.RawMessage(diff(seven)), `"path":"new.txt"`, `"path":"unsaved.txt","added":1`)
	w.refused(t, "code.change-diff", fmt.Sprintf(`{"threadId":%q,"path":%q}`, thread, filepath.Join(base, "docs-three")), "not a checkout of this thread")
	w.refused(t, "code.change-diff", fmt.Sprintf(`{"threadId":%q,"repository":"acme/web","number":7}`, thread), "not a pull request of this thread")

	w.command(t, "gh", fmt.Sprintf("cat <<'END'\n{\"data\":{\"pr0\":{\"byNumber\":%s}}}\nEND", pull("MERGED", `"2026-12-12T11:00:00Z"`)))
	gitRun(t, filepath.Join(base, "web"), "worktree", "remove", "--force", filepath.Join(base, "web-two"))
	got = changes()
	if got.Links.Prs[0].State != "merged" || got.Links.Worktrees[0].Gone || !got.Links.Worktrees[1].Gone {
		t.Errorf("once merged and put away: %+v", got.Links)
	}

	// A merged one is as GitHub has it, though its checkout is still here.
	w.command(t, "gh", `cat <<'END'
[{"filename":"src/new.txt","status":"added","additions":1,"deletions":0,"patch":"@@ -0,0 +1 @@\n+a"},{"filename":"logo.png","status":"modified","additions":0,"deletions":0}]
END`)
	contains(t, "the merged pull request's diff", json.RawMessage(diff(seven)), `"path":"src/new.txt","added":1,"removed":0`, `new file mode 100644\n--- /dev/null\n+++ b/src/new.txt\n@@ -0,0 +1 @@\n+a`, `"path":"logo.png","added":0,"removed":0`)
	w.called(t, "gh|api|repos/acme/api/pulls/7/files?per_page=100")

	// With GitHub out of reach the list keeps what it knew.
	w.command(t, "gh", "exit 1")
	if got = changes(); got.Links.Prs[0].State != "merged" {
		t.Errorf("with no GitHub: %+v", got.Links)
	}
}

// Each change of a chat ends by itself: a checkout becomes a pull request, its worktree goes once that is merged and comes
// back when asked, and the chat is done only when nothing of its list is left open.
func TestAChatsChangesEndOneByOne(t *testing.T) {
	t.Parallel()
	w, base, thread := startWideChat(t)
	web := filepath.Join(base, "web-two")
	bare := filepath.Join(base, "web.git")
	gitRun(t, base, "init", "-q", "--bare", bare)
	gitRun(t, web, "remote", "set-url", "--push", "origin", bare)
	const nine = "https://github.com/acme/web/pull/9"
	pull := func(repository, url, branch, title string, number int, merged bool) string {
		state, at := "OPEN", "null"
		if merged {
			state, at = "MERGED", `"2099-01-01T00:00:00Z"`
		}
		return fmt.Sprintf(`{"state":%q,"mergedAt":%s,"closedAt":%s,"createdAt":"2026-12-12T10:00:00Z","headRepository":{"nameWithOwner":%q},"number":%d,"url":%q,"title":%q,"isDraft":false,"headRefName":%q,"baseRefName":"main","additions":2,"deletions":0}`, state, at, at, repository, number, url, title, branch)
	}
	// `gh pr create` does what `create` says; everything else is the question about the list.
	github := func(create, asked string) {
		w.command(t, "gh", fmt.Sprintf("if [ \"$1\" = pr ]; then %s; fi\ncat <<'END'\n{\"data\":{%s}}\nEND", create, asked))
	}
	call := func(route, more string) (got struct {
		Links struct {
			Worktrees []struct {
				Path, Base   string
				Commits      int
				Linked, Gone bool
			}
			Prs []struct {
				Number                   int
				Repository, State, Title string
			}
		}
		Removed []struct{ Path, Branch, Cwd string }
		Kept    []struct{ Path, Reason string }
	}) {
		t.Helper()
		if err := json.Unmarshal(w.must(route, fmt.Sprintf(`{"threadId":%q%s}`, thread, more)), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	github("exit 1", `"pr0":{"byNumber":null}`)
	got := call("code.changes", "")
	if two := got.Links.Worktrees; len(two) != 2 || two[1].Base != "main" || two[1].Commits != 1 || !two[1].Linked {
		t.Fatalf("the list: %+v", got.Links)
	}

	// Made, and asked for again: the branch has it by then.
	of := fmt.Sprintf(`,"path":%q`, web)
	w.refused(t, "code.pr-create", fmt.Sprintf(`{"threadId":%q,"path":%q}`, thread, filepath.Join(base, "docs-three")), "not a checkout of this thread")
	open := fmt.Sprintf(`"pr0":{"byNumber":%s}`, pull("acme/web", nine, "wip/two", "Two", 9, false))
	for _, create := range []string{"echo " + nine + "; exit 0", "echo 'a pull request for branch \"wip/two\" into branch \"main\" already exists:' >&2; echo " + nine + " >&2; exit 1"} {
		github(create, open)
		got = call("code.pr-create", of)
		if prs := got.Links.Prs; len(prs) != 1 || prs[0].Number != 9 || prs[0].Repository != "acme/web" || prs[0].State != "open" || prs[0].Title != "Two" {
			t.Fatalf("the pull request made: %+v", got.Links)
		}
	}
	w.called(t, "gh|pr|create|--head|wip/two|--base|main|--fill-first")
	if at, here := gitRun(t, bare, "rev-parse", "wip/two"), gitRun(t, web, "rev-parse", "HEAD"); at != here {
		t.Errorf("pushed %s, not %s", at, here)
	}
	github("echo 'GraphQL: Resource not accessible' >&2; exit 1", open)
	if _, said := w.mustErr("code.pr-create", fmt.Sprintf(`{"threadId":%q%s}`, thread, of)); said != "GitHub: GraphQL: Resource not accessible" {
		t.Errorf("GitHub refused it: %q", said)
	}

	// Merged, but the other repository still has work of its own.
	settles := func() string {
		t.Helper()
		return string(w.must("code.pr-merged", fmt.Sprintf(`{"chats":[{"threadId":%q,"cwd":%q}]}`, thread, base)))
	}
	merged := fmt.Sprintf(`"pr0":{"byNumber":%s}`, pull("acme/web", nine, "wip/two", "Two", 9, true))
	github("exit 1", merged)
	if done := settles(); strings.Contains(done, thread) {
		t.Errorf("done with work left in another repository: %s", done)
	}

	// Its worktree stays while something in it would be lost.
	writeTree(t, web, map[string]string{"unsaved.txt": "c\n"})
	got = call("code.worktrees-clean", "")
	if len(got.Removed) != 0 || len(got.Kept) != 1 || got.Kept[0].Path != web || !strings.Contains(got.Kept[0].Reason, "uncommitted") || !exists(filepath.Join(web, "unsaved.txt")) {
		t.Fatalf("with unsaved work: %+v", got)
	}
	if err := os.Remove(filepath.Join(web, "unsaved.txt")); err != nil {
		t.Fatal(err)
	}
	got = call("code.worktrees-clean", "")
	if len(got.Removed) != 1 || len(got.Kept) != 0 || got.Removed[0].Path != web || !got.Links.Worktrees[1].Gone || got.Links.Worktrees[0].Gone || exists(web) || !exists(filepath.Join(base, "api-one")) {
		t.Fatalf("cleaned: %+v", got)
	}
	gone := got.Removed[0]
	w.must("git.worktree-add", fmt.Sprintf(`{"cwd":%q,"dest":%q,"branch":%q,"again":true}`, gone.Cwd, gone.Path, gone.Branch))
	if on := gitRun(t, web, "symbolic-ref", "--short", "HEAD"); on != "wip/two" || !exists(filepath.Join(web, "new.txt")) {
		t.Errorf("made again on %s", on)
	}
	if got = call("code.changes", ""); got.Links.Worktrees[1].Gone {
		t.Errorf("made again, it is still gone: %+v", got.Links)
	}

	// The last one is merged too.
	github("exit 1", fmt.Sprintf(`"pr0":{"ofBranch":{"nodes":[%s]}}`, pull("acme/api", sevenURL, "wip/one", "One", 7, true)))
	call("code.changes", "")
	github("exit 1", fmt.Sprintf(`"pr0":{"byNumber":%s},"pr1":{"byNumber":%s}`, pull("acme/web", nine, "wip/two", "Two", 9, true), pull("acme/api", sevenURL, "wip/one", "One", 7, true)))
	if done := settles(); !strings.Contains(done, thread) {
		t.Errorf("not done with nothing left: %s", done)
	}
}
