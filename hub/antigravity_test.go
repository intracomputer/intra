package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// antigravityHub serves Antigravity on a stand-in for `agy`, so a turn takes the whole path (hub,
// Agents, the protocol, a process) and no account.
type antigravityHub struct {
	*engineHub
	log string
}

func startAntigravityHub(t *testing.T, env ...string) antigravityHub {
	t.Helper()
	log := filepath.Join(t.TempDir(), "agy.log")
	return antigravityHub{startEngineHubEnv(t, map[string][]string{"agents": antigravityEnv(log, env...)}), log}
}

func antigravityEnv(log string, more ...string) []string {
	fake, _ := filepath.Abs("../plugins/agents/test/antigravity.py")
	return append([]string{
		"INTRA_AGENTS_MOCK=",
		"INTRA_CLAUDE_MANIFEST_URL=",
		"INTRA_ANTIGRAVITY_BINARY=" + fake,
		"ANTIGRAVITY_FAKE_LOG=" + log,
	}, more...)
}

func (h antigravityHub) listed(t *testing.T, id string) openCodeListed {
	t.Helper()
	var list struct{ Providers []openCodeListed }
	if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	for _, provider := range list.Providers {
		if provider.ID == id {
			return provider
		}
	}
	return openCodeListed{}
}

func (h antigravityHub) settled(t *testing.T) openCodeListed {
	t.Helper()
	return h.settledAs(t, "antigravity")
}

func (h antigravityHub) settledAs(t *testing.T, id string) openCodeListed {
	t.Helper()
	var found openCodeListed
	until(t, id+" is looked at", func() bool {
		found = h.listed(t, id)
		return found.Ready || found.Message != ""
	})
	return found
}

func (h antigravityHub) start(t *testing.T, said string, more ...string) string {
	t.Helper()
	return h.startUnnamed(t, said, append(more, `"title":"Named"`)...)
}

