package main

import (
	"strings"
	"testing"

	natives "intra/contract/generated/browser-native"
)

// otherBrowserPluginToken is a plug-in that does not provide browser@0 but holds every
// permission the browser routes need: the strongest non-browser plug-in token there is, so
// a native route it still reaches is a native route open to the wrong caller.
func otherBrowserPluginToken(t *testing.T, run *Running) string {
	t.Helper()
	m := Manifest{
		Plugin:      "other-browser",
		Sets:        []string{"browser"},
		Permissions: []string{"browser.read", "browser.control"},
	}
	if err := run.book.Declare(m); err != nil {
		t.Fatal(err)
	}
	if err := run.book.Grant(m.Plugin, m.Permissions...); err != nil {
		t.Fatal(err)
	}
	token, err := run.book.Issue(m.Plugin)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// nativeRoutes lists every route of the browser's native half as the hub registered it.
func nativeRoutes(t *testing.T, run *Running) []string {
	t.Helper()
	var out []string
	for _, route := range run.Hub.Registry.all() {
		if route.Set == natives.Set {
			out = append(out, route.Name)
		}
	}
	if len(out) == 0 {
		t.Fatalf("no %s routes in the registry", natives.Set)
	}
	return out
}

// stubCalls are the calls that reached the stub shell with these words in them. Browser's program calls it too, whenever it likes.
func stubCalls(stub *stubShell, words string) (out []string) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	for _, call := range stub.calls {
		if strings.Contains(call, words) {
			out = append(out, call)
		}
	}
	return out
}

// TestNativeRoutesRefuseEveryToken: browser-native@0 is the person's own browsing and the
// browser provider's. Every agent — a plain one and one the person granted the browser
// routes — and every other plug-in, even one granted browser.read and browser.control, is
// refused on every route of the set, and none of the refusals reaches the shell.
func TestNativeRoutesRefuseEveryToken(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	other := otherBrowserPluginToken(t, run)
	const refused = "of-one-refused"
	for _, caller := range []struct{ name, token string }{
		{"a plain agent", run.book.IssueAgent()},
		{"a browser agent", run.book.IssueBrowserAgent()},
		{"another plug-in with browser control", other},
	} {
		for _, route := range nativeRoutes(t, run) {
			_, rerr := browserCall(t, run, caller.token, route, `{"tab":"`+refused+`"}`)
			// The person's settings, passwords and permissions say it shorter: not even the provider may.
			if !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "only the person ") {
				t.Fatalf("%s calling %s: %s", caller.name, route, rerr)
			}
		}
	}
	if reached := stubCalls(stub, refused); len(reached) != 0 {
		t.Fatalf("a refused native call still reached the shell: %v", reached)
	}
}

// TestNativeRoutesAnswerThePersonAndTheBrowserProvider: the person's tab list is answered
// from the shell, and so is the same call made by the program that provides browser@0 — under
// the name the shell announced today (browser), never the native one.
func TestNativeRoutesAnswerThePersonAndTheBrowserProvider(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	if result, rerr := browserCall(t, run, run.Person, natives.RouteBrowserNativeTabs, `{}`); rerr != "" || !strings.Contains(result, `"id":"7"`) {
		t.Fatalf("person %s: %s %s", natives.RouteBrowserNativeTabs, result, rerr)
	}
	provider, err := run.book.Issue("browser")
	if err != nil {
		t.Fatal(err)
	}
	if result, rerr := browserCall(t, run, provider, natives.RouteBrowserNativeTabs, `{}`); rerr != "" || !strings.Contains(result, `"id":"7"`) {
		t.Fatalf("the browser provider's %s: %s %s", natives.RouteBrowserNativeTabs, result, rerr)
	}
	// A route only the native half has, in no public set, reaches the shell too.
	if _, rerr := browserCall(t, run, run.Person, natives.RouteBrowserNativeWatchPage, `{"tab":"7","width":480,"height":300}`); strings.Contains(rerr, "no program serves it") || !stub.saw("browser.watch-page") {
		t.Fatalf("person %s did not reach the shell: %s", natives.RouteBrowserNativeWatchPage, rerr)
	}
	if stub.saw("browser-native.") {
		t.Fatalf("a browser-native name reached the shell: %d calls", stub.count("browser-native."))
	}
	if stub.count("browser.tabs") < 2 {
		t.Fatalf("the shell was asked browser.tabs %d times, want 2", stub.count("browser.tabs"))
	}
}

