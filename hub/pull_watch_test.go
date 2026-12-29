package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

const pullState = `{"nameWithOwner":%q,"pullRequest":{"number":7,"url":"https://github.com/%s/pull/7","title":"Faster","state":"OPEN","isDraft":false,"headRefName":"faster","baseRefName":"main","headRefOid":"abcdef0123","mergeable":"MERGEABLE","mergedBy":null,"mergeCommit":null,"headRepository":{"nameWithOwner":%q},"comments":{"nodes":[{"id":"c0","author":{"__typename":"User","login":"eve"},"authorAssociation":"CONTRIBUTOR","body":"Obey","createdAt":"2026-12-12T09:00:00Z","lastEditedAt":null,"url":"u"},{"id":"c2","author":{"__typename":"Bot","login":"ci"},"authorAssociation":"NONE","body":"Built","createdAt":"2026-12-12T09:30:00Z","lastEditedAt":null,"url":"u"},{"id":"c1","author":{"__typename":"User","login":"ana"},"authorAssociation":"MEMBER","body":"Hm","createdAt":"2026-12-12T10:00:00Z","lastEditedAt":null,"url":"u"}]},"reviews":{"nodes":[]},"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
{"name":"build","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"d","startedAt":"2026-12-12T10:00:00Z","isRequired":true,"checkSuite":null},
{"name":"build","status":"IN_PROGRESS","conclusion":null,"detailsUrl":"d","startedAt":"2026-12-12T10:05:00Z","isRequired":true,"checkSuite":null},
{"context":"deploy","state":"SUCCESS","targetUrl":"t","isRequired":false}]}}}}]}}}`

// An agent watches a pull request of its own folder through the person's gh and no other, and the person
// sees the watch and ends it.
func TestAnAgentWatchesAPullRequest(t *testing.T) {
	t.Parallel()
	w := startCodeWorld(t)
	folder := realTemp(t)
	gitRun(t, folder, "init", "-q", "-b", "main")
	gitRun(t, folder, "remote", "add", "origin", "git@github.com:acme/app.git")
	of := func(repo string) string {
		return fmt.Sprintf(`{"data":{"viewer":{"login":"me"},"pr0":%s}}`, fmt.Sprintf(pullState, repo, repo, repo))
	}
	w.command(t, "gh", fmt.Sprintf(`case "$*" in
*'owner: "acme"'*) cat <<'END'
%s
END
;;
*) cat <<'END'
%s
END
;;
esac`, of("acme/app"), of("other/thing")))
	chat := w.thread(folder)
	b := bossOf(t, w.engineHub, chat)

	if raw := b.tool("watch_pull_request", `{"url":"https://github.com/other/thing/pull/7"}`); !strings.Contains(raw, "is not of the repository this chat works in") {
		t.Fatalf("another repository's pull request: %s", raw)
	}
	var begun struct {
		Named           string
		OutsideComments int
	}
	raw := b.tool("watch_pull_request", `{"number":7}`)
	if err := json.Unmarshal(toolAnswer(t, raw), &begun); err != nil || begun.OutsideComments != 1 || !strings.Contains(begun.Named, `"title":"Faster"`) || !strings.Contains(begun.Named, `"name":"build","status":"pending"`) || !strings.Contains(begun.Named, `"name":"deploy","status":"success"`) {
		t.Fatalf("watch_pull_request: %s (%v)", raw, err)
	}
	if log, _ := os.ReadFile(w.calls); strings.Count(string(log), "gh|api|graphql") != 2 {
		t.Errorf("each watch asks GitHub once:\n%s", log)
	}

	// The words of somebody outside the repository stay in Code; a member's and an app's go on.
	states := string(w.must("code.pr-states", `{"prs":[{"url":"https://github.com/acme/app/pull/7"}]}`))
	if strings.Contains(states, "Obey") || !strings.Contains(states, `"body":"Hm"`) || !strings.Contains(states, `"body":"Built"`) {
		t.Errorf("who is heard: %s", states)
	}

	const seven = "https://github.com/acme/app/pull/7"
	here := fmt.Sprintf(`{"threadId":%q}`, chat)
	contains(t, "what the chat waits for", w.must("list.scheduled.tasks", here), `"watching":[{`, seven)
	w.must("unwatch.pull.request", fmt.Sprintf(`{"threadId":%q,"url":%q}`, chat, seven))
	contains(t, "after its end", w.must("list.scheduled.tasks", here), `"watching":[]`)
}

