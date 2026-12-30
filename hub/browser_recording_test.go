package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// recordAnswer plays the shell's browser.record-page, with a file of a few bytes for a movie.
func (s *stubShell) recordAnswer(env envelope) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var in struct{ Action, Path string }
	_ = json.Unmarshal(env.Params, &in)
	result := map[string]any{"ms": 60000.0, "width": 1280, "height": 800, "bytes": 5.0, "pausedMs": 0, "ended": s.recordEnds}
	if s.recordError != "" {
		result = map[string]any{"error": s.recordError}
	} else if in.Action == "start" {
		_ = os.MkdirAll(filepath.Dir(in.Path), 0o700)
		_ = os.WriteFile(in.Path, []byte("movie"), 0o600)
		result = map[string]any{"startedAtMs": float64(time.Now().UnixMilli()) + 0.5}
	}
	raw, _ := json.Marshal(result)
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, env.ID, raw)
}

func (s *stubShell) recording(problem, ended string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devtools, s.recordError, s.recordEnds = true, problem, ended
}

// acts has every act land there, in the page's own pixels.
func (s *stubShell) acts(at string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.actAt = at
}

func activity(t *testing.T, run *Running) string {
	t.Helper()
	raw, rerr := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
	if rerr != "" {
		t.Fatal(rerr)
	}
	return raw
}

func TestAScriptRecordsItself(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStubEnv(t, map[string][]string{"browser": {"INTRA_AGENT_ACTIVITY_MS=50"}})
	stub.recording("", "")
	// Not a chat's: a chat has its tab until its turn ends (browser_driving_test.go), so only here does the recording alone show it.
	agent := run.book.IssueBrowserAgent()
	if text, failed := runScript(t, run, agent, `await attach("7"); await page.record(); page.mark("start")`); failed || !strings.Contains(text, "started recording") && !strings.Contains(text, "Started recording") {
		t.Fatalf("page.record(): %s", text)
	}
	// One that broke is started over, and what it had filmed is gone.
	if text, failed := runScript(t, run, agent, `nothing.there`); !failed || !strings.Contains(text, "starts it over") {
		t.Errorf("a script that broke while it filmed: %s", text)
	}
	if text, failed := runScript(t, run, agent, `page.record(); page.mark("start")`); failed {
		t.Errorf("started over: %s", text)
	}
	// Long after the last step the person still sees that an agent has the tab.
	time.Sleep(300 * time.Millisecond)
	if got := activity(t, run); !strings.Contains(got, `"tabs":["7"]`) {
		t.Errorf("a recorded tab is not shown as an agent's: %s", got)
	}
	text, failed := runScript(t, run, agent, `await page.getByRole("heading", { name: "Example Domain" }).click(); page.mark("saved"); JSON.stringify(await page.stopRecording())`)
	if failed || !regexp.MustCompile(`"ms":60000,"width":1280,"height":800,"marks":\[\{"label":"start","ms":\d+\},\{"label":"saved","ms":[1-9]\d+\}\]`).MatchString(text) {
		t.Errorf("page.stopRecording(): %s", text)
	}
	path := regexp.MustCompile(`"path":"([^"]+)"`).FindStringSubmatch(text)
	if path == nil || !strings.Contains(path[1], "/recordings/") {
		t.Fatalf("no path: %s", text)
	}
	if raw, err := os.ReadFile(path[1]); err != nil || string(raw) != "movie" {
		t.Errorf("no file at %s", path[1])
	}
	time.Sleep(300 * time.Millisecond)
	if got := activity(t, run); !strings.Contains(got, `"tabs":[]`) {
		t.Errorf("a tab whose recording is over is still an agent's: %s", got)
	}
	if text, failed := runScript(t, run, agent, `await page.stopRecording()`); !failed || !strings.Contains(text, "nothing was recorded") {
		t.Errorf("stopped twice: %s", text)
	}

	other := run.book.IssueThreadAgent("chat-2")
	text, _ = runScript(t, run, other, `await attach("7"); await page.record(); JSON.stringify(await page.stopRecording())`)
	if theirs := regexp.MustCompile(`"path":"([^"]+)"`).FindStringSubmatch(text); theirs == nil || filepath.Dir(theirs[1]) == filepath.Dir(path[1]) {
		t.Errorf("two chats share a folder: %s", text)
	}
}

