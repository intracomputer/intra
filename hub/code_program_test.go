package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// codeWorld is a real hub whose Code program finds only the commands a test puts in bin: never the
// person's gh, Finder or editors.
type codeWorld struct {
	*engineHub
	bin, calls string
}

func startCodeWorld(t *testing.T) codeWorld {
	t.Helper()
	base := realTemp(t)
	w := codeWorld{bin: filepath.Join(base, "bin"), calls: filepath.Join(base, "calls")}
	if err := os.MkdirAll(w.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	w.engineHub = startEngineHubEnv(t, map[string][]string{
		"code": {"PATH=" + w.bin + ":/usr/bin:/bin", "INTRA_EDITOR_PATH=" + w.bin},
	}, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
	w.command(t, "open", "")
	return w
}

func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// command puts a command in the program's PATH that writes down how it was called, then runs body.
func (w codeWorld) command(t *testing.T, name, body string) {
	t.Helper()
	script := fmt.Sprintf("#!/bin/sh\n{ printf '%%s' %s; printf '|%%s' \"$@\"; echo; } >> '%s'\n%s\n", name, w.calls, body)
	if err := os.WriteFile(filepath.Join(w.bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// called waits for a call that was made in exactly these words.
func (w codeWorld) called(t *testing.T, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		log, _ := os.ReadFile(w.calls)
		if strings.Contains("\n"+string(log), "\n"+want+"\n") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("never called %q; calls:\n%s", want, log)
		}
	}
}

func (w codeWorld) refused(t *testing.T, method, params, want string) {
	t.Helper()
	if code, msg := w.mustErr(method, params); code != -32602 || !strings.Contains(msg, want) {
		t.Fatalf("%s %s: %d %q, want -32602 %q", method, params, code, msg, want)
	}
}

func contains(t *testing.T, what string, raw json.RawMessage, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("%s without %s: %s", what, want, raw)
		}
	}
}

// A repository on GitHub is read and answered through gh: its open pull requests, their comments, an
// answer, a comment on a line of the head, an approval; gh's own words are what a failure says.
func TestCodeReadsAndAnswersGitHubPullRequests(t *testing.T) {
	t.Parallel()
	w := startCodeWorld(t)
	project := realTemp(t)
	writeTree(t, project, map[string]string{"a.txt": "one\n"})
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "init")
	gitRun(t, project, "remote", "add", "origin", "https://github.com/acme/app.git")
	head := gitRun(t, project, "rev-parse", "HEAD")
	gitRun(t, project, "update-ref", "refs/remotes/origin/feature", head)
	w.command(t, "gh", `case "$*" in
"pr list "*) echo '[{"number":7,"title":"Résumé \"x\"","body":null,"author":{"login":"ana","is_bot":false},"headRefName":"feature","baseRefName":"main"}]' ;;
*"-X POST"*"/replies"*) echo '{"id":13,"path":"a.txt","line":1,"body":"done","user":{"login":"me"},"in_reply_to_id":12,"created_at":"2026-12-12T10:00:00Z"}' ;;
*"-X POST"*) echo '{"id":14,"path":"a.txt","line":1,"body":"why","user":{"login":"me"},"created_at":"2026-12-12T10:00:00Z"}' ;;
"api "*) echo '[{"id":12345678901,"path":"a.txt","line":null,"original_line":3,"body":"Hm","user":{"login":"ana"},"created_at":"2026-12-12T10:00:00Z"}]' ;;
*"--approve") echo "Can not approve your own pull request" >&2; exit 1 ;;
esac`)

	here := fmt.Sprintf(`{"cwd":%q}`, project)
	if got := string(w.must("code.prs", here)); got != `{"prs":[{"number":7,"title":"Résumé \"x\"","body":"","author":"ana","head":"feature","base":"main","approved":false}]}` {
		t.Fatalf("code.prs: %s", got)
	}
	chat := w.thread(project)
	linked := w.must("code.pr-link", fmt.Sprintf(`{"threadId":%q,"cwd":%q,"number":7}`, chat, project))
	contains(t, "code.pr-link", linked, `"threadId":"`+chat+`"`, `"number":7`, `"worktree":null`)
	w.refused(t, "code.pr-link", fmt.Sprintf(`{"threadId":%q,"cwd":%q,"number":8}`, chat, project), "number: no open pull request #8")

	record := fmt.Sprintf(`{"key":"pr/%s","value":{"threadId":%q,"number":7,"title":"T","author":"ana","head":"feature","base":"main","repo":"app","cwd":%q,"worktree":%q}}`, chat, chat, project, project)
	if _, rerr := contractCaller(t, w.run)(realHubTrade(t, w.run, "code"), "data.set", record); rerr != nil {
		t.Fatalf("data.set: %+v", rerr)
	}
	contains(t, "code.pr-get", w.must("code.pr-get", here), `"threadId":"`+chat+`"`, `"action":"approve"`)
	comments := w.must("code.pr-comments", fmt.Sprintf(`{"threadId":%q}`, chat))
	contains(t, "code.pr-comments", comments, `"id":"12345678901"`, `"line":3`, `"replyTo":null`)
	answered := w.must("code.pr-comment", fmt.Sprintf(`{"threadId":%q,"replyTo":"12","body":" done "}`, chat))
	contains(t, "an answer", answered, `"id":"13"`, `"replyTo":"12"`)
	w.called(t, "gh|api|-X|POST|repos/{owner}/{repo}/pulls/7/comments/12/replies|-f|body=done")
	w.must("code.pr-comment", fmt.Sprintf(`{"threadId":%q,"path":"a.txt","line":1,"body":"why"}`, chat))
	w.called(t, "gh|api|-X|POST|repos/{owner}/{repo}/pulls/7/comments|-f|body=why|-f|commit_id="+head+"|-f|path=a.txt|-F|line=1|-f|side=RIGHT")
	w.refused(t, "code.pr-comment", fmt.Sprintf(`{"threadId":%q,"body":"why"}`, chat), "path and line")
	if _, msg := w.mustErr("code.pr-act", fmt.Sprintf(`{"threadId":%q,"action":"approve"}`, chat)); msg != "gh pr review 7 --approve: Can not approve your own pull request" {
		t.Fatalf("a refused approval: %q", msg)
	}
}

