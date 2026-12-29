package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// An agent step on a sensitive control waits at the gate until the person
// approves it; a takeover holds every agent write until the hand back, and a
// gated step the person took over is refused. Only the person may answer. The
// state and the hold are the Browser package's (browser.control-check); the
// hub holds the write at its answer.
func TestAgentGateAndTakeover(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	ctl := func(action string) string {
		result, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"`+action+`"}`)
		if rerr != "" {
			t.Fatalf("agent-control %s: %s", action, rerr)
		}
		return result
	}
	activity := func() string {
		result, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		return result
	}
	waitFor := func(what string, ok func() bool) {
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s (activity %s)", what, activity())
	}
	async := func(method, params string) chan string {
		done := make(chan string, 1)
		go func() {
			result, rerr := browserCall(t, run, agent, method, params)
			done <- result + rerr
		}()
		return done
	}

	// A plain act goes straight through.
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","selector":"a"}`); rerr != "" {
		t.Fatalf("plain act: %s", rerr)
	}

	// Gate: the password step is held, listed, and runs on approval.
	before := stub.count("browser.act")
	done := async("browser.act", `{"tab":"7","kind":"type","selector":"input[type=password]","text":"secret"}`)
	waitFor("the gate", func() bool { return strings.Contains(activity(), `"state":"gate"`) })
	if got := activity(); strings.Contains(got, "secret") || !strings.Contains(got, `"tabs":["7"]`) {
		t.Fatalf("gate listing: %s", got)
	}
	if stub.count("browser.act") != before {
		t.Fatal("the gated step reached the shell before approval")
	}
	if _, rerr := browserCall(t, run, agent, "browser.agent-control", `{"tab":"7","action":"approve"}`); !strings.Contains(rerr, "-32003") {
		t.Fatalf("an agent approved its own gate: %s", rerr)
	}
	ctl("approve")
	if got := <-done; strings.Contains(got, "error") {
		t.Fatalf("approved step: %s", got)
	}
	if stub.count("browser.act") != before+1 {
		t.Fatal("the approved step did not reach the shell")
	}

	// Takeover at the gate: the step is refused, later writes wait for the
	// hand back, reads go on.
	done = async("browser.act", `{"tab":"7","kind":"type","selector":"#password","text":"x"}`)
	waitFor("the second gate", func() bool { return strings.Contains(activity(), `"state":"gate"`) })
	if got := ctl("takeOver"); !strings.Contains(got, `"takeover"`) {
		t.Fatalf("takeover: %s", got)
	}
	if got := <-done; !strings.Contains(got, "took over") {
		t.Fatalf("gated step after takeover: %s", got)
	}
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("a read during takeover: %s", rerr)
	}
	before = stub.count("browser.navigate")
	done = async("browser.navigate", `{"tab":"7","kind":"reload"}`)
	time.Sleep(50 * time.Millisecond)
	if stub.count("browser.navigate") != before {
		t.Fatal("an agent write reached the shell during takeover")
	}
	ctl("handBack")
	if got := <-done; strings.Contains(got, "error") {
		t.Fatalf("held write after hand back: %s", got)
	}
	if strings.Contains(activity(), `"state"`) {
		t.Fatalf("control left after hand back: %s", activity())
	}
}