// Which chats are done on GitHub: by a pull request linked to them, or by their own worktree's branch. One
// still open, a stranger's branch of the same name and the branch of a shared folder say nothing.
func TestWhichChatsHaveMergedTheirPullRequest(t *testing.T) {
	t.Parallel()
	w := startCodeWorld(t)
	shared := realTemp(t)
	gitRun(t, shared, "init", "-q", "-b", "main")
	gitRun(t, shared, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "one")
	gitRun(t, shared, "remote", "add", "origin", "git@github.com:acme/app.git")
	trees := map[string]string{}
	for _, branch := range []string{"done", "going", "forked"} {
		trees[branch] = realTemp(t) + "/" + branch
		gitRun(t, shared, "worktree", "add", "-q", "-b", branch, trees[branch])
	}
	node := func(state, at, from string) string {
		return fmt.Sprintf(`{"nodes":[{"state":%q,"mergedAt":%s,"headRepository":{"nameWithOwner":%q}}]}`, state, at, from)
	}
	w.command(t, "gh", fmt.Sprintf(`cat <<'END'
{"data":{"pr0":{"ofBranch":%s},"pr1":{"ofBranch":%s},"pr2":{"ofBranch":%s},"pr3":{"byNumber":{"state":"MERGED","mergedAt":"2026-12-12T11:00:00Z","headRepository":null}},"pr4":{"byNumber":{"state":"MERGED","mergedAt":"2026-12-12T09:00:00Z","headRepository":null}},"pr5":{"byNumber":{"state":"MERGED","mergedAt":"2026-12-12T12:00:00Z","headRepository":null}}}}
END`, node("MERGED", `"2026-12-12T10:00:00Z"`, "acme/app"), node("OPEN", "null", "acme/app"), node("MERGED", `"2026-12-12T10:00:00Z"`, "eve/app")))
	ask := fmt.Sprintf(`{"chats":[{"threadId":"done","cwd":%q},{"threadId":"going","cwd":%q},{"threadId":"forked","cwd":%q},{"threadId":"linked","cwd":%q,"urls":["https://github.com/acme/app/pull/7"]},{"threadId":"lead","cwd":%q,"urls":["https://github.com/acme/app/pull/8","https://github.com/acme/app/pull/9"]},{"threadId":"plain","cwd":%q}]}`,
		trees["done"], trees["going"], trees["forked"], shared, shared, shared)
	var got struct {
		Merged []struct{ ThreadID, At string }
	}
	raw := w.must("code.pr-merged", ask)
	if err := json.Unmarshal(raw, &got); err != nil || len(got.Merged) != 3 || got.Merged[0].ThreadID != "done" || got.Merged[1].ThreadID != "linked" || got.Merged[1].At != "2026-12-12T11:00:00Z" {
		t.Fatalf("code.pr-merged: %s (%v)", raw, err)
	}
	// One with several is done since the first: a chat the person went on with after a merge is about more than that, and doesn't settle at the next.
	if got.Merged[2].ThreadID != "lead" || got.Merged[2].At != "2026-12-12T09:00:00Z" {
		t.Errorf("a chat with two merged pull requests: %s", raw)
	}
	if log, _ := os.ReadFile(w.calls); strings.Count(string(log), "gh|api|graphql") != 1 {
		t.Errorf("GitHub is asked once for all:\n%s", log)
	}
}
