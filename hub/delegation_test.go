package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Scoped delegation (delegation.go): a program serving a call may make calls of
// its own as the caller, and the hub allows each only while the call it serves
// is open, on a route of a set the plug-in declared in its manifest's uses, and
// on the intersection of the program's own rights and the caller's.
//
// The stub program (testdata/delegatestub) is what plants these mistakes: it
// serves browser.run, keeps the handle the hub issued, and calls one route
// back with it. Its answer says what the hub decided, so each test below fails
// when the hub lets a delegated call out of the scope it granted.

// delegateStub builds the stub program and writes the plug-in folder that runs
// it: a plug-in that provides browser@0 and uses its routes and data's, serving
// just browser.run so the hub's router always sends it there. The stub
// shell claims every browser route except browser.run, so a route the stub
// serves itself has no other provider — the loop the router must refuse.
func delegateStub(t *testing.T, handleFile string) (*Running, *stubShell) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	plugins := t.TempDir()
	folder := filepath.Join(plugins, "delegate")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(folder, "delegate-stub")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./testdata/delegatestub")
	build.WaitDelay = 5 * time.Second
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the delegation stub: %v\n%s", err, out)
	}
	manifest := `{"name":"Delegate","provides":["browser@0"],"uses":{"routes":["browser@0","data@0"]},` +
		`"programs":{"routes":{"command":["./delegate-stub"],"warm":true}}}`
	if err := os.WriteFile(filepath.Join(folder, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	stub := &stubShell{}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
		Env: map[string][]string{"delegate": {"STUB_HANDLE=" + handleFile}},
	})
	if err != nil {
		t.Fatal(err)
	}
	set := run.Hub.Registry.Contract()["browser"]
	hello := map[string]any{"set": "browser", "version": set.Version, "routes": withoutRoute(set.Routes, "browser.run")}
	stub.set, _ = json.Marshal(hello)
	shell := serveStub(t, run, stub)
	if result, rerr := browserCall(t, run, run.Person, "program.attach",
		fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, shell.URL)); result != `{"refused":[]}` {
		t.Fatalf("attach the stub shell: %s %s", result, rerr)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if r, ok := run.Programs.Lookup("browser.run"); ok && r.Program.Plugin == "delegate" {
			return run, stub
		}
	}
	t.Fatal("the delegation stub never claimed browser.run")
	return nil, nil
}

// withoutRoute is routes less route: what a shell build that serves no batch
// claims in its program.routes hello.
func withoutRoute(routes []string, route string) []string {
	out := []string{}
	for _, name := range routes {
		if name != route {
			out = append(out, name)
		}
	}
	return out
}

// probe asks the stub to make one delegated call: as the handle of this call
// ("this"), as the handle the earlier probe kept ("stale"), or with under one
// stated in params.
func probe(t *testing.T, run *Running, token, body string) map[string]any {
	t.Helper()
	result, rerr := browserCall(t, run, token, "browser.run", body)
	if rerr != "" {
		t.Fatalf("the stub's answer to %s: %s %s", body, result, rerr)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(result), &out); err != nil {
		t.Fatalf("the stub's answer is not JSON: %v (%s)", err, result)
	}
	return out
}

func refused(out map[string]any, code float64, contains string) bool {
	if ok, _ := out["ok"].(bool); ok {
		return false
	}
	if got, _ := out["code"].(float64); got != code {
		return false
	}
	message, _ := out["message"].(string)
	return strings.Contains(message, contains)
}

// A handle lives exactly as long as the call it was issued for: the stub's call
// made from inside browser.run reaches the shell, and the same handle, kept
// and used after that call answered, is refused and reaches nothing.
func TestDelegationIsOpenOnlyWhileTheCallIs(t *testing.T) {
	t.Parallel()
	run, stub := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	out := probe(t, run, run.Person, `{"probe":"this","method":"browser.tabs","params":{}}`)
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("a delegated call from inside the forwarded call was refused: %v", out)
	}
	if !stub.saw("browser.tabs") {
		t.Fatal("the delegated call never reached the shell, so it was not a call at all")
	}

	before := stub.count("browser.tabs")
	stale := probe(t, run, run.Person, `{"probe":"stored","method":"browser.tabs","params":{}}`)
	if !refused(stale, forbidden, "not open") {
		t.Fatalf("a handle used after its call answered was allowed: %v", stale)
	}
	if stub.count("browser.tabs") != before {
		t.Fatal("a handle used after its call answered still reached the shell")
	}
}

// The handle is good for the sets the plug-in declared in uses and nothing
// else: a route of another set is refused before it reaches anyone.
func TestDelegationStaysInsideTheProgramsUses(t *testing.T) {
	t.Parallel()
	run, _ := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	out := probe(t, run, run.Person, `{"probe":"this","method":"files.list","params":{"path":"."}}`)
	if !refused(out, forbidden, "does not declare that it uses the files routes") {
		t.Fatalf("a delegated call outside the plug-in's uses was allowed: %v", out)
	}
}

// A delegated call is never routed back into the program that made it: the
// route the stub serves itself has no other provider here, so it is refused as a
// loop and the stub is never entered twice.
func TestAProgramsOwnCallNeverReentersIt(t *testing.T) {
	t.Parallel()
	run, _ := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	out := probe(t, run, run.Person, `{"probe":"this","method":"browser.run","params":{"probe":"self"}}`)
	if !refused(out, unavailable, "the program that made the call") {
		t.Fatalf("a program's own call was not refused as a loop: %v", out)
	}
	if entries, _ := out["entries"].(float64); entries != 1 {
		t.Fatalf("the stub was entered %v times; a program's own call re-entered it", out["entries"])
	}
}

