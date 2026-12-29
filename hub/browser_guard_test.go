package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The built-in list locks banking/payment sites for every agent path, and
// the person's own lock/unlock is the only way to change any of it.
func TestAgentSiteLocks(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	stub.moveTab("https://www.chase.com/account")

	// Built-in lock: snapshot, act, navigate-to and open are all refused,
	// and nothing reaches the shell.
	for _, tc := range []struct{ method, params string }{
		{"browser.snapshot", `{"tab":"7"}`},
		{"browser.act", `{"tab":"7","kind":"click","ref":"n2"}`},
		{"browser.navigate", `{"tab":"7","kind":"url","url":"https://example.org/"}`},
		{"browser.navigate", `{"tab":"7","kind":"reload"}`},
		{"browser.open", `{"url":"https://secure.chase.com/pay"}`},
		{"browser.navigate", `{"tab":"7","kind":"url","url":"https://www.paypal.com/send"}`},
	} {
		before := stub.count(tc.method)
		result, rerr := browserCall(t, run, agent, tc.method, tc.params)
		if !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "no agents") {
			t.Fatalf("agent %s on a locked site: %s", tc.method, rerr)
		}
		if strings.Contains(result, `"nodes"`) {
			t.Fatalf("refused %s still delivered the page", tc.method)
		}
		// Acts, navigates and opens are refused before the shell is
		// asked. A snapshot is judged on its own answer and withheld by
		// the hub (browser_guard.go), so it may reach the shell — the
		// tree just never reaches the caller, as asserted above.
		if tc.method != "browser.snapshot" && stub.count(tc.method) != before {
			t.Fatalf("refused %s still reached the shell", tc.method)
		}
	}
	// The person is never refused: their own browser still shows the bank.
	if result, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("person snapshot of locked tab: %s %s", result, rerr)
	}

	// A plug-in granted browser.read+control is refused the same way.
	if err := run.book.Declare(Manifest{Plugin: "guard", Permissions: []string{"browser.read", "browser.control"}}); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("guard")
	if err := run.book.Grant("guard", "browser.read"); err != nil {
		t.Fatal(err)
	}
	if err := run.book.Grant("guard", "browser.control"); err != nil {
		t.Fatal(err)
	}
	if _, rerr := browserCall(t, run, plugin, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("plug-in snapshot of locked tab: %s", rerr)
	}
	if _, rerr := browserCall(t, run, plugin, "browser.act", `{"tab":"7","kind":"type","text":"x"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("plug-in act on locked tab: %s", rerr)
	}

	// Only the person may change a lock: browser agent, plug-in and a page
	// (the person's cookie, no bearer header) are all refused, and the lock
	// list is unchanged.
	if _, rerr := browserCall(t, run, agent, "browser.agent-lock-remove", `{"host":"chase.com"}`); !strings.Contains(rerr, "-32003") {
		t.Fatalf("browser agent removed a lock: %s", rerr)
	}
	if _, rerr := browserCall(t, run, plugin, "browser.agent-lock-add", `{"host":"example.com"}`); !strings.Contains(rerr, "-32003") {
		t.Fatalf("plug-in added a lock: %s", rerr)
	}
	if _, rerr := browserCallHeaders(t, run, "", "browser.agent-lock-add", `{"host":"example.com"}`, map[string]string{"Cookie": "intra-session=" + run.Person}); !strings.Contains(rerr, "-32003") {
		t.Fatalf("page cookie added a lock: %s", rerr)
	}
	// Cookie import is the person's alone too: browser.control in a plug-in's
	// hands must not plant a session.
	for name, tok := range map[string]string{"agent": agent, "plug-in": plugin} {
		if _, rerr := browserCall(t, run, tok, "browser.import-run", `{"source":"chrome","profile":"Default","confirmed":true,"kinds":["cookies"],"into":"work"}`); !strings.Contains(rerr, "-32003") {
			t.Fatalf("%s imported cookies: %s", name, rerr)
		}
	}
	if _, rerr := browserCallHeaders(t, run, "", "browser.import-run", `{"source":"chrome","profile":"Default","confirmed":true,"kinds":["cookies"],"into":"work"}`, map[string]string{"Cookie": "intra-session=" + run.Person}); !strings.Contains(rerr, "-32003") {
		t.Fatalf("page cookie imported cookies: %s", rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.agent-locks", `{}`); !strings.Contains(result, `"chase.com"`) || strings.Contains(result, `"example.com"`) {
		t.Fatalf("locks after refused changes: %s %s", result, rerr)
	}

	// The person can lock a site and unlock it again; the agent is refused
	// in between and works again after.
	stub.moveTab("https://example.com/")
	if result, rerr := browserCall(t, run, run.Person, "browser.agent-lock-add", `{"host":"https://www.example.com/path"}`); !strings.Contains(result, `"locked":true`) || !strings.Contains(result, `"host":"example.com"`) {
		t.Fatalf("person locked example.com: %s %s", result, rerr)
	}
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("agent snapshot after person lock: %s", rerr)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.agent-lock-remove", `{"host":"example.com"}`); !strings.Contains(result, `"locked":false`) {
		t.Fatalf("person unlocked example.com: %s %s", result, rerr)
	}
	if result, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("agent snapshot after unlock: %s %s", result, rerr)
	}

	// A tab that navigates to a locked site AFTER a snapshot: the next
	// snapshot and act re-read the address and are refused.
	stub.moveTab("https://login.bankofamerica.com/")
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("agent snapshot after redirect to locked site: %s", rerr)
	}
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("agent act after redirect to locked site: %s", rerr)
	}
	// MCP takes the same door.
	if text, failed := runScript(t, run, agent, `await (await attach("7")).snapshot()`); !failed || !strings.Contains(text, "No open tab 7") {
		t.Fatalf("a script read a locked tab: %s", text)
	}
}

// Agent activity: a successful agent call stamps its tab, the person's own
// calls never do, and the stamp lapses shortly after the agent stops.
func TestAgentActivityMark(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStubEnv(t, map[string][]string{"browser": {"INTRA_AGENT_ACTIVITY_MS=1000"}})
	agent := run.book.IssueBrowserAgent()
	activity := func() string {
		result, rerr := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		if rerr != "" {
			t.Fatalf("agent-activity: %s", rerr)
		}
		return result
	}
	if got := activity(); strings.Contains(got, `"7"`) {
		t.Fatalf("activity before any agent call: %s", got)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("person snapshot: %s", rerr)
	}
	if got := activity(); strings.Contains(got, `"7"`) {
		t.Fatalf("person's own call marked the tab: %s", got)
	}
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("agent snapshot: %s", rerr)
	}
	if got := activity(); !strings.Contains(got, `"7"`) {
		t.Fatalf("agent snapshot did not mark the tab: %s", got)
	}
	for end := time.Now().Add(5 * time.Second); strings.Contains(activity(), `"7"`); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("activity mark did not lapse after the agent stopped: %s", activity())
		}
	}
}

// The site locks are the Browser package's own data now: the list the hub
// kept at <root>/agentlocks.json is renamed into the package's data folder
// once, and every lock in it still refuses an agent afterwards. The hub keeps
// no copy: the list, the person's changes and the guard's verdict all come
// from the one file.
func TestAgentSiteLocksAreThePackagesData(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	legacy := `{"custom":["example.com"],"removed":["wise.com"]}`
	if err := os.WriteFile(filepath.Join(root, "agentlocks.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	run, stub := startBrowserStubWith(t, browserPackageBundle(t), root, false, nil)
	waitForRoute(t, run, "browser.agent-locks")
	agent := run.book.IssueBrowserAgent()

	// Every existing lock survives the move: the person's own addition is
	// listed, a built-in they lifted is gone, and the built-ins stand.
	list, rerr := browserCall(t, run, run.Person, "browser.agent-locks", `{}`)
	if rerr != "" || !strings.Contains(list, `"example.com"`) || strings.Contains(list, `"wise.com"`) || !strings.Contains(list, `"chase.com"`) {
		t.Fatalf("locks after the move: %s %s", list, rerr)
	}
	// The file moved: the hub's old path holds nothing and the package's data
	// folder holds the same bytes.
	if _, err := os.Stat(filepath.Join(root, "agentlocks.json")); !os.IsNotExist(err) {
		t.Fatal("the hub's locks file is still at its old path; the state has two homes")
	}
	data, err := run.area("browser", "data")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := os.ReadFile(filepath.Join(data, "agentlocks.json"))
	if err != nil || string(moved) != legacy {
		t.Fatalf("the package's locks file: %q %v", moved, err)
	}
	// A lock the person had before the move still refuses an agent now.
	stub.moveTab("https://example.com/")
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(rerr, "no agents") || strings.Contains(rerr, "example.com") {
		t.Fatalf("agent snapshot of a carried-over lock: %s", rerr)
	}
	// The person's write and the guard's verdict both go through the one file:
	// a lock added now reaches the file and refuses an agent at once.
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-lock-add", `{"host":"wise.com"}`); rerr != "" {
		t.Fatalf("re-locking a lifted built-in: %s", rerr)
	}
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://wise.com/"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("agent open of a re-locked built-in: %s", rerr)
	}
}

// Only the person may unlock: a browser agent's remove is refused and the
// lock still refuses it afterwards, so an agent can never lift its own fence.
func TestOnlyThePersonUnlocksASite(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-lock-add", `{"host":"example.com"}`); rerr != "" {
		t.Fatalf("person lock: %s", rerr)
	}
	if err := run.book.Declare(Manifest{Plugin: "guard", Permissions: []string{"browser.control"}}); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("guard")
	if err := run.book.Grant("guard", "browser.control"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, token string }{
		{"an agent with the browser grant", agent},
		{"a plug-in with browser.control", plugin},
		{"a page's session cookie", ""},
	} {
		headers := map[string]string(nil)
		if tc.token == "" {
			headers = map[string]string{"Cookie": "intra-session=" + run.Person}
		}
		if _, rerr := browserCallHeaders(t, run, tc.token, "browser.agent-lock-remove", `{"host":"example.com"}`, headers); !strings.Contains(rerr, "-32003") {
			t.Fatalf("%s unlocked a site: %s", tc.name, rerr)
		}
	}
	// The lock still stands for the agent: only the person's own token lifts it.
	stub.moveTab("https://example.com/")
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); !strings.Contains(rerr, "no agents") {
		t.Fatalf("agent act after a refused unlock: %s", rerr)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-lock-remove", `{"host":"example.com"}`); rerr != "" {
		t.Fatalf("the person's own unlock: %s", rerr)
	}
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" {
		t.Fatalf("agent act after the person unlocked: %s", rerr)
	}
}

// The guards are the package's, so a call it is not serving is refused, never
// allowed: a down package is a refusal, not a free pass.
func TestAgentSiteLockRefusedWhenPackageIsDown(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.snapshot", `{"tab":"7"}`); rerr != "" {
		t.Fatalf("agent snapshot before the package went down: %s", rerr)
	}
	// The package that applies every guard is taken away, as a crash leaves it:
	// an agent's call is refused instead of run unjudged.
	run.Programs.Remove("browser")
	for _, tc := range []struct{ method, params string }{
		{"browser.open", `{"url":"https://example.org/"}`},
		{"browser.snapshot", `{"tab":"7"}`},
	} {
		before := stub.count(tc.method)
		answer, rerr := browserCall(t, run, agent, tc.method, tc.params)
		if rerr == "" || answer != "" || !strings.Contains(rerr, "only the Browser package answers it") {
			t.Fatalf("%s without the package answered %q %q; a call no package guards must refuse", tc.method, answer, rerr)
		}
		if stub.count(tc.method) != before {
			t.Fatalf("refused %s still reached the shell", tc.method)
		}
	}
	// The person's own browsing is never a guard question: it still answers.
	if result, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
		t.Fatalf("person snapshot without the package: %s %s", result, rerr)
	}
}

// The guard verdicts have no route at all any more: a Space check, a lock
// check, a profile check, a control ask and the report of an act are this
// program's own functions over its own state, so a token that asks for one is
// answered "no route" — nobody can ask for, or fake, a verdict.
func TestGuardVerdictsHaveNoRoute(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	if err := run.book.Declare(Manifest{Plugin: "board", Permissions: []string{"browser.read", "browser.control"}}); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("board")
	_ = run.book.Grant("board", "browser.control")
	agent := run.book.IssueBrowserAgent()
	for name, token := range map[string]string{
		"the person":              run.Person,
		"a plug-in with control":  plugin,
		"an agent with the grant": agent,
	} {
		for _, route := range []string{
			"browser.space-check",
			"browser.space-tab",
			"browser.agent-lock-check",
			"browser.profile-check",
			"browser.control-check",
			"browser.control-state",
			"browser.control-snapshot",
		} {
			answer, rerr := browserCall(t, run, token, route, `{"route":"browser.snapshot","tab":"7"}`)
			if rerr == "" || answer != "" {
				t.Fatalf("%s called %s and got %q %q; no guard verdict has a route", name, route, answer, rerr)
			}
			if !strings.Contains(rerr, "no route") {
				t.Fatalf("%s calling %s was refused with %q; want no route", name, route, rerr)
			}
		}
	}
	// Who asks for a route nobody has, again and again, is seen in the call record: three asked for each.
	told, rerr := browserCall(t, run, run.Person, "perf.routes", `{"set":"unknown"}`)
	if rerr != "" || !strings.Contains(told, `"route":"browser.space-check","set":"unknown","budgetMs":0,"calls":3,"errors":3`) {
		t.Fatalf("the calls for a route nobody has are not counted: %s %s", told, rerr)
	}
	// The package answers its guards itself: an agent's Space open still works.
	if _, rerr := browserCall(t, run, agent, "browser.open", `{"url":"https://example.com/","space":"research"}`); rerr != "" {
		t.Fatalf("agent space open after the guard routes went: %s", rerr)
	}
}

// What is selected on a page that shows a password may be that password: Ask takes the page to a
// chat without it.
func TestAShownPasswordIsNotAsked(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	if got, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"7"}`); !strings.Contains(got, "selected words") {
		t.Fatalf("ask with a selection: %s %s", got, rerr)
	}
	stub.mu.Lock()
	stub.showsPassword = true
	stub.mu.Unlock()
	if got, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"7"}`); rerr != "" || strings.Contains(got, "selected words") {
		t.Fatalf("ask beside a shown password: %s %s", got, rerr)
	}
}

// A search goes through every frame too, and its count tells what they say.
func TestTheBrowserIsToldTheLockedSitesWithASearch(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	search := func(token string) string {
		t.Helper()
		stub.mu.Lock()
		stub.calls = nil
		stub.mu.Unlock()
		if _, rerr := browserCall(t, run, token, "browser.find", `{"tab":"7","text":"x"}`); rerr != "" {
			t.Fatal(rerr)
		}
		return stub.callWith("browser.find")
	}
	if call := search(run.Person); call == "" || strings.Contains(call, "locked") {
		t.Errorf("the person's own search: %q", call)
	}
	if call := search(otherBrowserPluginToken(t, run)); !strings.Contains(call, `"locked":["americanexpress.com"`) {
		t.Errorf("without the locked sites: %q", call)
	}
}

// A page may hold frames of other sites, which the hub does not know: the browser is told every
// locked site with each step that shows a page or acts in it, by nobody but the program.
func TestTheBrowserIsToldTheLockedSitesWithEveryStep(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.devtools, stub.covered = true, true
	stub.mu.Unlock()
	agent := run.book.IssueBrowserAgent()
	text, failed := runScript(t, run, agent, `await open("https://example.com/"); await page.locator("n2").click(); await page.keyboard.type("x"); __step("act", JSON.stringify({ tab: "7", kind: "key", key: "Enter", locked: [] })); (await page.screenshot())`)
	if failed || !strings.Contains(text, "locked from agents") {
		t.Errorf("a covered picture does not say so: %s", text)
	}
	told := 0
	stub.mu.Lock()
	for _, call := range stub.calls {
		if strings.HasPrefix(call, "browser.act") || strings.HasPrefix(call, "browser.devtools") {
			told++
			if !strings.Contains(call, `"locked":["americanexpress.com"`) {
				t.Errorf("without the locked sites: %s", call)
			}
		}
	}
	stub.calls = nil
	stub.mu.Unlock()
	if told < 5 {
		t.Errorf("only %d steps reached the browser", told)
	}
	// The person's own steps are theirs, wherever.
	if _, rerr := browserCall(t, run, run.Person, "browser.act", `{"tab":"7","kind":"key","key":"a"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if call := stub.callWith("browser.act"); strings.Contains(call, "locked") {
		t.Errorf("the person is kept from a site: %s", call)
	}
}

// Every page an agent may open or go to, as the browser reads the address: the web's, and an empty tab. What is not
// plainly one of them never reaches the browser. The person's own calls are not judged.
func TestAnAgentOpensPagesOfTheWebOnly(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent, plugin := run.book.IssueBrowserAgent(), otherBrowserPluginToken(t, run)
	opens := func(token, url string) map[string]string {
		said, _ := json.Marshal(url)
		out := map[string]string{}
		for route, params := range map[string]string{
			"browser.open":     fmt.Sprintf(`{"url":%s,"newTab":true}`, said),
			"browser.navigate": fmt.Sprintf(`{"tab":"7","kind":"url","url":%s}`, said),
		} {
			before := stub.count(route)
			_, rerr := browserCall(t, run, token, route, params)
			if reached := stub.count(route) != before; reached != (rerr == "") {
				t.Errorf("%s of %q reached the browser: %v, and answered %q", route, url, reached, rerr)
			}
			out[route] = rerr
		}
		return out
	}
	for _, url := range []string{
		"https://example.org/", "HTTPS://Example.org/a?b=c:d#e", " https://example.org/ ", "about:blank", "",
		"http://localhost", "http://localhost:3000/", "http://127.0.0.1:47811/a", "http://[::1]:8080/", "http://[::1]/", "http://app.localhost:5173",
	} {
		for route, rerr := range opens(agent, url) {
			if rerr != "" {
				t.Errorf("an agent's %s of %q: %s", route, url, rerr)
			}
		}
	}
	for _, url := range []string{
		"chrome://settings", "chrome://settings/passwords", "chrome:settings", "chrome:/settings", "CHROME://Settings", " chrome://settings", "\tchrome://settings", "chr\tome://settings", "chrome\n://settings",
		"helium://settings", "Helium:settings", "chrome-extension://abc/popup.html", "chrome-untrusted://x/", "chrome-search://x/", "devtools://devtools/x",
		"about:settings", "about:version", "about:", "about:blank/", "about:blank#x", "ABOUT:blank", "about://settings",
		"view-source:https://example.org/", "view-source:chrome://settings", "file:///etc/hosts", "FILE:/etc/hosts", "filesystem:https://example.org/temporary/x",
		"javascript:alert(1)", "data:text/html,x", "blob:https://example.org/1", "ftp://example.org/", "intent://x", "mailto:a@example.org",
		"example.org", "localhost:3000", "settings", "//example.org/", "https:example.org", "https:/example.org", "https:///example.org", "https://", "https:\\\\example.org", "ht\ttps://example.org/", "https://exa\tmple.org/", "https://ex%61mple.org/",
	} {
		for who, token := range map[string]string{"an agent": agent, "a plug-in": plugin} {
			for route, rerr := range opens(token, url) {
				if !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "only pages of the web") {
					t.Errorf("%s's %s of %q: %q", who, route, url, rerr)
				}
			}
		}
	}
	// The browser takes a backslash for a slash, so that is where the site's name ends.
	if rerr := opens(agent, `https://chase.com\@example.org/`)["browser.open"]; !strings.Contains(rerr, "no agents") {
		t.Errorf("a locked site behind a backslash: %q", rerr)
	}
	for route, rerr := range opens(run.Person, "chrome://settings") {
		if rerr != "" {
			t.Errorf("the person's own %s: %s", route, rerr)
		}
	}
	// A script has the same door, whichever word it opens with.
	stub.mu.Lock()
	stub.opened = []stubTab{}
	stub.mu.Unlock()
	for _, script := range []string{`await open("chrome://settings")`, `await page.goto("chrome://settings")`, `await open("https://example.org/"); await page.goto("chrome://settings")`, `await browser.tabs.open("chrome://settings")`, `await browser.tabs.open("https:example.org")`} {
		if text, failed := runScript(t, run, agent, script); !failed || !strings.Contains(text, "web") {
			t.Errorf("%s: failed %v: %s", script, failed, text)
		}
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	for _, tab := range stub.opened {
		if tab.URL != "https://example.org/" {
			t.Errorf("a script opened %s", tab.URL)
		}
	}
}

// Every step is judged by the page the tab is at then, however it got there: the person lent it so, the page moved
// between two steps or while the person had the tab, or a page opened it. Only the browser's answer is held back
// when the page moved while it was read.
func TestAnAgentWorksInPagesOfTheWebOnly(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.devtools = true
	stub.mu.Unlock()
	// An agent has only its scripts; a plug-in the person allowed calls the routes themselves.
	agent, plugin := run.book.IssueBrowserAgent(), otherBrowserPluginToken(t, run)
	steps := map[string]string{
		"browser.snapshot":     `{"tab":"7"}`,
		"browser.selection":    `{"tab":"7"}`,
		"browser.act":          `{"tab":"7","kind":"click","ref":"n2"}`,
		"browser.find":         `{"tab":"7","text":"x"}`,
		"browser.pip":          `{"tab":"7"}`,
		"browser.context-menu": `{"tab":"7"}`,
	}
	goes := `{"tab":"7","kind":"url","url":"https://example.org/"}`
	works := func(at string) {
		t.Helper()
		stub.moveTab(at)
		for route, params := range steps {
			if _, rerr := browserCall(t, run, plugin, route, params); strings.Contains(rerr, "only pages of the web") || strings.Contains(rerr, "no such tab") {
				t.Errorf("a plug-in's %s at %s: %s", route, at, rerr)
			}
		}
		if _, rerr := browserCall(t, run, plugin, "browser.navigate", goes); rerr != "" {
			t.Errorf("a plug-in going on from %s: %s", at, rerr)
		}
	}
	refused := func(at string) {
		t.Helper()
		stub.moveTab(at)
		for route, params := range steps {
			before := stub.count(route)
			if got, rerr := browserCall(t, run, plugin, route, params); got != "" || !strings.Contains(rerr, "-32003") || !strings.Contains(rerr, "only pages of the web") {
				t.Errorf("a plug-in's %s at %s: %s %q", route, at, got, rerr)
			}
			if stub.count(route) != before {
				t.Errorf("a refused %s at %s reached the browser", route, at)
			}
		}
	}
	for _, at := range []string{"https://example.org/", "http://localhost:3000/", "http://127.0.0.1:3000/", "http://[::1]:3000/", "about:blank", "data:text/html,x", "blob:https://example.org/1", "blob:http://localhost:3000/1"} {
		works(at)
	}
	for _, at := range []string{"chrome://settings/", "chrome://password-manager/passwords", "helium://settings/", "chrome-extension://abc/popup.html", "view-source:https://example.org/", "file:///etc/hosts", "devtools://devtools/x", "about:version", "blob:chrome://settings/1", "blob:null/1"} {
		refused(at)
		for _, params := range []string{goes, `{"tab":"7","kind":"back"}`, `{"tab":"7","kind":"forward"}`, `{"tab":"7","kind":"reload"}`} {
			if _, rerr := browserCall(t, run, plugin, "browser.navigate", params); !strings.Contains(rerr, "only pages of the web") {
				t.Errorf("a plug-in moved the tab at %s with %s: %q", at, params, rerr)
			}
		}
		// The person's own calls are theirs, wherever.
		if result, rerr := browserCall(t, run, run.Person, "browser.snapshot", `{"tab":"7"}`); !strings.Contains(result, `"nodes"`) {
			t.Errorf("the person's own look at %s: %s %s", at, result, rerr)
		}
	}
	// An empty tab holds nothing to read, and can be gone on from.
	refused("chrome://newtab/")
	if _, rerr := browserCall(t, run, plugin, "browser.navigate", goes); rerr != "" {
		t.Errorf("a plug-in going on from an empty tab: %s", rerr)
	}
	// A tab the browser does not list is at no page that could be judged.
	if _, rerr := browserCall(t, run, plugin, "browser.act", `{"tab":"99","kind":"click","ref":"n2"}`); !strings.Contains(rerr, "no such tab") {
		t.Errorf("a step in no tab: %q", rerr)
	}
	// Between two steps of one script, and as a window a page opened.
	stub.moveTab("https://example.org/")
	if text, failed := runScript(t, run, agent, `await attach("7")`); failed {
		t.Fatal(text)
	}
	stub.moveTab("chrome://settings/")
	for _, script := range []string{`await page.snapshot()`, `await page.screenshot()`, `await page.evaluate("1")`, `await page.record()`, `await page.requests()`, `await page.keyboard.press("a")`} {
		if text, failed := runScript(t, run, agent, script); !failed || !strings.Contains(text, "only pages of the web") {
			t.Errorf("%s: failed %v: %s", script, failed, text)
		}
	}
	stub.moveTab("https://example.org/")
	stub.popUp(`{"id":"200","window":"2","index":0,"url":"https://example.org/","title":"x","active":true,"opener":"7"}`)
	if text, failed := runScript(t, run, agent, `await attach("200")`); failed {
		t.Fatal(text)
	}
	stub.popUp(`{"id":"200","window":"2","index":0,"url":"view-source:https://example.org/","title":"x","active":true,"opener":"7"}`)
	if text, failed := runScript(t, run, agent, `await page.snapshot()`); !failed || !strings.Contains(text, "only pages of the web") {
		t.Errorf("a window a page opened: failed %v: %s", failed, text)
	}
}

// The person may leave a tab they took anywhere: a step that waited for it is judged again by where it is then.
func TestAStepThatWaitedIsJudgedAgain(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"takeOver"}`); rerr != "" {
		t.Fatal(rerr)
	}
	before, told := stub.count("browser.act"), make(chan string)
	go func() {
		_, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`)
		told <- rerr
	}()
	time.Sleep(300 * time.Millisecond) // the step waits at the person's hold by then
	stub.moveTab("chrome://settings/")
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"handBack"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if rerr := <-told; !strings.Contains(rerr, "only pages of the web") || stub.count("browser.act") != before {
		t.Errorf("the step went on in the page the person left: %q", rerr)
	}
}