// The person alone is told who works in a tab and where they pointed last; a watcher hears it again at
// every change, and a tab the person took says nothing of the pointer.
func TestAgentActivitySaysWhoAndWhere(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","x":40,"y":60}`); rerr != "" {
		t.Fatalf("act: %s", rerr)
	}
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","x":90,"y":12,"count":2}`); rerr != "" {
		t.Fatalf("second act: %s", rerr)
	}
	said, rerr := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
	if rerr != "" {
		t.Fatalf("activity: %s", rerr)
	}
	var got struct {
		Work []struct {
			Tab, By string
			Pointer *struct {
				X, Y    float64
				Presses int
			}
		}
	}
	if err := json.Unmarshal([]byte(said), &got); err != nil {
		t.Fatalf("%v in %s", err, said)
	}
	if len(got.Work) != 1 || got.Work[0].Tab != "7" || got.Work[0].By == "" || got.Work[0].By == "person" {
		t.Fatalf("who works: %s", said)
	}
	if p := got.Work[0].Pointer; p == nil || p.X != 90 || p.Y != 12 || p.Presses != 3 {
		t.Fatalf("where it pointed: %s", said)
	}
	if theirs, _ := browserCall(t, run, agent, "browser.agent-activity", `{}`); strings.Contains(theirs, `"work"`) || strings.Contains(theirs, `"by"`) || strings.Contains(theirs, `"hold"`) {
		t.Fatalf("an agent was told who works where: %s", theirs)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"takeOver"}`); rerr != "" {
		t.Fatalf("take over: %s", rerr)
	}
	if held, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); !strings.Contains(held, `"pointer":null`) {
		t.Fatalf("a pointer in the person's tab: %s", held)
	}
}

// A site permission prompt on an agent tab holds every agent write until
// the person answers it — the prompt clearing hands the tab back. A prompt
// on a tab no agent drives holds nothing, and handing back over a prompt
// dismisses its hold until it clears (issue #697). The holds are reconciled
// from the shell's tabs by the Browser package, on the activity poll's way.
func TestPermissionPromptHoldsAgentTab(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	activity := func() string {
		result, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		return result
	}
	waitFor := func(what string, ok func() bool) {
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s (activity %s)", what, activity())
	}
	async := func(method, params string) chan string {
		done := make(chan string, 1)
		go func() {
			result, rerr := browserCall(t, run, agent, method, params)
			done <- result + rerr
		}()
		return done
	}
	setPrompt := func(kind string) {
		stub.mu.Lock()
		stub.tabPrompt = kind
		stub.mu.Unlock()
	}

	// A prompt on a tab no agent drives holds nothing.
	setPrompt("location")
	for i := 0; i < 10; i++ {
		if got := activity(); strings.Contains(got, `"state":"prompt"`) {
			t.Fatalf("prompt held a tab no agent drives: %s", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","selector":"a"}`); rerr != "" {
		t.Fatalf("act on the prompting tab: %s", rerr)
	}

	// Now the tab is the agent's: the prompt holds it, naming what is asked.
	waitFor("the prompt hold", func() bool {
		got := activity()
		return strings.Contains(got, `"state":"prompt"`) && strings.Contains(got, `"your location on example.com"`)
	})
	before := stub.count("browser.act")
	done := async("browser.act", `{"tab":"7","kind":"click","selector":"a"}`)
	time.Sleep(60 * time.Millisecond)
	if stub.count("browser.act") != before {
		t.Fatal("an agent write reached the shell while the prompt waited")
	}
	// One agent's scripts run in turn, so the read is another's.
	if _, rerr := browserCall(t, run, run.book.IssueBrowserAgent(), "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("a read during the prompt hold: %s", rerr)
	}

	// Answering the prompt (it clears) hands the tab back: the held write runs.
	setPrompt("")
	waitFor("the prompt to clear", func() bool { return !strings.Contains(activity(), `"state":"prompt"`) })
	if got := <-done; strings.Contains(got, "error") {
		t.Fatalf("held write after the prompt cleared: %s", got)
	}
	if stub.count("browser.act") != before+1 {
		t.Fatal("the held write did not reach the shell after the prompt cleared")
	}

	// Handing back over a still-waiting prompt dismisses its hold; a
	// different prompt on the tab holds it again.
	setPrompt("camera")
	waitFor("the camera prompt hold", func() bool { return strings.Contains(activity(), `"the camera on example.com"`) })
	result, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"handBack"}`)
	if rerr != "" || !strings.Contains(result, `"running"`) {
		t.Fatalf("hand back over the prompt: %s %s", result, rerr)
	}
	for i := 0; i < 10; i++ {
		if got := activity(); strings.Contains(got, `"state":"prompt"`) {
			t.Fatalf("a dismissed prompt re-held the tab: %s", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	setPrompt("microphone")
	waitFor("the microphone prompt hold", func() bool { return strings.Contains(activity(), `"the microphone on example.com"`) })
}

// A snapshot's own answer tells the gate which controls are sensitive: a step
// by that ref is held, and it runs once the person approves it. The refs are
// the Browser package's (browser.control-snapshot), kept before the caller
// hears of the tree.
func TestAgentGateFromSnapshot(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	activity := func() string {
		result, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		return result
	}
	waitFor := func(what string, ok func() bool) {
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s (activity %s)", what, activity())
	}
	stub.mu.Lock()
	stub.sensitiveSnapshot = true
	stub.mu.Unlock()
	if !strings.Contains(activity(), `"tabs":[]`) {
		t.Fatalf("activity before any agent call: %s", activity())
	}
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("agent snapshot: %s", rerr)
	}
	// A step to the snapshot's plain heading goes on; the password field's is
	// held, and its step names the control, never the text.
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" {
		t.Fatalf("act on a plain node: %s", rerr)
	}
	before := stub.count("browser.act")
	done := make(chan string, 1)
	go func() {
		result, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"type","ref":"n1","text":"hunter2"}`)
		done <- result + rerr
	}()
	waitFor("the gate from the snapshot", func() bool {
		got := activity()
		return strings.Contains(got, `"state":"gate"`) && strings.Contains(got, `type into \"Password\"`)
	})
	if stub.count("browser.act") != before {
		t.Fatal("the step on the snapshot's password field reached the shell")
	}
	if got := activity(); strings.Contains(got, "hunter2") {
		t.Fatalf("the gate listing kept typed text: %s", got)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"approve"}`); rerr != "" {
		t.Fatalf("approve the snapshot's gate: %s", rerr)
	}
	if got := <-done; strings.Contains(got, "error") {
		t.Fatalf("approved snapshot step: %s", got)
	}
	if stub.count("browser.act") != before+1 {
		t.Fatal("the approved step did not reach the shell")
	}
}

// A held step ends with its caller: the ask's stream stops, the package
// releases the gate it made, and no step is left waiting for nobody. A write
// after it is judged on its own, never held by the stale gate.
func TestHeldStepEndsWithItsCaller(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	activity := func() string {
		result, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		return result
	}
	waitFor := func(what string, ok func() bool) {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s (activity %s)", what, activity())
	}

	stub.mu.Lock()
	stub.sensitiveSnapshot = true
	stub.mu.Unlock()
	script, _ := json.Marshal(map[string]string{"script": `await attach("7"); await page.getByRole("textbox", { name: "Password" }).fill("hunter2"); await page.getByRole("heading").click()`})
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"browser.run","params":`+string(script)+`}`))
	req.Header.Set("Authorization", "Bearer "+agent)
	// A held write streams while it waits, so the answer's headers arrive before
	// the verdict: what the caller reads is its body, never the transport error.
	ended := make(chan string, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			ended <- err.Error()
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		ended <- string(raw)
	}()
	waitFor("the gate", func() bool { return strings.Contains(activity(), `"state":"gate"`) })
	before := stub.count("browser.act")
	if got := activity(); !strings.Contains(got, `into \"Password\"`) {
		t.Fatalf("the gate listing: %s", got)
	}
	cancel()
	if body := <-ended; strings.Contains(body, `"result"`) {
		t.Fatalf("a cancelled call answered as if it had run: %s", body)
	}
	waitFor("the gate to end with its caller", func() bool { return !strings.Contains(activity(), `"state"`) })
	if stub.count("browser.act") != before {
		t.Fatal("the cancelled step reached the shell")
	}
	// The tab is free again: a plain step is not held by the gate the caller
	// left behind.
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","selector":"a"}`); rerr != "" {
		t.Fatalf("act after the ended hold: %s", rerr)
	}
	if stub.count("browser.act") != before+1 {
		t.Fatal("the write after the ended hold did not reach the shell")
	}
}