// What the person types in the secret form lands only in the file the form names, for them alone to
// read: no answer, record or refusal holds it. The file keeps its other lines.
func TestCodeKeepsASecretOnlyInItsFile(t *testing.T) {
	t.Parallel()
	const secret = "made-up-value-that-must-never-leak"
	w := startCodeWorld(t)
	folder := realTemp(t)
	writeTree(t, folder, map[string]string{".env": "APP_NAME=Intra\nexport DEPLOY_KEY=old\nexport OTHER=1\n"})
	chat := w.thread(folder)
	person, agent := w.run.Person, chatToken(t, w.engineHub, chat)
	call := contractCaller(t, w.run)
	ask := func(label string) (id string) {
		t.Helper()
		raw, rerr := call(agent, "code.request-secret", fmt.Sprintf(`{"threadId":%q,"cwd":%q,"label":%q,"reason":"Publishing needs it.",
			"fields":[{"name":"DEPLOY_KEY","label":"Deploy key"},{"name":"HOOK_TOKEN","label":"Hook token","optional":true}]}`, chat, folder, label))
		if rerr != nil {
			t.Fatalf("code.request-secret: %+v", rerr)
		}
		var form struct{ RequestID, Status, Destination string }
		if err := json.Unmarshal(raw, &form); err != nil || form.Status != "pending" || form.Destination != ".env" {
			t.Fatalf("code.request-secret: %s (%v)", raw, err)
		}
		return form.RequestID
	}
	id := ask("Deploy key")
	if again := ask("Deploy key"); again != id {
		t.Fatalf("the same ask made a second card: %s and %s", id, again)
	}
	answer := func(values string) string { return fmt.Sprintf(`{"requestId":%q,"values":%s}`, id, values) }
	w.refused(t, "code.secret-answer", answer(`{"HOOK_TOKEN":"x"}`), "values.DEPLOY_KEY: not empty")
	w.refused(t, "code.secret-answer", answer(`{"NOPE":"x"}`), "values: no field named NOPE")
	for _, bad := range []string{answer(`{"DEPLOY_KEY":"` + secret + `\nx"}`), answer(`"` + secret + `"`)} {
		if _, msg := w.mustErr("code.secret-answer", bad); strings.Contains(msg, secret) {
			t.Fatalf("a refusal holds the secret: %s", msg)
		}
	}
	if _, rerr := call(agent, "code.secret-answer", answer(`{"DEPLOY_KEY":"x"}`)); rerr == nil {
		t.Fatal("an agent answered the person's form")
	}
	seen := []string{string(w.must("code.secret-answer", answer(`{"DEPLOY_KEY":"`+secret+`","HOOK_TOKEN":""}`)))}
	contains(t, "code.secret-answer", json.RawMessage(seen[0]), `"status":"saved"`, `"savedFields":["DEPLOY_KEY"]`)
	status, rerr := call(agent, "code.secret-status", fmt.Sprintf(`{"requestId":%q}`, id))
	if rerr != nil {
		t.Fatalf("code.secret-status: %+v", rerr)
	}
	seen = append(seen, string(status), string(w.must("code.secret-pending", fmt.Sprintf(`{"threadId":%q}`, chat))))
	if seen[2] != `{"requests":[]}` {
		t.Fatalf("an answered form still waits: %s", seen[2])
	}
	path := filepath.Join(folder, ".env")
	env, err := os.ReadFile(path)
	if err != nil || string(env) != "APP_NAME=Intra\nexport OTHER=1\nDEPLOY_KEY="+secret+"\n" {
		t.Fatalf(".env: %q (%v)", env, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf(".env is not the person's alone: %v (%v)", info.Mode(), err)
	}
	w.refused(t, "code.secret-answer", answer(`{"DEPLOY_KEY":"again"}`), "already answered")
	until(t, "the agent to hear that it is saved", func() bool { return strings.Contains(woken(w.engineHub, chat), "DEPLOY_KEY saved in .env.") })
	contains(t, "the row of the answer", json.RawMessage(rowsOf(w.engineHub, chat)), `"secret":{"requestId":"`+id+`","status":"saved"`, `"savedFields":["DEPLOY_KEY"]`)
	if strings.Contains(rowsOf(w.engineHub, chat), secret) {
		t.Fatal("the chat holds the secret")
	}

	id = ask("Another key")
	contains(t, "code.secret-pending", w.must("code.secret-pending", fmt.Sprintf(`{"threadId":%q}`, chat)), id)
	contains(t, "code.secret-decline", w.must("code.secret-decline", fmt.Sprintf(`{"requestId":%q}`, id)), `"status":"declined"`)
	if _, rerr := call(agent, "code.request-secret", fmt.Sprintf(`{"threadId":%q,"cwd":%q,"label":"x","name":"A"}`, chat, realTemp(t))); rerr == nil || rerr.Code != -32602 {
		t.Fatalf("a secret for another folder: %+v", rerr)
	}
	for _, bad := range []string{`"destination":"../.env"`, `"name":"A-B"`} {
		if _, rerr := call(person, "code.request-secret", fmt.Sprintf(`{"threadId":%q,"cwd":%q,"label":"y",%s}`, chat, folder, bad)); rerr == nil || rerr.Code != -32602 {
			t.Fatalf("%s: %+v", bad, rerr)
		}
	}
	err = filepath.WalkDir(w.run.root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		kept, _ := os.ReadFile(path)
		if strings.Contains(string(kept), secret) {
			t.Errorf("the secret is in %s", path)
		}
		return nil
	})
	for _, one := range seen {
		if err != nil || strings.Contains(one, secret) {
			t.Fatalf("the secret is in an answer: %s (%v)", one, err)
		}
	}
}

