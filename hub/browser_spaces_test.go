package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Agent Spaces: an agent opens tabs into its own named background Space;
// only its owner (and the person) may drive them, the site locks still
// apply inside, and closing the Space closes its tabs through the shell. The
// registry is the Browser package's and its guard runs inside that program
// (browser.space-list reads it); the hub keeps no copy and asks nothing.
func TestAgentSpaces(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	plain := run.book.IssueAgent()

	spaces := func(token string) string {
		result, rerr := browserCall(t, run, token, "browser.space-list", `{}`)
		if rerr != "" {
			t.Fatalf("space-list: %s", rerr)
		}
		return result
	}
	if got := spaces(run.Person); strings.Contains(got, "research") {
		t.Fatalf("space listed before it opened: %s", got)
	}

	// No browser grant, no Space: the Phase 1 rule is unchanged.
	if _, rerr := browserCall(t, run, plain, "browser.open", `{"url":"https://example.com/","space":"research"}`); !strings.Contains(rerr, "browser grant") {
		t.Fatalf("plain agent opened a space tab: %s", rerr)
	}

	// A bad name is refused before anything reaches the shell.
	before := stub.count("browser.open")
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"Bad Name!"}`); !strings.Contains(rerr, "-32602") {
		t.Fatalf("bad space name: %s", rerr)
	}
	if stub.count("browser.open") != before {
		t.Fatalf("bad space name still reached the shell")
	}

	// The owner opens into its Space: background is forced and the name is
	// forwarded to the shell with the call.
	result, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"research","background":false}`)
	if rerr != "" || !strings.Contains(result, `"id":"7"`) {
		t.Fatalf("agent space open: %s %s", result, rerr)
	}
	if !stub.saw(`"space":"research"`) || !stub.saw(`"background":true`) {
		t.Fatalf("space open was not forced background with its name: %v", stub.calls)
	}
	if got := spaces(run.Person); !strings.Contains(got, `"name":"research"`) || !strings.Contains(got, `"7"`) {
		t.Fatalf("owner space-list: %s", got)
	}
	if got := spaces(run.Person); !strings.Contains(got, `"name":"research"`) {
		t.Fatalf("person space-list: %s", got)
	}

	// A granted plug-in is not the owner: it cannot list the Space, take
	// its name, drive its tab, or end it.
	if err := run.book.Declare(Manifest{Plugin: "board", Permissions: []string{"browser.read", "browser.control"}}); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("board")
	_ = run.book.Grant("board", "browser.read")
	_ = run.book.Grant("board", "browser.control")
	if got := spaces(plugin); strings.Contains(got, "research") {
		t.Fatalf("plug-in listed another agent's space: %s", got)
	}
	if _, rerr := browserCall(t, run, plugin, "browser.open", `{"url":"https://example.org/","space":"research"}`); !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "belongs to another agent") {
		t.Fatalf("plug-in took over the space name: %s", rerr)
	}
	for _, tc := range []struct{ method, params string }{
		{"browser.snapshot", `{"tab":"7"}`},
		{"browser.act", `{"tab":"7","kind":"click","selector":"a"}`},
		{"browser.navigate", `{"tab":"7","kind":"url","url":"https://example.org/"}`},
		{"browser.close", `{"tabs":["7"]}`},
		{"browser.move", `{"tabs":["7"],"index":0}`},
		{"browser.pin", `{"tabs":["7"]}`},
		{"browser.unpin", `{"tabs":["7"]}`},
	} {
		if _, rerr := browserCall(t, run, plugin, tc.method, tc.params); !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "agent space") {
			t.Fatalf("plug-in %s on a space tab: %s", tc.method, rerr)
		}
	}
	if _, rerr := browserCall(t, run, plugin, "browser.space-close", `{"name":"research"}`); !strings.Contains(rerr, "-32003") {
		t.Fatalf("plug-in ended another agent's space: %s", rerr)
	}

	// The owner and the person drive the tab as before.
	if result, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("owner snapshot of its space tab: %s %s", result, rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("person snapshot of a space tab: %s %s", result, rerr)
	}

	// Site locks apply inside the Space too, fail closed.
	stub.moveTab("https://www.chase.com/account")
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("owner snapshot of a locked space tab: %s", rerr)
	}
	stub.moveTab("https://example.com/")

	// MCP takes the same door: a script lists the agent's tabs.
	if text, failed := runScript(t, run, agent, `await tabs()`); failed || !strings.Contains(text, "example.com") {
		t.Fatalf("a script's tabs: %s", text)
	}

	// Ending the Space closes its tabs through the shell and the Space is
	// gone from every list; the tab is then no longer confined.
	closes := stub.count("browser.close")
	result, rerr = browserCall(t, run, run.Person, "browser.space-close", `{"name":"research"}`)
	if rerr != "" || !strings.Contains(result, `"closed":1`) {
		t.Fatalf("owner space-close: %s %s", result, rerr)
	}
	if stub.count("browser.close") != closes+1 {
		t.Fatalf("space-close did not close through the shell: %v", stub.calls)
	}
	if got := spaces(run.Person); strings.Contains(got, "research") {
		t.Fatalf("space still listed after close: %s", got)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.space-list", `{}`); rerr != "" || strings.Contains(result, "research") {
		t.Fatalf("owner list after close: %s %s", result, rerr)
	}
	// Closing again is harmless and reports zero.
	if result, rerr := browserCall(t, run, run.Person, "browser.space-close", `{"name":"research"}`); rerr != "" || !strings.Contains(result, `"closed":0`) {
		t.Fatalf("second space-close: %s %s", result, rerr)
	}
}