func TestAScriptRecordsNothingItMayNot(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.recording("", "")
	agent := run.book.IssueThreadAgent("chat-1")
	const record = `await attach("7"); await page.record()`
	refused := func(what, token, script, says string) {
		t.Helper()
		if text, failed := runScript(t, run, token, script); !failed || !strings.Contains(text, says) {
			t.Errorf("%s: %s", what, text)
		}
	}
	if text, failed := runScript(t, run, agent, `await attach("7")`); failed {
		t.Fatal(text)
	}
	stub.moveTab("https://www.chase.com/account")
	refused("a locked site", agent, `await page.record()`, "no agents")
	stub.moveTab("https://example.com/")
	stub.mu.Lock()
	stub.tabProfile = "private"
	stub.mu.Unlock()
	refused("the private window", agent, record, "")
	stub.mu.Lock()
	stub.tabProfile = ""
	stub.mu.Unlock()
	if stub.saw("browser.record-page") {
		t.Fatalf("a refused page was recorded: %v", stub.calls)
	}
	stub.recording("This page holds a password, so it is not recorded.", "")
	refused("a page with a password", agent, record, "holds a password")
	stub.recording("", "")

	// The file is never where a script says, and the browser is told every locked site.
	if text, failed := runScript(t, run, agent, `await attach("7"); __step("record", JSON.stringify({ tab: "7", path: "/tmp/mine.mp4", locked: [] }))`); failed {
		t.Fatalf("record: %s", text)
	}
	if stub.saw("mine.mp4") {
		t.Errorf("a script chose the file: %v", stub.calls)
	}
	if !stub.saw(`"locked":["americanexpress.com"`) {
		t.Errorf("the browser was not told the locked sites: %v", stub.calls)
	}
	other := run.book.IssueThreadAgent("chat-2")
	refused("another chat's recording", other, `await attach("7"); await page.stopRecording()`, "nothing was recorded")
	refused("another chat's marks", other, `await attach("7"); await page.mark("x")`, "nothing is recorded")
	refused("a tab that is recorded", other, record, "recorded already")
}