// startUnnamed leaves the name to Antigravity, which is asked for it in a process of its own.
func (h antigravityHub) startUnnamed(t *testing.T, said string, more ...string) string {
	t.Helper()
	h.settled(t)
	var started struct {
		Thread struct{ ID string } `json:"thread"`
	}
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"antigravity","cwd":%q,"text":%q%s}`, t.TempDir(), said, strings.Join(append([]string{""}, more...), ",")))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return started.Thread.ID
}

// heard is what `agy` was sent under a method, one JSON text for each time.
func (h antigravityHub) heard(t *testing.T, method string) []string {
	t.Helper()
	data, _ := os.ReadFile(h.log)
	var said []string
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct {
			Method string
			Params json.RawMessage
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Method == method {
			said = append(said, string(entry.Params))
		}
	}
	return said
}

func (h antigravityHub) processes() []int {
	data, _ := os.ReadFile(h.log)
	var pids []int
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct{ Started int }
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Started > 0 {
			pids = append(pids, entry.Started)
		}
	}
	return pids
}

func TestAntigravityOffersTheModelsOfItsAccount(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	found := h.settled(t)
	if !found.Ready || found.Version != "1.6.1" || len(found.Models) != 2 {
		t.Fatalf("Antigravity: %+v", found)
	}
	if first := found.Models[0]; first.ID != "gemini-pro" || first.Name != "Gemini Pro" || strings.Join(first.Levels, " ") != "low medium high" {
		t.Fatalf("the default: %+v", first)
	}
	if other := found.Models[1]; other.ID != "gemini-flash" || strings.Join(other.Levels, " ") != "low high" {
		t.Fatalf("the other: %+v", other)
	}
	// A look says nothing to a model.
	if len(h.heard(t, "session/prompt")) != 0 {
		t.Fatal("the look did more than look")
	}
	if said := h.heard(t, "authenticate"); len(said) != 1 || said[0] != `{"methodId":"oauth-personal"}` {
		t.Fatalf("authenticate: %v", said)
	}
}

func TestAntigravitySaysHowToFixWhatKeepsItFromRunning(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct{ env, says string }{
		"missing":             {"INTRA_ANTIGRAVITY_BINARY=/nonexistent/agy", "Get it from antigravity.google"},
		"too old":             {"ANTIGRAVITY_FAKE_VERSION=1.4.9", "1.4.9 is too old"},
		"signed out":          {"ANTIGRAVITY_FAKE_SIGNED_OUT=code", "isn't signed in"},
		"signed out, no page": {"ANTIGRAVITY_FAKE_SIGNED_OUT=browser", "isn't signed in"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startAntigravityHub(t, one.env)
			found := h.settled(t)
			if found.Ready || len(found.Models) != 0 || !strings.Contains(found.Message, one.says) {
				t.Fatalf("Antigravity: %+v", found)
			}
			_, why := h.mustErr("threads.start", fmt.Sprintf(`{"provider":"antigravity","cwd":%q,"text":"go"}`, t.TempDir()))
			if !strings.Contains(why, one.says) {
				t.Fatalf("threads.start: %s", why)
			}
		})
	}
}

// Only a person's press may start a Google sign-in. A CLI that starts one by itself when it is looked
// at, or asked for a chat, is ended there: nobody sees a browser, and the list says it is signed out.
func TestALookAtAntigravityNeverStartsASignIn(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"link", "page", "code", "browser"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			opened := filepath.Join(t.TempDir(), "opened")
			browser := filepath.Join(t.TempDir(), "browser")
			if err := os.WriteFile(browser, []byte("#!/bin/sh\necho \"$1\" >>"+opened+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			h := startAntigravityHub(t, "ANTIGRAVITY_FAKE_SIGNED_OUT="+how, "BROWSER="+browser+" %s", "SSH_CONNECTION=")
			began := time.Now()
			found := h.settled(t)
			if found.Ready || found.SignedIn == nil || *found.SignedIn || !strings.Contains(found.Message, "isn't signed in") {
				t.Fatalf("Antigravity: %+v", found)
			}
			if _, why := h.mustErr("threads.start", fmt.Sprintf(`{"provider":"antigravity","cwd":%q,"text":"go"}`, t.TempDir())); !strings.Contains(why, "isn't signed in") {
				t.Fatalf("threads.start: %s", why)
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Fatalf("it waited %s for a sign-in", took)
			}
			log, _ := os.ReadFile(h.log)
			if _, err := os.Stat(opened); err == nil || strings.Contains(string(log), `"opened"`) {
				t.Fatalf("a page was opened: %s", log)
			}
			until(t, "its processes end", func() bool {
				for _, pid := range h.processes() {
					if syscall.Kill(pid, 0) == nil {
						return false
					}
				}
				return true
			})
		})
	}
}

// A person signs in to Antigravity from the app: Google's page, the code it shows, and its models are
// there. Removing the account signs it out, and the provider stays to sign in to again.
func TestAPersonSignsInToAntigravityInTheAppAndOut(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t, "ANTIGRAVITY_FAKE_ACCOUNTS=1", "DISPLAY=:0")
	if found := h.settled(t); found.Ready || !found.SignsIn || found.SignedIn == nil || *found.SignedIn {
		t.Fatalf("signed out: %+v", found)
	}
	signIn := func() string {
		t.Helper()
		var page struct{ URL string }
		if err := json.Unmarshal(h.must("providers.sign-in", `{"provider":"antigravity"}`), &page); err != nil || !strings.HasPrefix(page.URL, "https://accounts.google.com/o/oauth2/auth?") {
			t.Fatalf("the page: %q (%v)", page.URL, err)
		}
		return page.URL
	}
	step := func() string { return signInStep(t, h.engineHub) }

	page := signIn()
	if again := signIn(); again != page || step() != "waiting antigravity" {
		t.Fatalf("while it waits: %q, %s", step(), again)
	}
	if _, why := h.mustErr("threads.start", fmt.Sprintf(`{"provider":"antigravity","cwd":%q,"text":"go"}`, t.TempDir())); why == "" {
		t.Fatal("a chat began while the account changes")
	}
	if _, why := h.mustErr("providers.sign-in-code", `{"code":"two words"}`); !strings.Contains(why, "Paste the code") {
		t.Fatalf("no code: %s", why)
	}
	h.must("providers.sign-in-cancel", `{}`)
	if now := step(); now != "" {
		t.Fatalf("cancelled: %q", now)
	}

	signIn()
	h.must("providers.sign-in-code", `{"code":"4/wrong"}`)
	until(t, "the wrong code is told", func() bool { return strings.HasPrefix(step(), "failed antigravity Antigravity could not finish") })

	signIn()
	h.must("providers.sign-in-code", `{"code":" 4/good "}`)
	until(t, "it is signed in", func() bool { found := h.settled(t); return found.Ready && len(found.Models) == 2 && step() == "" })
	thread := h.start(t, "hello")
	followUntilIdle(t, h.engineHub, thread)
	if rows := standsAt(t, h.engineHub, thread).Rows; rows[len(rows)-1].Text != "Hello from Antigravity." {
		t.Fatalf("the chat: %+v", rows)
	}

	h.must("providers.remove", `{"provider":"antigravity"}`)
	if found := h.settled(t); found.Ready || !found.SignsIn || len(found.Models) != 0 || !strings.Contains(found.Message, "isn't signed in") {
		t.Fatalf("signed out again: %+v", found)
	}
	if len(h.heard(t, "logout")) != 1 {
		t.Fatal("`agy` was not told")
	}
	if log, _ := os.ReadFile(h.log); strings.Contains(string(log), `"opened"`) {
		t.Fatalf("a page was opened: %s", log)
	}
	signIn()
}

// Another account has a name and a profile of its own. The first goes on while it is signed in to, and stays when it is removed.
func TestASecondAntigravityAccountIsAddedAndRemoved(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t, "ANTIGRAVITY_FAKE_ACCOUNTS=1")
	h.settled(t)
	signIn := func(id string) {
		t.Helper()
		h.must("providers.sign-in", fmt.Sprintf(`{"provider":%q}`, id))
	}
	chat := func(id string) string {
		t.Helper()
		var started struct{ Thread struct{ ID string } }
		if err := json.Unmarshal(h.must("threads.start", fmt.Sprintf(`{"provider":%q,"cwd":%q,"text":"hello","title":"Named"}`, id, t.TempDir())), &started); err != nil {
			t.Fatal(err)
		}
		followUntilIdle(t, h.engineHub, started.Thread.ID)
		if rows := standsAt(t, h.engineHub, started.Thread.ID).Rows; rows[len(rows)-1].Text != "Hello from Antigravity." {
			t.Fatalf("the chat on %s: %+v", id, rows)
		}
		return started.Thread.ID
	}
	// The profile the last `agy` was started on.
	profile := func() string {
		log, _ := os.ReadFile(h.log)
		found := ""
		for _, line := range strings.Split(string(log), "\n") {
			var began struct{ Args []string }
			if json.Unmarshal([]byte(line), &began) == nil && len(began.Args) > 2 {
				found = began.Args[2]
			}
		}
		return found
	}

	signIn("antigravity")
	h.must("providers.sign-in-code", `{"code":"4/good"}`)
	until(t, "the first is signed in", func() bool { return h.settled(t).Ready })
	chat("antigravity")
	first := profile()

	second := addClaude(t, h.engineHub, `{"provider":"antigravity","name":"Work"}`)
	if found := h.settledAs(t, second); second == "antigravity" || found.Ready || !found.SignsIn || !strings.Contains(found.Message, "isn't signed in") {
		t.Fatalf("added: %s %+v", second, found)
	}
	signIn(second)
	if now := signInStep(t, h.engineHub); now != "waiting "+second {
		t.Fatalf("under way: %q", now)
	}
	if _, why := h.mustErr("providers.sign-in", `{"provider":"antigravity"}`); !strings.Contains(why, "in progress") {
		t.Fatalf("two at a time: %s", why)
	}
	chat("antigravity")
	h.must("providers.sign-in-code", `{"code":"4/good"}`)
	until(t, "the second is signed in", func() bool { return h.settledAs(t, second).Ready })
	thread := chat(second)
	own := profile()
	if stat, err := os.Stat(own); err != nil || own == first || stat.Mode().Perm() != 0o700 {
		t.Fatalf("its profile: %s, beside %s (%v)", own, first, err)
	}
	if out := string(h.must("providers.usage", `{}`)); strings.Count(out, "synthetic@example.com") != 2 {
		t.Fatalf("what is left of both: %s", out)
	}

	h.must("providers.remove", fmt.Sprintf(`{"provider":%q}`, second))
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatalf("its profile stayed: %v", err)
	}
	if found := h.listed(t, second); found.ID != "" {
		t.Fatalf("still listed: %+v", found)
	}
	if _, why := h.mustErr("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"more"}`, thread)); why == "" {
		t.Fatal("its chat went on")
	}
	if found := h.settled(t); !found.Ready || len(h.heard(t, "logout")) != 1 {
		t.Fatalf("the first: %+v", found)
	}
	chat("antigravity")
}