// The person's tabs are theirs: whatever an agent opens, named Space or none, lands in a Space
// behind them, once per address, and a new token for the same chat is the same agent.
func TestAnAgentsTabsStayOutOfThePersonsList(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = []stubTab{}
	stub.mu.Unlock()

	type answer struct {
		Tab struct {
			ID string `json:"id"`
		} `json:"tab"`
		Existing bool `json:"existing"`
	}
	open := func(token, params string) answer {
		t.Helper()
		var got answer
		result, rerr := browserCall(t, run, token, "browser.open", params)
		if err := json.Unmarshal([]byte(result), &got); rerr != "" || err != nil {
			t.Fatalf("open %s: %s %s", params, result, rerr)
		}
		return got
	}
	// The person's list is every tab no Space holds.
	persons := func() string {
		t.Helper()
		var tabs struct {
			Tabs []stubTab `json:"tabs"`
		}
		var held struct {
			Spaces []struct {
				Tabs []string `json:"tabs"`
			} `json:"spaces"`
		}
		raw, _ := browserCall(t, run, run.Person, "browser.tabs", `{}`)
		_ = json.Unmarshal([]byte(raw), &tabs)
		raw, _ = browserCall(t, run, run.Person, "browser.space-list", `{}`)
		_ = json.Unmarshal([]byte(raw), &held)
		var out []string
		for _, tab := range tabs.Tabs {
			if !slices.ContainsFunc(held.Spaces, func(sp struct {
				Tabs []string `json:"tabs"`
			}) bool {
				return slices.Contains(sp.Tabs, tab.ID)
			}) {
				out = append(out, fmt.Sprintf("%s %s %t", tab.ID, tab.URL, tab.Active))
			}
		}
		return strings.Join(out, "\n")
	}

	mine := open(run.Person, `{"url":"https://example.com/"}`)
	before := persons()
	chat, again := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-1")
	other, outside := run.book.IssueThreadAgent("chat-2"), run.book.IssueBrowserAgent()

	first := open(chat, `{"url":"https://example.org/","background":false}`)
	copied := open(chat, `{"url":"https://example.com/"}`)
	if copied.Tab.ID == mine.Tab.ID {
		t.Fatal("an agent's open took the person's tab")
	}
	if back := open(again, `{"url":"https://example.org"}`); back.Tab.ID != first.Tab.ID || !back.Existing {
		t.Fatalf("the chat's next run opened its page again: %+v", back)
	}
	if fresh := open(chat, `{"url":"https://example.org/","newTab":true}`); fresh.Tab.ID == first.Tab.ID {
		t.Fatal("newTab answered the tab that was open")
	}
	if theirs := open(other, `{"url":"https://example.org/"}`); theirs.Tab.ID == first.Tab.ID {
		t.Fatal("a chat was given another chat's tab")
	}
	open(outside, `{"url":"https://example.net/"}`)
	open(chat, `{"url":"https://example.com/","space":"research"}`)
	if got := persons(); got != before {
		t.Fatalf("agents changed the person's tabs:\n%s\nwas:\n%s", got, before)
	}

	// The tab the person has open is still the agent's to work on, by its id.
	if _, rerr := browserCall(t, run, chat, "browser.navigate", `{"tab":"`+mine.Tab.ID+`","kind":"reload"}`); rerr != "" {
		t.Fatalf("an agent could not work on the person's tab: %s", rerr)
	}
	if _, rerr := browserCall(t, run, other, "browser.navigate", `{"tab":"`+first.Tab.ID+`","kind":"reload"}`); !strings.Contains(rerr, "agent space") {
		t.Fatalf("another chat drove the tab: %s", rerr)
	}
	// An address only an agent shows is a new page for the person, not the agent's tab.
	if own := open(run.Person, `{"url":"https://example.net/"}`); own.Existing {
		t.Fatalf("the person's open brought an agent's tab forward: %+v", own)
	}
}

