package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// browser.ask hands a page to Code: the Browser package builds the prefill (the
// page's title, URL and selected text, read off the page through
// browser.selection, never copied through the clipboard) and hands it to Code
// through code.prefill as the caller. Code's own program writes it into Code's
// own data under handoff/ (where Code follows it live), so an agent's ask keeps
// its handoff while never reaching a data route of its own.
func TestBrowserAskHandsThePageToCode(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserCodeStub(t)
	agent := run.book.IssueBrowserAgent()

	result, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"7"}`)
	if rerr != "" {
		t.Fatalf("person browser.ask tab: %s %s", result, rerr)
	}
	for _, want := range []string{
		`"text":"About Example Domain: \nURL: https://example.com/\nSelected:\nselected words from the page\n"`,
	} {
		if !strings.Contains(result, want) {
			t.Fatalf("browser.ask tab text = %s, want it to carry %s", result, want)
		}
	}
	if !stub.saw("browser.selection") || !stub.saw(`"tab":"7"`) {
		t.Fatalf("the selection was not read off the page (stub calls: %v)", stub.calls)
	}
	if stub.saw(`"key":"c"`) {
		t.Fatalf("the selection was still copied with a Cmd-C act (stub calls: %v)", stub.calls)
	}
	if !stub.saw("browser.tabs") {
		t.Fatalf("the tab's address and title were not read from the page (stub calls: %v)", stub.calls)
	}
	// The selection route itself answers through the hub door.
	if result, rerr := browserCall(t, run, run.Person, "browser.selection", `{"tab":"7"}`); rerr != "" || !strings.Contains(result, "selected words from the page") {
		t.Fatalf("person browser.selection: %s %s", result, rerr)
	}

	// The handoff waits in Code's data, under handoff/, with the same text.
	listed, rerr := browserCall(t, run, run.Person, "data.list", `{"plugin":"code","prefix":"handoff/"}`)
	if rerr != "" || !strings.Contains(listed, `"key":"handoff/`) || !strings.Contains(listed, "selected words from the page") {
		t.Fatalf("code handoff entries: %s %s", listed, rerr)
	}

	// A named page with given text: no copy off any page, facts as given.
	result, rerr = browserCall(t, run, run.Person, "browser.ask", `{"url":"https://x.dev/a b","title":"X Page","text":"chosen text"}`)
	if rerr != "" || !strings.Contains(result, `About X Page: \nURL: https://x.dev/a b\nSelected:\nchosen text\n`) {
		t.Fatalf("browser.ask named page: %s %s", result, rerr)
	}

	// No facts at all, and a tab that is not there, both refuse instead of
	// handing Code an empty composer.
	if _, rerr := browserCall(t, run, run.Person, "browser.ask", `{}`); !strings.Contains(rerr, "-32602") {
		t.Fatalf("browser.ask with nothing: %s", rerr)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"nope"}`); !strings.Contains(rerr, "-32602") {
		t.Fatalf("browser.ask unknown tab: %s", rerr)
	}

	// Handing a page to Code is the person's: an agent works in the page itself.
	if _, rerr := browserCall(t, run, agent, "browser.ask", `{"tab":"7"}`); !strings.Contains(rerr, "agents may not call it") {
		t.Fatalf("agent browser.ask: %s", rerr)
	}

	// The narrow route is bounded: an oversized prefill is refused, not stored.
	if _, rerr := browserCall(t, run, run.Person, "code.prefill",
		`{"text":"`+strings.Repeat("x", 32769)+`","source":"browser.ask"}`); !strings.Contains(rerr, "-32602") || !strings.Contains(rerr, "over the 32768-byte bound") {
		t.Fatalf("an oversized prefill: %s", rerr)
	}
	after, rerr := browserCall(t, run, run.Person, "data.list", `{"plugin":"code","prefix":"handoff/"}`)
	if rerr != "" || strings.Count(after, `"key":"handoff/`) != 2 {
		t.Fatalf("a refused prefill still landed: %s %s", after, rerr)
	}

	// Fail closed when the program is down: no prefill, and the shell is not read.
	shellReads := stub.count("browser.tabs")
	run.Programs.Remove("browser")
	if result, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"7"}`); rerr == "" || result != "" {
		t.Fatalf("an ask without the program answered %q %q; it must refuse", result, rerr)
	}
	if stub.count("browser.tabs") != shellReads {
		t.Fatal("a refused ask still read the shell")
	}
}

// A caller in a loop fills nothing: code.prefill keeps the newest 20 handoffs
// waiting and drops the older ones, so asks never grow Code's data without bound.
func TestCodePrefillHandoffsAreCapped(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserCodeStub(t)
	count := func(token string) int {
		t.Helper()
		listed, rerr := browserCall(t, run, token, "data.list", `{"plugin":"code","prefix":"handoff/"}`)
		if rerr != "" {
			t.Fatalf("code handoff entries: %s", rerr)
		}
		return strings.Count(listed, `"key":"handoff/`)
	}
	for i := 0; i < 25; i++ {
		if _, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"7"}`); rerr != "" {
			t.Fatalf("ask %d: %s", i+1, rerr)
		}
	}
	if got := count(run.Person); got != 20 {
		t.Fatalf("25 handoffs left %d entries; the newest 20 are kept", got)
	}
	// The newest are the ones kept: asking again drops one more, never all.
	if _, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("ask after the cap: %s", rerr)
	}
	if got := count(run.Person); got != 20 {
		t.Fatalf("one more handoff left %d entries", got)
	}
}

// startBrowserCodeStub serves the real Browser package and Code's program beside
// the attached stub shell: browser.ask's handoff is Code's route, so the test
// runs both programs the app runs (with the sets their manifests use).
func startBrowserCodeStub(t *testing.T) (*Running, *stubShell) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	plugins := pluginsFolder(t, repo, "plugins/browser", "plugins/code")
	run, shell := startBrowserStubAt(t, plugins, false)
	waitForRoute(t, run, "browser.ask")
	return run, shell
}

// The attached shell is a Chromium build on its own cadence: when its hello
// names a newer browser set version and routes this contract does not have yet
// (browser.import-list, say), the attach must still register the set, so
// browser.tabs does not die with -32004 "no program serves it" because the
// shell build moved first. browser.ask has no package here: it refuses rather
// than pretending to hand a page over.
func TestBrowserSetSkewedShellHelloStillServesTabs(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	stub := &stubShell{}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	set := run.Hub.Registry.Contract()["browser"]
	routes := append(append([]string{}, set.Routes...), "browser.import-list", "browser.import-run")
	hello := map[string]any{"set": "browser", "version": set.Version, "routes": routes}
	stub.set, _ = json.Marshal(hello)
	shell := serveStub(t, run, stub)
	result, rerr := browserCall(t, run, run.Person, "program.attach", fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, shell.URL))
	if result != `{"refused":[]}` {
		t.Fatalf("attach skewed shell: %s %s", result, rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.tabs", `{}`); !strings.Contains(result, `"id":"7"`) {
		t.Fatalf("browser.tabs after skewed attach: %s %s", result, rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.ask", `{"url":"https://x.dev/","title":"X"}`); rerr == "" || result != "" {
		t.Fatalf("browser.ask without the package answered %q %q; it must refuse", result, rerr)
	}
}