// It runs on a profile of Intra's, for nobody else to read, with the person's own skills and rules in
// it, and takes no key from the environment for its sign-in.
func TestAntigravityHasAProfileOfItsOwn(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeTree(t, home, map[string]string{".gemini/config/skills/review/SKILL.md": "x", ".gemini/GEMINI.md": "Be brief."})
	h := startAntigravityHub(t, "HOME="+home, "GEMINI_API_KEY=not-this", "google_api_key=nor-this", "GEMINI_HOME=/nor/here")
	h.settled(t)
	log, _ := os.ReadFile(h.log)
	var began struct {
		Args []string
		Env  map[string]string
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(log), "\n", 2)[0]), &began); err != nil || len(began.Args) != 5 {
		t.Fatalf("the start: %s (%v)", log, err)
	}
	profile := began.Args[2]
	if began.Args[4] != "antigravity-acp" || began.Env["GEMINI_HOME"] != profile || began.Env["GEMINI_API_KEY"]+began.Env["google_api_key"] != "" || began.Env["SSH_CONNECTION"] == "" {
		t.Fatalf("the start: %+v", began)
	}
	for _, folder := range []string{profile, filepath.Join(profile, "antigravity-acp")} {
		if stat, err := os.Stat(folder); err != nil || stat.Mode().Perm() != 0o700 {
			t.Fatalf("%s: %v (%v)", folder, stat, err)
		}
	}
	for _, part := range []string{"config/skills", "GEMINI.md"} {
		if to, err := os.Readlink(filepath.Join(profile, part)); err != nil || to != filepath.Join(home, ".gemini", part) {
			t.Fatalf("%s leads to %q (%v)", part, to, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(profile, "AGENTS.md")); err == nil {
		t.Fatal("a link leads nowhere")
	}
}

func TestAntigravityStreamsThinkingCommandsReadsAndEdits(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "think command read edit child", `"model":"gemini-flash"`, `"reasoning":"low"`)
	rows := claudeRows(t, h.engineHub, thread)
	if got := kindsOf(rows); got != "user_message reasoning tool tool tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if command := rows[2]; command.Tool.Kind != "command" || command.Tool.Detail != "echo TOOL_OK" || strings.TrimSpace(command.Text) != "TOOL_OK" {
		t.Fatalf("command: %+v", command)
	}
	if read := rows[3]; !strings.Contains(read.Tool.Detail+read.Tool.Name, "README.md") {
		t.Fatalf("read: %+v", read)
	}
	if edit := rows[4]; !strings.HasSuffix(edit.Tool.Detail, "hello.txt") {
		t.Fatalf("edit: %+v", edit)
	}
	if rows[5].Text != "Hello from Antigravity." {
		t.Fatalf("answer: %q", rows[5].Text)
	}
	set := strings.Join(h.heard(t, "session/set_config_option"), " ")
	if !strings.Contains(set, `"value":"gemini-flash"`) || !strings.Contains(set, `"value":"low"`) || strings.Contains(set, "yolo") {
		t.Fatalf("what was chosen: %s", set)
	}
}