// One agent never drives another agent's Space tab: the owner key is the agent
// id its token was issued with, so a second browser agent — and a plug-in —
// sees a refusal, never the tab.
func TestAgentSpaceGuardRefusesAnotherAgentTab(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	owner := run.book.IssueBrowserAgent()
	other := run.book.IssueBrowserAgent()
	if owner == other {
		t.Fatal("two browser agent tokens are one token")
	}
	if _, rerr := browserCall(t, run, owner, "browser.open", `{"url":"https://example.com/","space":"research"}`); rerr != "" {
		t.Fatalf("owner space open: %s", rerr)
	}
	for _, tc := range []struct{ method, params string }{
		{"browser.snapshot", `{"tab":"7"}`},
		{"browser.act", `{"tab":"7","kind":"click","selector":"a"}`},
		{"browser.navigate", `{"tab":"7","kind":"url","url":"https://example.org/"}`},
		{"browser.close", `{"tabs":["7"]}`},
	} {
		if _, rerr := browserCall(t, run, other, tc.method, tc.params); !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "agent") {
			t.Fatalf("another agent's %s on a space tab: %s", tc.method, rerr)
		}
		if _, rerr := browserCall(t, run, other, "browser.space-close", `{"name":"research"}`); !strings.Contains(rerr, "-32003") {
			t.Fatalf("another agent ended the space: %s", rerr)
		}
	}
	if result, rerr := browserCall(t, run, owner, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("owner snapshot of its own space tab: %s %s", result, rerr)
	}
}

// A call about several tabs is one step: when the caller may not touch one of them, wherever it stands in
// the list, the whole call is refused and the shell hears of none (#2645).
func TestOneTabNotTheCallersRefusesTheWholeList(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = []stubTab{{ID: "50", Window: "1", URL: "https://example.com/", Title: "The person's", Active: true}}
	stub.mu.Unlock()
	mine, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	for _, one := range []struct{ token, id string }{{mine, "101"}, {other, "102"}} {
		if text, failed := runScript(t, run, one.token, `await open("https://example.org/`+one.id+`", {newTab: true})`); failed || !strings.Contains(text, one.id) {
			t.Fatalf("open: %s", text)
		}
	}
	stub.popUp(`{"id":"203","window":"2","index":0,"url":"https://example.org/lost","title":"No opener","active":true}`)
	plugin := otherBrowserPluginToken(t, run)
	for _, method := range []string{"browser.move", "browser.pin", "browser.unpin", "browser.close"} {
		for _, tc := range []struct{ who, token, tabs, says string }{
			{"another agent's tab, last", plugin, `["50","101"]`, "agent space"},
			{"another agent's tab, first", plugin, `["101","50"]`, "agent space"},
			{"a window nobody's page opened", plugin, `["50","203"]`, "no open tab opened this window"},
			{"something that is no id", plugin, `["50",101]`, "no tab id"},
			{"something that is no id, from the person", run.Person, `["50",{"id":"101"}]`, "no tab id"},
			{"no tab", run.Person, `[]`, "one tab id or more"},
			{"the old form", run.Person, `null,"tab":"50"`, "one tab id or more"},
		} {
			got, rerr := browserCall(t, run, tc.token, method, `{"index":0,"tabs":`+tc.tabs+`}`)
			if !strings.Contains(rerr, tc.says) {
				t.Errorf("%s with %s: %s %s", method, tc.who, got, rerr)
			}
		}
		if n := stub.count(method + " "); n != 0 {
			t.Errorf("a refused %s reached the shell %d times", method, n)
		}
		if _, rerr := browserCall(t, run, run.Person, method, `{"index":0,"tabs":["50","101"]}`); rerr != "" || !stub.saw(method+` {"index":0,"tabs":["50","101"]}`) {
			t.Errorf("the person's %s of two: %s %v", method, rerr, stub.calls)
		}
	}
	// Close came last: the person's own ends what the agent holds. A script's step takes a list too.
	closes := stub.count("browser.close ")
	if text, failed := runScript(t, run, mine, `__step("close", JSON.stringify({tabs: ["101", "102"]}))`); !failed || !strings.Contains(text, "agent space") {
		t.Errorf("an agent closed another agent's tab in a list: %s", text)
	}
	// The person's tab in a list would go unasked with the agent's own.
	if text, failed := runScript(t, run, mine, `__step("close", JSON.stringify({tabs: ["101", "50"]}))`); !failed || !strings.Contains(text, "closes itself alone") {
		t.Errorf("an agent closed the person's tab in a list: %s", text)
	}
	if stub.count("browser.close ") != closes {
		t.Errorf("a refused list closed something: %v", stub.calls)
	}
}