// Picking a project's folder, finding the repositories in it, showing it in Finder and opening it in
// an editor.
func TestCodeFindsShowsAndOpensProjectFolders(t *testing.T) {
	t.Parallel()
	w := startCodeWorld(t)
	base := realTemp(t)
	writeTree(t, base, map[string]string{
		"api/.git/HEAD": "ref", "Web/.git": "gitdir: /x/.git/worktrees/web\n", "deep/er/lib/.git/HEAD": "ref",
		"node_modules/no/.git/HEAD": "ref", "target/no/.git/HEAD": "ref", ".hidden/no/.git/HEAD": "ref", "api/inner/.git/HEAD": "ref", "run.command": "echo",
	})
	if err := os.Symlink(filepath.Join(base, "api"), filepath.Join(base, "again")); err != nil {
		t.Fatal(err)
	}
	item := func(name, path string, repo bool) string {
		return fmt.Sprintf(`{"name":%q,"path":%q,"isRepo":%v}`, name, filepath.Join(base, path), repo)
	}
	listed := fmt.Sprintf(`{"path":%q,"parent":%q,"entries":[%s,%s,%s,%s,%s]}`, base, filepath.Dir(base),
		item("api", "api", true), item("deep", "deep", false), item("node_modules", "node_modules", false), item("target", "target", false), item("Web", "Web", true))
	if got := string(w.must("code.folders", fmt.Sprintf(`{"path":%q}`, base))); got != listed {
		t.Fatalf("code.folders:\n%s, want\n%s", got, listed)
	}
	w.refused(t, "code.folders", `{"path":"relative"}`, "path: an absolute folder path")
	w.refused(t, "code.folders", fmt.Sprintf(`{"path":%q}`, filepath.Join(base, "run.command")), "isn't a folder")

	var found struct {
		IsRepo, Done, Truncated bool
		Repos                   []struct {
			Name     string
			Worktree bool
		}
	}
	for tries := 0; !found.Done; tries++ {
		raw := w.must("code.repos", fmt.Sprintf(`{"path":%q,"scanId":"1"}`, base))
		if err := json.Unmarshal(raw, &found); err != nil || tries > 100 {
			t.Fatalf("code.repos: %s (%v)", raw, err)
		}
	}
	// A link to a repository is that repository, under the name that came first.
	if got := fmt.Sprint(found.Repos); got != "[{Web true} {again false} {deep/er/lib false}]" || found.IsRepo || found.Truncated {
		t.Fatalf("code.repos: %+v", found)
	}
	contains(t, "a repository itself", w.must("code.repos", fmt.Sprintf(`{"path":%q}`, filepath.Join(base, "api"))), `"isRepo":true`, `"done":true`)

	file := filepath.Join(base, "run.command")
	contains(t, "code.reveal", w.must("code.reveal", fmt.Sprintf(`{"path":%q}`, file)), `"shown":true`)
	w.called(t, "open|-R|"+file)
	for _, bad := range []string{"-a", "relative.zip", "", filepath.Join(base, "gone")} {
		w.refused(t, "code.reveal", fmt.Sprintf(`{"path":%q}`, bad), "path: ")
	}

	w.command(t, "zed", "")
	w.command(t, "cursor", "sleep 5")
	if got := string(w.must("code.editors", `{}`)); got != `{"editors":[{"id":"cursor","label":"Cursor"},{"id":"zed","label":"Zed"}]}` {
		t.Fatalf("code.editors: %s", got)
	}
	began := time.Now()
	contains(t, "code.open-editor", w.must("code.open-editor", fmt.Sprintf(`{"editor":"cursor","path":%q}`, base)), `"opened":true`)
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("opening waited for the editor: %s", took)
	}
	w.called(t, "cursor|--classic|--new-window|"+base)
	w.refused(t, "code.open-editor", fmt.Sprintf(`{"editor":"vim","path":%q}`, base), "no editor named vim")
	w.refused(t, "code.open-editor", `{"editor":"zed","path":"/no/such/folder"}`, "no folder at")
	if _, msg := w.mustErr("code.open-editor", fmt.Sprintf(`{"editor":"vscode","path":%q}`, base)); msg != "VS Code is not installed" {
		t.Fatalf("an editor that isn't there: %q", msg)
	}
}