// It calls a command completed when the shell failed.
func TestACommandThatFailedInAntigravityIsShownSo(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "broken")
	followUntilIdle(t, h.engineHub, thread)
	if rows := claudeRowsNow(t, h.engineHub, thread); kindsOf(rows) != "user_message tool assistant_message" || rows[1].Status != "failed" {
		t.Fatalf("rows: %+v", rows)
	}
}

func TestAntigravityShowsItsSteps(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "steps")
	followUntilIdle(t, h.engineHub, thread)
	out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread)))
	if !strings.Contains(out, "Look") || !strings.Contains(out, "Write") || strings.Contains(out, "update_steps") {
		t.Fatalf("the steps: %s", out)
	}
}

func TestAntigravitysFailureIsToldInItsWords(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "fail")
	followUntilIdle(t, h.engineHub, thread)
	if out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))); !strings.Contains(out, "The model is overloaded.") {
		t.Fatalf("the chat: %s", out)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"again"}`, thread))
	until(t, "it goes on", func() bool {
		rows := standsAt(t, h.engineHub, thread).Rows
		return rows[len(rows)-1].Text == "Hello from Antigravity."
	})
}

func TestThePersonStopsAntigravity(t *testing.T) {
	t.Parallel()
	for name, env := range map[string]string{"told": "ANTIGRAVITY_FAKE_DEAF=", "deaf": "ANTIGRAVITY_FAKE_DEAF=1"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startAntigravityHub(t, env)
			thread := h.start(t, "wait")
			until(t, "Antigravity works", func() bool { return len(standsAt(t, h.engineHub, thread).Rows) > 2 })
			h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
			until(t, "the thread stops", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "idle" })
			if rows := claudeRowsNow(t, h.engineHub, thread); rows[len(rows)-1].Kind != "interrupted" {
				t.Fatalf("rows: %+v", rows)
			}
			if len(h.heard(t, "session/cancel")) != 1 {
				t.Fatal("Antigravity was not told to stop")
			}
			// The chat goes on, in a new process when the old one had to be ended.
			h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"go on"}`, thread))
			until(t, "it goes on", func() bool {
				rows := standsAt(t, h.engineHub, thread).Rows
				return rows[len(rows)-1].Text == "Hello from Antigravity."
			})
			if resumed := len(h.heard(t, "session/resume")); (resumed == 1) != (name == "deaf") {
				t.Fatalf("resumed %d times", resumed)
			}
		})
	}
}