// No caller's rights are lent to the package: the registry's own prune of a
// Space list reaches the shell as the Browser plug-in, never as the agent that
// asked, and nothing the guard does outlives the call that asked for it. The
// hub delegates no right here, so there is nothing to spend outside the call.
func TestSpaceGuardCallsTheShellAsThePackage(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"research"}`); rerr != "" {
		t.Fatalf("agent space open: %s", rerr)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.space-list", `{}`); rerr != "" {
		t.Fatalf("agent space-list: %s", rerr)
	}
	caller, _ := lastForwarded(t, stub, `"browser.tabs"`)
	if caller.Kind != CallerPlugin || caller.ID != "browser" {
		t.Fatalf("the package's prune reached the shell as %+v; it calls as itself, never as the agent", caller)
	}
}

// The guard is the Browser package's, so a call it cannot answer is refused,
// never allowed: the package down is a refusal, not a free pass.
func TestAgentSpaceGuardRefusedWhenPackageIsDown(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"research"}`); rerr != "" {
		t.Fatalf("agent space open: %s", rerr)
	}
	// The package that answers for the registry is taken away, as a crash
	// leaves it: every guarded call is refused instead of treated as unowned.
	run.Programs.Remove("browser")
	for _, tc := range []struct{ method, params string }{
		{"browser.snapshot", `{"tab":"7"}`},
		{"browser.act", `{"tab":"7","kind":"click","selector":"a"}`},
		{"browser.open", `{"url":"https://example.org/","space":"research"}`},
	} {
		answer, rerr := browserCall(t, run, agent, tc.method, tc.params)
		if rerr == "" || answer != "" || !strings.Contains(rerr, "only the Browser package answers it") {
			t.Fatalf("%s without the package answered %q %q; a call no package guards must refuse", tc.method, answer, rerr)
		}
	}
	// The person is never asked to reach a Space to browse: their own tab
	// verbs still answer.
	if result, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("person snapshot without the package: %s %s", result, rerr)
	}
}