// An agent arranges the person's thread groups through one tool. Everything else the sidebar keeps stays
// as it was, agents that do it at the same moment lose nothing of each other, and the plug-in's data
// itself stays closed to them.
func TestCodeArrangesThreadGroupsForAnAgent(t *testing.T) {
	t.Parallel()
	w := startCodeWorld(t)
	folder := realTemp(t)
	chats := make([]string, 9)
	for i := range chats {
		chats[i] = w.thread(folder)
	}
	agent := w.run.book.IssueBrowserAgent()
	call := func(params string) (string, string) {
		out, rerr := contractCaller(t, w.run)(agent, "code.thread-groups", params)
		if rerr != nil {
			return "", rerr.Message
		}
		return string(out), ""
	}
	must := func(params string, wants ...string) string {
		t.Helper()
		out, why := call(params)
		if why != "" {
			t.Fatalf("%s: %s", params, why)
		}
		contains(t, params, json.RawMessage(out), wants...)
		return out
	}
	refused := func(params, want string) {
		t.Helper()
		if out, why := call(params); !strings.Contains(why, want) {
			t.Fatalf("%s: %q %s, want %q", params, why, out, want)
		}
	}
	saved := func() string {
		return string(w.must("data.get", `{"plugin":"code","key":"sidebar"}`))
	}

	if got := must(`{}`); got != `{"groups":[]}` {
		t.Fatalf("no groups yet: %s", got)
	}
	w.must("data.set", fmt.Sprintf(`{"plugin":"code","key":"sidebar","value":{"folded":{"threads":true},"since":"2026-01-01","groups":[{"id":"g1","name":"Mine","threads":[%q]}],"grouped":1,"later":[1,2]}}`, chats[0]))

	must(fmt.Sprintf(`{"group":"Release","threads":[%q,%q],"color":"green","icon":"rocket-launch","into":"Mine"}`, chats[1], chats[2]),
		`"name":"Release","threads":[{"id":"`+chats[1]+`","title":"Engine workspace"},{"id":"`+chats[2]+`"`, `"color":"green","icon":"rocket-launch","into":"g1"`)
	contains(t, "the sidebar's value", json.RawMessage(saved()), `"folded":{"threads":true}`, `"since":"2026-01-01"`, `"grouped":1`, `"later":[1,2]`, `"look":{"color":3,"icon":"rocket-launch"}`, `"within":"g1"`)
	refused(`{"group":"Mine","into":"Release"}`, "can't go in itself")
	refused(`{"group":"Nowhere","name":"X"}`, "none is called")
	refused(`{"group":"Mine","threads":["nobody"]}`, "no thread is")
	refused(`{"group":"Mine","color":"beige"}`, "purple, pink")
	refused(fmt.Sprintf(`{"threads":[%q]}`, chats[3]), "which one")
	must(`{"group":"Release","name":"0.1.0"}`, `"name":"0.1.0"`)
	if got := must(fmt.Sprintf(`{"out":[%q]}`, chats[0])); !strings.Contains(got, `"id":"g1","name":"Mine","threads":[]`) {
		t.Fatalf("a group that holds another stays: %s", got)
	}
	if got := must(`{"group":"g1","apart":true}`); strings.Contains(got, "Mine") || strings.Contains(got, `"into"`) || !strings.Contains(got, "0.1.0") {
		t.Fatalf("taken apart: %s", got)
	}

	// Six at once.
	done := make(chan string, 6)
	for i := range 6 {
		go func() {
			_, why := call(fmt.Sprintf(`{"group":"G%d","threads":[%q]}`, i, chats[3+i]))
			done <- why
		}()
	}
	for range 6 {
		if why := <-done; why != "" {
			t.Fatalf("one of six at once: %s", why)
		}
	}
	for i := range 6 {
		contains(t, "after six at once", json.RawMessage(saved()), fmt.Sprintf(`"name":"G%d","threads":[%q]`, i, chats[3+i]))
	}
	if _, rerr := contractCaller(t, w.run)(agent, "data.set", `{"plugin":"code","key":"sidebar","value":{}}`); rerr == nil {
		t.Fatal("an agent wrote the plug-in's data")
	}
}