// A new engine goes on with the chat in the same session, and no process outlives its own.
func TestAntigravityResumesAfterARestartAndItsProcessEndsWithTheEngine(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "command")
	followUntilIdle(t, h.engineHub, thread)
	all := h.processes()
	chat := all[len(all)-1]
	if gone(chat) {
		t.Fatalf("the chat's process ended with its turn: %v", all)
	}
	// Killed outright, as with the app: nothing of the engine gets to stop it.
	if err := syscall.Kill(h.run.Programs.Program("agents", "routes").PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	until(t, "the process ends with the engine", func() bool { return gone(chat) })
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"again"}`, thread))
	followUntilIdle(t, h.engineHub, thread)
	if resumed := h.heard(t, "session/resume"); len(resumed) != 1 {
		t.Fatalf("resumed: %v", resumed)
	}
	var sessions []string
	for _, prompt := range h.heard(t, "session/prompt") {
		var said struct{ SessionID string }
		if err := json.Unmarshal([]byte(prompt), &said); err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, said.SessionID)
	}
	if len(sessions) != 2 || sessions[0] == "" || sessions[0] != sessions[1] {
		t.Fatalf("the sessions prompted: %v", sessions)
	}
}

// replies is what the app answered the agent's own requests with.
func (h antigravityHub) replies(t *testing.T) string {
	t.Helper()
	data, _ := os.ReadFile(h.log)
	var said []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"id":"agy-`) {
			said = append(said, line)
		}
	}
	return strings.Join(said, "\n")
}