// With the Browser package taken away, every agent write is refused and never
// reaches the shell, and the person's own driving still answers: a takeover
// or a gate holds agents, never the person.
func TestAgentControlRefusedWhenPackageIsDown(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","selector":"a"}`); rerr != "" {
		t.Fatalf("agent act before the package went down: %s", rerr)
	}
	run.Programs.Remove("browser")
	for _, call := range []struct{ method, params string }{
		{"browser.act", `{"tab":"7","kind":"click","selector":"a"}`},
		{"browser.navigate", `{"tab":"7","kind":"reload"}`},
	} {
		before := stub.count(call.method)
		answer, rerr := browserCall(t, run, agent, call.method, call.params)
		if rerr == "" || answer != "" {
			t.Fatalf("%s without the package answered %q %q; a hold that cannot be checked must refuse", call.method, answer, rerr)
		}
		if stub.count(call.method) != before {
			t.Fatalf("refused %s still reached the shell", call.method)
		}
	}
	// The person's own writes never ask the control guard: they still run.
	for _, call := range []struct{ method, params string }{
		{"browser.navigate", `{"tab":"7","kind":"reload"}`},
		{"browser.find", `{"tab":"7","text":"x"}`},
	} {
		before := stub.count(call.method)
		answer, rerr := browserCall(t, run, run.Person, call.method, call.params)
		if rerr != "" || answer == "" {
			t.Fatalf("person %s without the package: %q %q", call.method, answer, rerr)
		}
		if stub.count(call.method) != before+1 {
			t.Fatalf("person %s did not reach the shell", call.method)
		}
	}
	// The house's own poll of who drives what refuses with the package gone:
	// a held tab the state cannot answer for is never guessed at.
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); rerr == "" || !strings.Contains(rerr, "-32004") {
		t.Fatalf("agent-activity without the package: %s", rerr)
	}
}