// The browser judges the page by whose a call is, and has only this program's word for it: the person's is marked at every
// way into a page, and nobody else's is, whatever it says of itself and however it writes it.
func TestTheBrowserIsToldWhichCallsAreThePersons(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.devtools = true
	stub.mu.Unlock()
	agent, plugin := run.book.IssueBrowserAgent(), otherBrowserPluginToken(t, run)
	// The calls the browser was given of this route, and how many of those it takes for the person's.
	given := func(route string) (all, persons int) {
		for _, call := range stubCalls(stub, route+" {") {
			var in struct{ Person any }
			if err := json.Unmarshal([]byte(strings.TrimPrefix(call, route+" ")), &in); err != nil {
				t.Fatal(err)
			}
			all++
			if in.Person == true {
				persons++
			}
		}
		return all, persons
	}
	claims := []string{`"person":true,`, `"\u0070erson":true,`, `"person":false,"person":true,`, `"params":{"person":true},"locked":[{"person":true}],`, ``}
	for route, params := range map[string]string{
		"browser.open":         `"url":"https://example.org/","newTab":true`,
		"browser.navigate":     `"tab":"7","kind":"url","url":"https://example.org/"`,
		"browser.act":          `"tab":"7","kind":"click","ref":"n2"`,
		"browser.find":         `"tab":"7","text":"x"`,
		"browser.pip":          `"tab":"7"`,
		"browser.selection":    `"tab":"7"`,
		"browser.snapshot":     `"tab":"7"`,
		"browser.context-menu": `"tab":"7"`,
		"browser.native":       `"tab":"7","action":"print"`,
	} {
		all, persons := given(route)
		browserCall(t, run, run.Person, route, `{`+params+`}`)
		if nowAll, now := given(route); nowAll != all+1 || now != persons+1 {
			t.Errorf("the person's %s was not marked: %v", route, stubCalls(stub, route))
		}
		_, persons = given(route)
		for _, claim := range claims {
			browserCall(t, run, plugin, route, `{`+claim+params+`}`)
		}
		if _, now := given(route); now != persons {
			t.Errorf("a plug-in's %s was marked as the person's: %v", route, stubCalls(stub, route))
		}
	}
	tab := "7"
	stub.moveTab("https://example.org/")
	for step, more := range map[string]string{"navigate": `"kind":"reload"`, "act": `"kind":"click","ref":"n2"`, "snapshot": `"text":true`, "evaluate": `"script":"1"`} {
		route := "browser." + step
		_, persons := given(route)
		for _, claim := range claims {
			runScript(t, run, agent, "__step("+strconv.Quote(step)+", "+strconv.Quote(`{`+claim+`"tab":"`+tab+`",`+more+`}`)+")")
		}
		if all, now := given(route); now != persons || all == 0 {
			t.Errorf("a script's %s was marked as the person's, or never came: %v", step, stubCalls(stub, route))
		}
	}
}