func TestAntigravityAsksBeforeItRunsACommand(t *testing.T) {
	t.Parallel()
	for decision, told := range map[string]string{"accept": "once", "acceptForSession": "always", "decline": "no"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			h := startAntigravityHub(t)
			thread := h.start(t, "careful", `"permission":"ask"`)
			row := asked(t, h.engineHub, thread)
			if row.Request.Kind != "approval" || row.Request.Command != "echo TOOL_OK" {
				t.Fatalf("the card: %+v", *row.Request)
			}
			answer(t, h.engineHub, thread, row.Request.RequestID, fmt.Sprintf(`"decision":%q`, decision))
			followUntilIdle(t, h.engineHub, thread)
			if replies := h.replies(t); strings.Count(replies, "\n") != 0 || !strings.Contains(replies, fmt.Sprintf(`"optionId":%q`, told)) {
				t.Fatalf("Antigravity was told %s", replies)
			}
		})
	}
}

// With full access nobody is asked.
func TestAntigravityRunsWhatItMay(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "careful change", `"permission":"full"`)
	followUntilIdle(t, h.engineHub, thread)
	if replies := h.replies(t); strings.Count(replies, `"optionId":"once"`) != 2 {
		t.Fatalf("Antigravity was told %s", replies)
	}
}

func TestAnEditThePersonAllowsAntigravityChangesTheFile(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "change", `"permission":"ask"`)
	card := asked(t, h.engineHub, thread)
	if !strings.HasSuffix(card.Request.Path, "hello.txt") {
		t.Fatalf("the card: %+v", *card.Request)
	}
	file := filepath.Join(standsAt(t, h.engineHub, thread).Thread.Cwd, "hello.txt")
	if _, err := os.Stat(file); err == nil {
		t.Fatal("the file was written before the person allowed it")
	}
	answer(t, h.engineHub, thread, card.Request.RequestID, `"decision":"accept"`)
	followUntilIdle(t, h.engineHub, thread)
	if written, err := os.ReadFile(file); err != nil || string(written) != "hello" {
		t.Fatalf("the file: %q (%v)", written, err)
	}
}

func TestAntigravitysQuestionGoesOnWithTheAnswer(t *testing.T) {
	t.Parallel()
	for said, told := range map[string]string{"Blue": `"content":{"q1":"2"}`, "Green": `"content":{"q1_other":"Green"}`} {
		t.Run(said, func(t *testing.T) {
			t.Parallel()
			h := startAntigravityHub(t)
			thread := h.start(t, "question")
			row := asked(t, h.engineHub, thread)
			if len(row.Request.Questions) != 1 {
				t.Fatalf("the card: %+v", *row.Request)
			}
			answer(t, h.engineHub, thread, row.Request.RequestID, fmt.Sprintf(`"answers":{%q:[%q]}`, row.Request.Questions[0].ID, said))
			followUntilIdle(t, h.engineHub, thread)
			if replies := h.replies(t); !strings.Contains(replies, told) {
				t.Fatalf("Antigravity was told %s", replies)
			}
		})
	}
}

// A Stop answers what it asked, for it waits for that.
func TestStoppingAntigravityCallsOffItsQuestion(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "careful", `"permission":"ask"`)
	asked(t, h.engineHub, thread)
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	until(t, "the thread stops", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "idle" })
	until(t, "Antigravity is answered", func() bool { return strings.Contains(h.replies(t), `"outcome":"cancelled"`) })
}