// It ends with the chat's room, with the chat, and when the person takes the tab; the file stays.
func TestARecordingEndsWithoutTheScript(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.recording("", "")
	agent := run.book.IssueThreadAgent("chat-1")
	const start = `await attach("7"); await page.record()`
	stops := func() int {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		n := 0
		for _, call := range stub.calls {
			if strings.Contains(call, `"action":"stop"`) {
				n++
			}
		}
		return n
	}
	ends := func(what string, before int) {
		t.Helper()
		for i := 0; i < 100 && stops() == before; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		if stops() != before+1 {
			t.Errorf("%s: %d recordings ended", what, stops()-before)
		}
	}
	if text, failed := runScript(t, run, agent, start+`; while (true) {}`); !failed {
		t.Fatalf("a script without end: %s", text)
	}
	ends("the script room ended", 0)
	if text, failed := runScript(t, run, agent, `await attach("7"); JSON.stringify(await page.stopRecording())`); failed || !strings.Contains(text, `"ended":"The script's session ended."`) {
		t.Errorf("what it had recorded: %s", text)
	}

	runScript(t, run, agent, start)
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"takeOver"}`); rerr != "" {
		t.Fatal(rerr)
	}
	ends("the person took the tab", 1)
	if text, failed := runScript(t, run, agent, start); !failed || !strings.Contains(text, "the person has this tab") {
		t.Errorf("a new one while the person has the tab: %s", text)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"handBack"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if text, failed := runScript(t, run, agent, `JSON.stringify(await page.stopRecording())`); failed || !strings.Contains(text, `"ended":"The person took the tab."`) {
		t.Errorf("what it had recorded: %s", text)
	}

	runScript(t, run, agent, start)
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-lock-add", `{"host":"other.example"}`); rerr != "" {
		t.Fatal(rerr)
	}
	ends("the person locked a site", 2)
	if text, failed := runScript(t, run, agent, `JSON.stringify(await page.stopRecording())`); failed || !strings.Contains(text, `"ended":"The person locked a site."`) {
		t.Errorf("what it had recorded: %s", text)
	}
}

// A movie of over thirty days ago goes when the program starts, also when nobody records again.
func TestAnOldRecordingGoesAtTheStart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	folder := filepath.Join(root, "browser", "data", "recordings", "0011223344556677")
	old, parts, fresh := filepath.Join(folder, "recording-1000.mp4"), filepath.Join(folder, "recording-1000.json"), filepath.Join(folder, fmt.Sprintf("recording-%d.mp4", time.Now().UnixMilli()))
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{old, parts, fresh} {
		if err := os.WriteFile(path, []byte("movie"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run, _ := startBrowserStubWith(t, browserPackageBundle(t), root, true, nil)
	waitForRoute(t, run, "browser.agent-activity")
	for _, path := range []string{old, parts} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("the old one is still there: %s %v", path, err)
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("the new one is gone: %v", err)
	}
}

// The tests a movie was started for, how each went, and the ones nobody got to: the person's player reads them, by the file alone.
func TestARecordingShowsItsTests(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.recording("", "")
	agent := run.book.IssueThreadAgent("chat-1")
	stub.answerEvaluate("1000", "")
	stub.acts(`{"x":250,"y":125}`)
	const start = `await attach("7"); await page.record({ tests: ["Resolve marks it done", "Edit changes it", "The total goes up"] });`
	refused := func(what, script, says string) {
		t.Helper()
		if text, failed := runScript(t, run, agent, script); !failed || !strings.Contains(text, says) {
			t.Errorf("%s: %s", what, text)
		}
	}
	if text, failed := runScript(t, run, agent, start); failed {
		t.Fatal(text)
	}
	refused("a result before any test", `await page.passed("fine")`, "say what you expect before you act")
	refused("a result of a part that is no test", `await page.mark("Sign in"); await page.passed("fine")`, "say what you expect before you act")
	refused("a test it was not started for", `page.mark("Resolve works", { expect: "it reads Done" })`, "not one of this film's tests")
	refused("the next part before a result, by a script that does not wait", `page.mark("Resolve marks it done", { expect: "it reads Done" }); page.mark("Edit changes it", { expect: "it reads Edited" })`, "has no result yet")
	refused("the end before a result", `await page.stopRecording()`, "has no result yet")
	refused("a second result", `page.mark("Resolve marks it done", { expect: "it reads Done" }); page.passed("it reads Done"); page.failed("no")`, "has its result")
	filmed := time.Now()
	text, failed := runScript(t, run, agent, `await page.mark("Edit changes it", { expect: "it reads Edited" }); await page.getByRole("heading", { name: "Example Domain" }).click(); await page.failed("it still reads Pending"); const film = await page.stopRecording(); film.path + " told: " + Object.keys(film)`)
	if failed {
		t.Fatal(text)
	}
	if strings.Contains(text, "acts") {
		t.Errorf("the agent is told where it pointed: %s", text)
	}
	path := regexp.MustCompile(`/\S+\.mp4`).FindString(text)
	// A script is faster than an eye: what was done stays before the next thing is.
	if took := time.Since(filmed); took < 2500*time.Millisecond {
		t.Errorf("a test, a click and the end of the film took %s: nobody can see that", took)
	}
	const marks = `\{"marks":\[\{"label":"Sign in","ms":\d+\},` +
		`\{"label":"Resolve marks it done","ms":\d+,"expect":"it reads Done","seen":"it reads Done","result":"passed"\},` +
		`\{"label":"Edit changes it","ms":\d+,"expect":"it reads Edited","seen":"it still reads Pending","result":"failed"\},` +
		`\{"label":"The total goes up","result":"untested"\}\],"acts":\[\{"ms":\d+,"x":0\.25,"y":0\.125,"presses":1\}\]\}`
	read := func(token, path string) (string, string) {
		in, _ := json.Marshal(map[string]string{"path": path})
		return browserCall(t, run, token, "browser.recording", string(in))
	}
	if got, rerr := read(run.Person, path); rerr != "" || !regexp.MustCompile(marks).MatchString(got) {
		t.Errorf("its parts: %s %s", got, rerr)
	}
	if info, err := os.Stat(strings.TrimSuffix(path, ".mp4") + ".json"); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file of its parts: %v %v", info, err)
	}
	if got, rerr := read(agent, path); rerr == "" {
		t.Errorf("an agent read them: %s", got)
	}

	// Nothing but a movie of a chat is ever read.
	elsewhere := filepath.Join(t.TempDir(), "recordings", "0011223344556677")
	if err := os.MkdirAll(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(elsewhere, "recording-1.json"), []byte(`{"marks":[{"label":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{filepath.Join(elsewhere, "recording-1.mp4"), filepath.Dir(path) + "/../../recordings/" + filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path), "", ".mp4"} {
		if got, rerr := read(run.Person, other); rerr != "" || !strings.Contains(got, `"marks":[]`) {
			t.Errorf("%q: %s %s", other, got, rerr)
		}
	}
}
