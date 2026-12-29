package main

import (
	"strings"
	"testing"

	browsers "intra/contract/generated/browser"
)

// browserRoutes lists every browser@0 route the hub registered, from the contract.
func browserRoutes(t *testing.T, run *Running) []string {
	t.Helper()
	var out []string
	for _, route := range run.Hub.Registry.all() {
		if route.Set == browsers.Set {
			out = append(out, route.Name)
		}
	}
	if len(out) == 0 {
		t.Fatalf("no %s routes in the registry", browsers.Set)
	}
	return out
}

// TestTheBrowserPackageServesEveryBrowserRoute: the Browser package's program is the only
// browser@0 provider. Every route of the set — the shell's native verbs included — is served
// by the package, which forwards the native ones to the attached shell as itself. An agent's
// act reaches the shell under the browser name, never a native one.
//
// Planted: reverting programs' managed-over-attached rule (betterRoute) to the plain
// fewest-claims specialist made the attached stub shell serve every native browser route
// directly, and browser.navigate resolved to "shell", not "browser" — the guard would have been
// skipped for the whole native half.
func TestTheBrowserPackageServesEveryBrowserRoute(t *testing.T) {
	t.Parallel()
	run, shell := startBrowserPackageStub(t)
	waitForRoute(t, run, "browser.run")

	for _, name := range browserRoutes(t, run) {
		r, ok := run.Programs.Lookup(name)
		if !ok {
			t.Fatalf("%s: no program serves it", name)
		}
		if r.Program.Plugin != "browser" {
			t.Fatalf("%s is served by %q, not the Browser package", name, r.Program.Plugin)
		}
	}

	// An agent's act is served by the package and forwarded through browser-native@0: the
	// shell answers it under the browser name it serves today.
	shell.moveTab("https://example.org/")
	agent := run.book.IssueBrowserAgent()
	before := shell.count("browser.act")
	if result, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" || !strings.Contains(result, `"done":true`) {
		t.Fatalf("agent browser.act: %s %s", result, rerr)
	}
	if shell.count("browser.act") <= before {
		t.Fatal("the agent's act never reached the shell")
	}
	if shell.saw("browser-native.") {
		t.Fatal("a browser-native name reached the shell: the native half must keep the browser name")
	}
}