// The program ends while the app is open and starts again: the agents' tabs are still theirs, so none
// turns up in the person's list, no other agent gets one, and one closed meanwhile is gone (#2108).
func TestAgentsTabsAreTheirsAfterTheProgramRestarts(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	theirs := stubTab{ID: "50", Window: "1", URL: "https://example.com/", Title: "The person's", Active: true}
	stub.mu.Lock()
	stub.opened = []stubTab{theirs}
	stub.mu.Unlock()
	mine, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	for _, one := range []struct{ token, url string }{{mine, "https://example.org/one"}, {mine, "https://example.org/two"}, {other, "https://example.org/other"}} {
		if text, failed := runScript(t, run, one.token, fmt.Sprintf("await open(%q)", one.url)); failed {
			t.Fatalf("open: %s", text)
		}
	}
	list := func() string {
		raw, _ := browserCall(t, run, run.Person, "browser.space-list", `{}`)
		var held struct{ Spaces []struct{ Tabs []string } }
		_ = json.Unmarshal([]byte(raw), &held)
		return fmt.Sprint(held.Spaces)
	}
	if got := list(); got != "[{[101 102]} {[103]}]" {
		t.Fatalf("before the restart: %s", got)
	}
	if err := syscall.Kill(run.Programs.Program("browser", "routes").PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	stub.mu.Lock()
	stub.opened = slices.DeleteFunc(stub.opened, func(tab stubTab) bool { return tab.ID == "102" })
	stub.mu.Unlock()
	recoverWaitDown(t, run, "browser", "routes")
	recoverWaitUp(t, run, "browser", "routes")
	waitForRoute(t, run, "browser.space-list")
	if text, failed := runScript(t, run, other, `await attach("101"); await page.snapshot()`); !failed || !strings.Contains(text, "agent space") {
		t.Errorf("another agent read a tab after the restart: failed %v: %s", failed, text)
	}
	if got := list(); got != "[{[101]} {[103]}]" {
		t.Errorf("after the restart the agents' tabs are %s", got)
	}
	if text, failed := runScript(t, run, mine, `await attach("101"); await page.snapshot()`); failed {
		t.Errorf("the agent lost its own tab: %s", text)
	}
}

// The browser gives every tab another id when it starts again, and one that slept another too: by the name a tab keeps
// it is still its agent's, also when the first list comes before the tabs are back, and the person's stay theirs.
func TestAgentsTabsAreTheirsAfterTheBrowserRestarts(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	person := stubTab{ID: "50", Window: "1", URL: "https://example.org/one", Title: "The person's", Active: true, Kept: "p"}
	show := func(tabs ...stubTab) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.opened = tabs
	}
	agents := func(id, kept string) stubTab {
		return stubTab{ID: id, Window: "1", URL: "https://example.org/one", Title: "An agent's", Kept: kept}
	}
	list := func() string {
		raw, _ := browserCall(t, run, run.Person, "browser.space-list", `{}`)
		var held struct {
			Spaces []struct {
				Owner string
				Tabs  []string
			}
		}
		_ = json.Unmarshal([]byte(raw), &held)
		return fmt.Sprint(held.Spaces)
	}
	show(person)
	for _, chat := range []string{"chat-1", "chat-2"} {
		if text, failed := runScript(t, run, run.book.IssueThreadAgent(chat), `await open("https://example.org/one", {newTab: true})`); failed {
			t.Fatalf("open: %s", text)
		}
	}
	show(person, agents("101", "a"), agents("102", "b"))
	if got := list(); got != "[{chat:chat-1 [101]} {chat:chat-2 [102]}]" {
		t.Fatalf("before the restart: %s", got)
	}
	show(person, agents("103", "a"), agents("102", "b"))
	if got := list(); !strings.Contains(got, "{chat:chat-1 [103]}") || !strings.Contains(got, "{chat:chat-2 [102]}") {
		t.Errorf("after one slept: %s", got)
	}
	if err := syscall.Kill(run.Programs.Program("browser", "routes").PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	person.ID = "200"
	show(person)
	recoverWaitDown(t, run, "browser", "routes")
	recoverWaitUp(t, run, "browser", "routes")
	waitForRoute(t, run, "browser.space-list")
	if got := list(); got != "[]" {
		t.Errorf("before its tabs are back: %s", got)
	}
	show(person, agents("201", "a"), agents("202", "b"))
	if got := list(); got != "[{chat:chat-1 [201]} {chat:chat-2 [202]}]" {
		t.Errorf("after the restart: %s", got)
	}
}

// Until the serving browser reports isolation:true in its program.routes
// hello, the hub refuses isolated/keepData opens outright — for agents and
// for the person alike — and nothing reaches the shell: a Space must never
// be labelled isolated while its tabs would share the person's cookies.
// The stub shell here reports no isolation, like the current browser.
func TestAgentSpaceIsolatedRefusedUntilShellReports(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()

	before := stub.count("browser.open")
	for _, tc := range []struct{ token, params string }{
		{agent, `{"url":"https://example.com/","space":"vault","isolated":true}`},
		{agent, `{"url":"https://example.com/","space":"vault","isolated":true,"keepData":true}`},
		{run.Person, `{"url":"https://example.com/","space":"vault","isolated":true}`},
	} {
		if _, rerr := browserCall(t, run, tc.token, "browser.open", tc.params); !strings.Contains(rerr, "Isolated Spaces need the next browser build") {
			t.Fatalf("isolated open on a shell without isolation: %s", rerr)
		}
	}
	if stub.count("browser.open") != before {
		t.Fatalf("refused isolated opens reached the shell: %v", stub.calls)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.space-list", `{}`); rerr != "" || strings.Contains(result, "vault") {
		t.Fatalf("refused isolated space was registered: %s %s", result, rerr)
	}

	// Plain Spaces are untouched: they open and list isolated:false.
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"plain-x"}`); rerr != "" {
		t.Fatalf("plain space open: %s", rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.space-list", `{}`); rerr != "" || !strings.Contains(result, `"name":"plain-x"`) || !strings.Contains(result, `"isolated":false`) {
		t.Fatalf("plain space-list: %s %s", result, rerr)
	}
	// Asking for isolation on the live plain Space is the same refusal.
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.org/","space":"plain-x","isolated":true}`); !strings.Contains(rerr, "created with different") {
		t.Fatalf("isolated restatement on a plain space: %s", rerr)
	}
}