// TestPersonTabsAndActsAnswerWithoutThePackage: with the Browser package not loaded at all,
// the person's tab list and their act on a tab still answer from the shell, while an agent's
// browser@0 act is refused because the package that guards it is not there. This is the
// person's path onto the native half: their browsing never depends on a package being up.
func TestPersonTabsAndActsAnswerWithoutThePackage(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserStub(t)
	if result, rerr := browserCall(t, run, run.Person, natives.RouteBrowserNativeTabs, `{}`); rerr != "" || !strings.Contains(result, `"id":"7"`) {
		t.Fatalf("person %s with no package: %s %s", natives.RouteBrowserNativeTabs, result, rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, natives.RouteBrowserNativeAct, `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" || !strings.Contains(result, `"done":true`) {
		t.Fatalf("person %s with no package: %s %s", natives.RouteBrowserNativeAct, result, rerr)
	}
	if !stub.saw("browser.act") {
		t.Fatalf("the act never reached the shell: %v", stubCalls(stub, ""))
	}
	// An agent's act is refused: the package is the only browser@0 provider for an
	// agent, so with it down the shell's own half is the person's alone. MCP takes
	// the same door and is refused the same.
	agent := run.book.IssueBrowserAgent()
	before := stub.count("browser.act")
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); !strings.Contains(rerr, "browser.run: only the Browser package answers it") {
		t.Fatalf("an agent's act with no package: %s", rerr)
	}
	if text, failed := runScript(t, run, agent, `await attach("7"); await page.locator("n2").click()`); !failed || !strings.Contains(text, "browser.run: only the Browser package answers it") {
		t.Fatalf("MCP browser_run with no package: failed %v: %s", failed, text)
	}
	if stub.count("browser.act") != before {
		t.Fatalf("a refused agent act reached the shell: %d acts", stub.count("browser.act"))
	}
}

// TestNativeActsCannotGoAroundTheLockGuard: a locked site refuses an agent's act whether the
// call names the native route or the browser one, and the person's own native act on the
// same tab runs — the person is never guarded.
func TestNativeActsCannotGoAroundTheLockGuard(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.moveTab("https://www.chase.com/account")
	agent := run.book.IssueBrowserAgent()
	// The lock is judged on the tab's address read from the shell, so the guard's own
	// tabs read is the one shell call a refused act may make; the act itself never lands.
	before := stub.count("browser.act")
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("agent browser.act on a locked site: %s", rerr)
	}
	if _, rerr := browserCall(t, run, agent, natives.RouteBrowserNativeAct, `{"tab":"7","kind":"click","ref":"n2"}`); !strings.Contains(rerr, "only the person and the browser provider may call it") {
		t.Fatalf("agent %s on a locked site: %s", natives.RouteBrowserNativeAct, rerr)
	}
	if reached := stub.count("browser.act") - before; reached != 0 {
		t.Fatalf("a refused act still reached the shell (%d acts)", reached)
	}
	if result, rerr := browserCall(t, run, run.Person, natives.RouteBrowserNativeAct, `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" || !strings.Contains(result, `"done":true`) {
		t.Fatalf("person %s on the same tab: %s %s", natives.RouteBrowserNativeAct, result, rerr)
	}
}

// TestAnAgentMovesATabOnlyAsNamed: the program names how an agent may move a tab. Any other kind is refused and reaches no
// browser, for a newer one may know a move that is the person's alone: to one page of a tab's Back and Forward lists.
// Those lists reach no agent either, under neither name.
func TestAnAgentMovesATabOnlyAsNamed(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	const refused = "of-one-refused"
	for _, call := range [][2]string{
		{"browser-native.tab-pages", `{"tab":"` + refused + `"}`},
		{"browser.tab-pages", `{"tab":"` + refused + `"}`},
		{"browser-native.navigate", `{"tab":"` + refused + `","kind":"page","page":"3"}`},
		{"browser.navigate", `{"tab":"` + refused + `","kind":"page","page":"3"}`},
		{"browser.navigate", `{"tab":"` + refused + `","kind":" url","url":"https://example.org/"}`},
		{"browser.navigate", `{"tab":"` + refused + `"}`},
	} {
		if result, rerr := browserCall(t, run, agent, call[0], call[1]); rerr == "" {
			t.Fatalf("an agent's %s %s was answered: %s", call[0], call[1], result)
		}
	}
	if reached := stubCalls(stub, refused); len(reached) != 0 {
		t.Fatalf("a refused call still reached the browser: %v", reached)
	}
	for _, kind := range []string{`"url","url":"https://example.org/"`, `"back"`, `"forward"`, `"reload"`, `"hard-reload"`, `"stop"`} {
		if _, rerr := browserCall(t, run, agent, "browser.navigate", `{"tab":"7","kind":`+kind+`}`); rerr != "" {
			t.Fatalf("an agent's navigate %s: %s", kind, rerr)
		}
	}
}

// TestAnAgentMutesMovesAndCopiesNoTab: the tab menu's steps on a tab are the person's alone. An agent's, by either name, on the person's
// tab and on one of the private window, is refused and reaches no browser.
func TestAnAgentMutesMovesAndCopiesNoTab(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = append(stub.opened, stubTab{ID: "private-1", URL: "https://private.example/", Profile: "private"})
	stub.mu.Unlock()
	agent := run.book.IssueBrowserAgent()
	thread := run.book.IssueThreadAgent("chat-1")
	for _, action := range []string{"mute-site", "unmute-site", "tab-window", "duplicate"} {
		for _, tab := range []string{"7", "private-1"} {
			for _, route := range []string{"browser.native", "browser-native.native"} {
				for _, token := range []string{agent, thread} {
					if result, rerr := browserCall(t, run, token, route, `{"action":"`+action+`","tab":"`+tab+`","private":true}`); !strings.Contains(rerr, "-32003") {
						t.Fatalf("an agent's %s %s on %s: %s %s", route, action, tab, result, rerr)
					}
				}
			}
		}
	}
	if stub.saw("browser.native") {
		t.Fatalf("a refused step reached the browser: %v", stubCalls(stub, "browser.native"))
	}
	// The person's own goes through, to a stand-in that knows no such call.
	if _, rerr := browserCall(t, run, run.Person, "browser.native", `{"action":"mute-site","tab":"7","private":true}`); !stub.saw("browser.native") {
		t.Fatalf("the person's own never reached the browser: %s", rerr)
	}
}
