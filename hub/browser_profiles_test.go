package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// There is one browser profile, the person's own ("work"), and their private window (#1612). An open lands in the
// person's own, whatever a file from the days of several says, and no agent names another.
func TestThereIsOneBrowserProfile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	left := filepath.Join(root, "browser-profiles.json")
	if err := os.WriteFile(left, []byte(`{"active":"personal","pins":{"github.com":"work"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run, stub := startBrowserStubWith(t, browserPackageBundle(t), root, true, nil)
	waitForRoute(t, run, "browser.open")
	agent := run.book.IssueBrowserAgent()
	for _, c := range []struct{ name, token, params, address string }{
		{"the person", run.Person, `{"url":"https://example.com/a"}`, "example.com/a"},
		{"an agent in a Space", agent, `{"url":"https://example.com/b","space":"r1"}`, "example.com/b"},
		{"an agent", agent, `{"url":"https://example.com/z"}`, "example.com/z"},
		{"an agent that says so", agent, `{"url":"https://example.com/w","profile":"work"}`, "example.com/w"},
	} {
		if _, rerr := browserCall(t, run, c.token, "browser.open", c.params); rerr != "" {
			t.Fatalf("%s: %s", c.name, rerr)
		}
		if call := stub.callWith(c.address); !strings.Contains(call, `"profile":"work"`) {
			t.Errorf("%s opened elsewhere: %s", c.name, call)
		}
	}
	if got, _ := browserCall(t, run, run.Person, "browser.space-list", `{}`); !strings.Contains(got, `"profile":"work"`) {
		t.Errorf("space-list names no profile: %s", got)
	}
	opens := stub.count("browser.open")
	for profile, says := range map[string]string{"personal": "-32602", "clean": "-32602", "bogus": "-32602", "private": "-32003"} {
		if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/c","profile":"`+profile+`"}`); !strings.Contains(rerr, says) {
			t.Errorf("an agent opened into %s: %s", profile, rerr)
		}
	}
	if stub.count("browser.open") != opens {
		t.Errorf("a refused open reached the browser: %v", stub.calls)
	}
}

// The profile guard is the package's, so a call it cannot answer is refused,
// never allowed: a down package is a refusal, not a free pass.
func TestAgentProfileRefusedWhenPackageIsDown(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("agent snapshot before the package went down: %s", rerr)
	}
	run.Programs.Remove("browser")
	// A guarded call with a tab is refused before it reaches the shell: the
	// profile guard cannot answer, and the Space guard behind it refuses too.
	before := stub.count("browser.snapshot {")
	answer, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`)
	if rerr == "" || answer != "" {
		t.Fatalf("agent snapshot without the package answered %q %q; a guard that cannot check must refuse", answer, rerr)
	}
	if stub.count("browser.snapshot {") != before {
		t.Fatal("a refused snapshot still reached the shell")
	}
	// An open is refused too, before the shell sees it: the profile guard is the
	// package's, and no package is serving the route.
	opens := stub.count("browser.open")
	answer, rerr = browserCall(t, run, agent, "browser.open", `{"url":""}`)
	if rerr == "" || answer != "" || !strings.Contains(rerr, "only the Browser package answers it") {
		t.Fatalf("agent open without the package answered %q %q; an open no package guards must refuse", answer, rerr)
	}
	if stub.count("browser.open") != opens {
		t.Fatal("a refused open still reached the shell")
	}
	// The person's own browsing is never a profile question: it still answers.
	if result, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("person snapshot without the package: %s %s", result, rerr)
	}
}