func TestAMessageSteersAndAnotherQueuesBehindAntigravity(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "wait")
	until(t, "Antigravity works", func() bool { return len(standsAt(t, h.engineHub, thread).Rows) > 2 })
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"command","queue":true}`, thread))
	h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"also this"}`, thread))
	until(t, "the steer and then the queued message are answered", func() bool {
		now := standsAt(t, h.engineHub, thread)
		return now.Thread.Status == "idle" && len(h.heard(t, "session/prompt")) == 3
	})
	var said []string
	for _, row := range claudeRowsNow(t, h.engineHub, thread) {
		if row.Kind == "user_message" || row.Kind == "assistant_message" {
			said = append(said, row.Text)
		}
	}
	if got := strings.Join(said, "|"); got != "wait|Working on it. |also this|And that too.|command|Hello from Antigravity." {
		t.Fatalf("the chat: %s", got)
	}
}

// It may read the chat's folder through the app, and nothing beside it.
func TestAntigravityReadsThroughTheAppOnlyInItsFolder(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	h.settled(t)
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("a note"), 0o644); err != nil {
		t.Fatal(err)
	}
	var started struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(h.must("threads.start", fmt.Sprintf(`{"provider":"antigravity","cwd":%q,"text":"view peek","title":"Named"}`, folder)), &started); err != nil {
		t.Fatal(err)
	}
	followUntilIdle(t, h.engineHub, started.Thread.ID)
	rows := claudeRowsNow(t, h.engineHub, started.Thread.ID)
	said := ""
	for _, row := range rows {
		if row.Kind == "assistant_message" {
			said += row.Text
		}
	}
	if !strings.Contains(said, `Read "a note"`) || !strings.Contains(said, "Read null") {
		t.Fatalf("the chat: %+v", rows)
	}
	if rows[1].Kind != "tool" || rows[1].Status != "completed" {
		t.Fatalf("the read: %+v", rows[1])
	}
}

func TestAnAttachedImageReachesAntigravity(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	files := `"attachments":[{"name":"dot.png","type":"image/png","data":"iVBORw0KGgo="},{"name":"notes.txt","type":"text/plain","data":"aGVsbG8="}]`
	followUntilIdle(t, h.engineHub, h.start(t, "look", files))
	prompts := strings.Join(h.heard(t, "session/prompt"), "\n")
	for _, want := range []string{`\"dot.png\" is saved at: `, `{"type":"image","data":"iVBORw0KGgo=","mimeType":"image/png"}`, `"text":"hello"`} {
		if !strings.Contains(prompts, want) {
			t.Errorf("the prompt has no %s: %s", want, prompts)
		}
	}
}

func TestAntigravityHasTheAppsTools(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins, log := pluginsFolder(t, repo), filepath.Join(t.TempDir(), "agy.log")
	// The hub offers its tools only where its command is beside the plug-ins; the fake never runs it.
	if err := os.WriteFile(filepath.Join(filepath.Dir(plugins), "intra"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      lineLog{t},
		Env:      map[string][]string{"agents": antigravityEnv(log)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	h := antigravityHub{&engineHub{t: t, run: run}, log}
	rows := claudeRows(t, h.engineHub, h.start(t, "app"))
	if len(rows) != 3 || rows[1].Tool.Name != "browser_run" {
		t.Fatalf("the call: %+v", rows)
	}
	if opened := h.heard(t, "session/new"); !strings.Contains(opened[len(opened)-1], `"eagerMcpServers":["intra"]`) {
		t.Fatalf("the chat was opened with %v", opened)
	}
}

// A chat with Gemini Helium, which is asked to think little.
func startRecordedAntigravity(t *testing.T, scenario, said string) (chat, antigravityHub, string) {
	t.Helper()
	c := recordedChat(t, "antigravity", scenario)
	h := startAntigravityHub(t, c.env...)
	c.until(t, "Antigravity is looked at", func() bool {
		found := h.listed(t, "antigravity")
		if found.Message != "" {
			t.Fatalf("Antigravity can't run: %s", found.Message)
		}
		return found.Ready
	})
	var started struct{ Thread struct{ ID string } }
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"antigravity","title":"Recorded","permission":"ask","model":"gemini-helium","reasoning":"low","cwd":%q,"text":%q}`, c.folder, said))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return c, h, started.Thread.ID
}

// goesOn sends another message, and gives the chat when it is answered.
func (c chat) goesOn(t *testing.T, h antigravityHub, thread, said string) []askRow {
	t.Helper()
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":%q}`, thread, said))
	var rows []askRow
	c.until(t, "the next message is answered", func() bool {
		now := standsAt(t, h.engineHub, thread)
		rows = now.Rows
		last := rows[len(rows)-1]
		return now.Thread.Status == "idle" && last.Kind == "assistant_message" && last.Text != ""
	})
	return rows
}