// The draft a program leaves for another plug-in is the caller's, and only while
// the call is open: the delegated write lands in Notes's data because the call
// is the person's, the same handle kept and used after the call answered is dead,
// and an agent's handle cannot write data at all.
func TestDelegatedDraftIsTheCallersAndDiesWithTheCall(t *testing.T) {
	t.Parallel()
	run, _ := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	chip := `{"items":[{"id":"ann-1","index":1,"annotation":{"selector":"#plan"}}]}`

	out := probe(t, run, run.Person, `{"probe":"this","method":"data.set","params":{"plugin":"notes","key":"draft","value":`+chip+`}}`)
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("a delegated write into Notes's draft was refused: %v", out)
	}
	listed, rerr := browserCall(t, run, run.Person, "data.list", `{"plugin":"notes","prefix":"draft"}`)
	if rerr != "" || !strings.Contains(listed, `"selector":"#plan`) {
		t.Fatalf("the caller's draft: %s %s", listed, rerr)
	}

	stale := probe(t, run, run.Person, `{"probe":"stored","method":"data.set","params":{"plugin":"notes","key":"draft","value":{"items":[]}}}`)
	if !refused(stale, forbidden, "not open") {
		t.Fatalf("a handle used after its call answered wrote the draft: %v", stale)
	}
	after, rerr := browserCall(t, run, run.Person, "data.list", `{"plugin":"notes","prefix":"draft"}`)
	if rerr != "" || !strings.Contains(after, `"selector":"#plan`) || strings.Contains(after, `"items":[]`) {
		t.Fatalf("the draft after a dead handle: %s %s", after, rerr)
	}

	agent := run.book.IssueBrowserAgent()
	asAgent := probe(t, run, agent, `{"probe":"this","method":"data.set","params":{"plugin":"notes","key":"draft","value":`+chip+`}}`)
	if !refused(asAgent, forbidden, "agents may not call it") {
		t.Fatalf("an agent's handle wrote another plug-in's data: %v", asAgent)
	}
}

// A delegated call is the intersection: an agent's handle cannot reach a
// person-only route, and a route a person may call stays closed to the program
// when the program itself may not call it.
func TestDelegatedCallCannotExceedEitherSide(t *testing.T) {
	t.Parallel()
	run, stub := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	agent := run.book.IssueBrowserAgent()

	// browser.agent-locks is the person's alone (agents:false): the program could
	// call it, the agent cannot, so the agent's handle does not.
	out := probe(t, run, agent, `{"probe":"this","method":"browser.agent-locks","params":{}}`)
	if !refused(out, forbidden, "agents may not call it") {
		t.Fatalf("an agent's handle reached a person-only route: %v", out)
	}

	// browser.import-list is the person's alone in May (no plug-in may ask
	// another browser's profiles): the person could call it, the program
	// cannot, so the person's handle does not.
	out = probe(t, run, run.Person, `{"probe":"this","method":"browser.import-list","params":{}}`)
	if !refused(out, forbidden, "may not call it on its own") {
		t.Fatalf("a handle escaped the program's own rights: %v", out)
	}

	// The shell's own half is the person's: an agent's handle on browser.tabs is
	// refused there, never answered by the shell. The Browser package applies its
	// guards in its own program instead, so its browser work needs no delegation.
	out = probe(t, run, agent, `{"probe":"this","method":"browser.tabs","params":{}}`)
	if !refused(out, forbidden, "agents may not call it") || stub.saw("browser.tabs") {
		t.Fatalf("an agent's handle reached the shell's own half: %v", out)
	}
}

// A handle the hub never issued is refused, and so is one presented by a token
// that is not the issuing program's.
func TestForgedDelegationIsRefused(t *testing.T) {
	t.Parallel()
	run, stub := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	for _, guess := range []string{"deadbeef", "0000000000000000000000000000000000000000000000000000000000000000"} {
		before := stub.count("browser.tabs")
		result, rerr := browserCallHeaders(t, run, run.Person, "browser.tabs", `{}`, map[string]string{delegateHeader: guess})
		if !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "not open") {
			t.Fatalf("a guessed handle %q: %s %s", guess, result, rerr)
		}
		if stub.count("browser.tabs") != before {
			t.Fatalf("a guessed handle %q reached the shell", guess)
		}
	}
}

// A handle goes only to a program whose plug-in declared what it uses: one that
// never asks for it is unaffected — its calls carry no delegation at all, so
// nothing it sends can be mistaken for the caller's.
func TestOnlyAPluginThatDeclaresUsesIsHandedAHandle(t *testing.T) {
	t.Parallel()
	run, stub := delegateStub(t, filepath.Join(t.TempDir(), "handle"))
	if result, rerr := browserCall(t, run, run.Person, "browser.tabs", `{}`); rerr != "" || !strings.Contains(result, `"id":"7"`) {
		t.Fatalf("person browser.tabs: %s %s", result, rerr)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var forwarded string
	for _, body := range stub.bodies {
		var env envelope
		if json.Unmarshal([]byte(body), &env) == nil && env.Method == "browser.tabs" {
			forwarded = body
		}
	}
	if forwarded == "" {
		t.Fatal("browser.tabs never reached the shell")
	}
	if strings.Contains(forwarded, `"delegate"`) {
		t.Fatalf("a program that declares no uses was handed a handle: %s", forwarded)
	}
	if !strings.Contains(forwarded, `"caller":{"kind":"person"}`) {
		t.Fatalf("the shell was not told who called it: %s", forwarded)
	}
}