// The isolation gate is the package's: the shell's own hello can no longer
// decide it (the hub asks nothing), so an open that would land in a Space's own
// context is refused whatever a program claims about itself — no Space is ever
// labelled isolated while its tabs share the person's cookies.
func TestAgentSpaceIsolationIsThePackagesDecision(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStubIsolation(t, true)
	agent := run.book.IssueBrowserAgent()
	before := stub.count("browser.open")
	for _, tc := range []struct{ token, params string }{
		{agent, `{"url":"https://example.com/","space":"vault","isolated":true}`},
		{run.Person, `{"url":"https://example.com/","space":"vault","isolated":true}`},
	} {
		if _, rerr := browserCall(t, run, tc.token, "browser.open", tc.params); !strings.Contains(rerr, "Isolated Spaces need the next browser build") {
			t.Fatalf("an isolated open on a shell that claims isolation: %s", rerr)
		}
	}
	if stub.count("browser.open") != before {
		t.Fatalf("a refused isolated open reached the shell: %v", stub.calls)
	}
}

// Who follows the Spaces, the locks and the agents' work hears each change as it happens, and while nothing does the
// program asks the browser nothing: the Browser screen once asked for all three every 800 ms, whatever was on screen.
func TestTheAgentsWorkIsToldAndNeverAskedForAgain(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStubEnv(t, map[string][]string{"browser": {"INTRA_AGENT_ACTIVITY_MS=600"}})
	stub.mu.Lock()
	stub.tabEvents = []string{}
	stub.mu.Unlock()
	agent := run.book.IssueBrowserAgent()
	watch := func(route string) func(event, with, without string) {
		next := follows(t, run, run.Person, route, `{"watch":true}`)
		return func(event, with, without string) {
			t.Helper()
			line := next()
			if !strings.Contains(line, `"event":"`+event+`"`) || !strings.Contains(line, with) || (without != "" && strings.Contains(line, without)) {
				t.Fatalf("%s: want %s with %s and without %s: %s", route, event, with, without, line)
			}
		}
	}
	spaces, locks, work := watch("browser.space-list"), watch("browser.agent-locks"), watch("browser.agent-activity")
	spaces("snapshot", `"spaces":[]`, "")
	locks("snapshot", `"chase.com"`, `"garden.example"`)
	work("snapshot", `"tabs":[]`, "")

	time.Sleep(1200 * time.Millisecond) // the program's own stream of the tabs is there again
	asked := func() int { stub.mu.Lock(); defer stub.mu.Unlock(); return len(stub.calls) }
	before := asked()
	time.Sleep(2 * time.Second)
	if now := asked(); now != before {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		t.Fatalf("nothing happened, and the browser was asked %d times: %v", now-before, stub.calls[before:])
	}

	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"research"}`); rerr != "" {
		t.Fatal(rerr)
	}
	spaces("spaces.changed", `"research"`, "")
	work("activity.changed", `"tabs":["7"]`, "")
	// It shows for a while after the last thing an agent did, and nobody says when that is over.
	work("activity.changed", `"tabs":[]`, "")

	if _, rerr := browserCall(t, run, run.Person, "browser.agent-lock-add", `{"host":"garden.example"}`); rerr != "" {
		t.Fatal(rerr)
	}
	locks("locks.changed", `"garden.example"`, "")

	// The person closes the agent's tab in the browser itself.
	stub.mu.Lock()
	stub.tabEvents = append(stub.tabEvents, `tab.removed {"sequence":2,"tab":"7"}`)
	stub.mu.Unlock()
	spaces("spaces.changed", `"spaces":[]`, "")
}