// The person allows the one command it asks for.
func TestARecordedAntigravityChat(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedAntigravity(t, "chat", "Run exactly `echo intra-ok` in the shell. Then answer in one short sentence.")
	cards := c.answered(t, h.engineHub, thread, func(card askRow) string {
		if card.Request.Command == "echo intra-ok" {
			return "accept"
		}
		return "decline"
	})
	rows := claudeRowsNow(t, h.engineHub, thread)
	if len(cards) != 1 || cards[0].Request.Command != "echo intra-ok" {
		t.Fatalf("the cards: %+v; the chat: %+v", cards, rows)
	}
	ran := false
	for _, row := range rows {
		ran = ran || (row.Kind == "tool" && row.Tool.Kind == "command" && row.Status == "completed" && strings.TrimSpace(row.Text) == "intra-ok")
	}
	if last := rows[len(rows)-1]; !ran || last.Kind != "assistant_message" {
		t.Fatalf("the chat: %+v", rows)
	}
}

// It makes a file, changes it, and knows of both at the next message.
func TestARecordedAntigravityEdit(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedAntigravity(t, "edit", "Use your file tools, not the shell. Create notes.txt in this folder with the one line `hello`. Then, in a second step, edit that file so the line is `hello intra`. Then answer in one short sentence.")
	cards := c.answered(t, h.engineHub, thread, func(card askRow) string {
		if card.Request.Command == "" && filepath.Base(card.Request.Path) == "notes.txt" {
			return "accept"
		}
		return "decline"
	})
	rows := claudeRowsNow(t, h.engineHub, thread)
	if len(cards) != 2 {
		t.Fatalf("the cards: %+v; the chat: %+v", cards, rows)
	}
	edits := 0
	for _, row := range rows {
		if row.Kind == "tool" && row.Status == "completed" && strings.HasSuffix(row.Tool.Detail, "notes.txt") {
			edits++
		}
	}
	if edits != 2 {
		t.Fatalf("the chat: %+v", rows)
	}
	if c.real {
		if written, err := os.ReadFile(filepath.Join(c.folder, "notes.txt")); err != nil || strings.TrimSpace(string(written)) != "hello intra" {
			t.Fatalf("the file: %q (%v)", written, err)
		}
	}
	after := c.goesOn(t, h, thread, "Which file did you make? Answer with its name only, and use no tools.")
	if last := after[len(after)-1]; !strings.Contains(last.Text, "notes.txt") {
		t.Fatalf("the chat: %+v", after)
	}
}

// The person stops it while it writes, and the chat goes on.
func TestARecordedAntigravityStop(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedAntigravity(t, "interrupt", "Write a 1500-word essay on the history of lighthouses. Use no tools.")
	c.until(t, "Antigravity writes", func() bool {
		now := standsAt(t, h.engineHub, thread)
		return now.Thread.Status == "running" && now.Rows[len(now.Rows)-1].Kind == "assistant_message"
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	c.until(t, "the thread stops", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "idle" })
	if rows := claudeRowsNow(t, h.engineHub, thread); rows[len(rows)-1].Kind != "interrupted" {
		t.Fatalf("rows: %+v", rows)
	}
	after := c.goesOn(t, h, thread, "Never mind the essay. What was it about? Answer in one word.")
	if last := after[len(after)-1]; !strings.Contains(strings.ToLower(last.Text), "lighthouse") {
		t.Fatalf("the chat: %+v", after)
	}
}
