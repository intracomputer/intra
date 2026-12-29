package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// tabVerbs is every browser route that names a tab: each must answer a caller that may
// not see the private window "no such tab" for a private tab's id (#1692).
var tabVerbs = []string{
	"browser.activate", "browser.act", "browser.ask", "browser.close", "browser.find",
	"browser.freeze", "browser.keep-site", "browser.move", "browser.navigate", "browser.pin",
	"browser.pip", "browser.selection", "browser.snapshot", "browser.split", "browser.unpin",
	"browser.native", "browser.context-menu",
}

// TestPrivateTabIsNoSuchTabToAnyoneElse: the private window has one gate where every call
// enters the Browser program. An agent, another plug-in, and the person's own call without
// `private: true` (any screen but the Browser House) get "no such tab" for a private tab on
// every tab verb and never see it listed; the person asking with `private: true` does.
func TestPrivateTabIsNoSuchTabToAnyoneElse(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.tabProfile = "private"
	stub.mu.Unlock()
	callers := []struct{ name, token string }{
		{"a browser agent", run.book.IssueBrowserAgent()},
		{"another plug-in", otherBrowserPluginToken(t, run)},
		{"the person without private", run.Person},
	}
	for _, c := range callers {
		for _, route := range tabVerbs {
			got, rerr := browserCall(t, run, c.token, route, `{"tab":"7","tabs":["7"],"tabId":"7","url":"https://example.com/x","kind":"click","selector":"a","action":"reload","text":"x","index":0}`)
			if rerr == "" || strings.Contains(got, `"7"`) {
				t.Fatalf("%s on %s reached the private tab: %s %s", c.name, route, got, rerr)
			}
			if strings.Contains(rerr, "-32003") && c.name != "the person without private" {
				continue // refused before the program: it never reaches the tab either
			}
			if !strings.Contains(rerr, "no such tab") {
				t.Fatalf("%s on %s: want no such tab, got %s", c.name, route, rerr)
			}
		}
		if got, _ := browserCall(t, run, c.token, "browser.tabs", `{}`); strings.Contains(got, `"id":"7"`) {
			t.Fatalf("%s sees the private tab listed: %s", c.name, got)
		}
	}
	if got, _ := browserCall(t, run, run.Person, "browser.tabs", `{"private":true}`); !strings.Contains(got, `"id":"7"`) {
		t.Fatalf("the Browser House asking with private does not see its own tab: %s", got)
	}
}

// TestNobodyReachesAPrivateWindowByItsNumber: a call that names a window it may not see is refused under either name of its
// route, and none of it reaches the browser. The words are the same for a private window, for one that has no tab yet, and for a
// number that no window has: trying numbers tells nobody that a private window is open. Naming the call private changes nothing.
func TestNobodyReachesAPrivateWindowByItsNumber(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	calls := map[string]string{
		"native":         `"action":"extensions"`,
		"extension-list": `"watch":false`,
		"extension":      `"id":"abcdefghijklmnopabcdefghijklmnop","action":"open-popup"`,
		"split":          `"tabs":[]`,
		"context-menu":   `"command":"reload"`,
	}
	callers := []struct{ name, token string }{
		{"a browser agent", run.book.IssueBrowserAgent()},
		{"a chat's agent", run.book.IssueThreadAgent("chat-1")},
		{"another plug-in", otherBrowserPluginToken(t, run)},
		{"the person without private", run.Person},
	}
	// What each call was told, its window's number left out.
	told := map[string]string{}
	try := func(what, window string) {
		for verb, input := range calls {
			for _, set := range []string{"browser.", "browser-native."} {
				for _, c := range callers {
					// The browser's own layer is the person's, and sees all of it.
					if c.token == run.Person && set == "browser-native." {
						continue
					}
					for _, more := range []string{"", `,"private":true`} {
						if more != "" && c.token == run.Person {
							continue
						}
						got, rerr := browserCall(t, run, c.token, set+verb, `{`+input+`,"window":"`+window+`"`+more+`}`)
						if rerr == "" {
							t.Errorf("%s on %s%s with %s%s: %s", c.name, set, verb, what, more, got)
						}
						key := c.name + " " + set + verb + more
						said := strings.ReplaceAll(rerr, "window "+window, "window N")
						if was, ok := told[key]; ok && was != said {
							t.Errorf("%s hears another word for %s: %s, was %s", key, what, said, was)
						}
						told[key] = said
					}
				}
				if stub.saw(set + verb) {
					t.Errorf("a refused %s%s with %s reached the browser: %v", set, verb, what, stubCalls(stub, set+verb))
				}
			}
		}
	}
	try("a private window that has no tab yet", "2")
	stub.mu.Lock()
	stub.opened = append(stub.opened, stubTab{ID: "normal-1", Window: "1", URL: "https://normal.example/"}, stubTab{ID: "private-1", Window: "2", URL: "https://private.example/", Profile: "private"})
	stub.mu.Unlock()
	try("a private window", "2")
	try("a number no window has", "4711")
	// The person's own window is named as ever.
	if _, rerr := browserCall(t, run, run.Person, "browser.extension-list", `{"window":"1"}`); !stub.saw("browser.extension-list") {
		t.Errorf("a normal window is not reached by its number: %s", rerr)
	}
}

// TestOnlyThePersonOpensALinkInPrivate: the page menu's Open Link in Private Window opens a
// private tab, so only the person's Browser House (`private: true`) may run it; anyone else
// is refused before the browser sees the call, on a normal tab too (#1692).
func TestOnlyThePersonOpensALinkInPrivate(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	callers := []struct{ name, token string }{
		{"a browser agent", run.book.IssueBrowserAgent()},
		{"another plug-in", otherBrowserPluginToken(t, run)},
		{"the person without private", run.Person},
	}
	for _, c := range callers {
		got, rerr := browserCall(t, run, c.token, "browser.context-menu", `{"tab":"7","command":"open-link-private"}`)
		if !strings.Contains(rerr, "-32003") {
			t.Fatalf("%s opened a link in private: %s %s", c.name, got, rerr)
		}
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.context-menu", `{"tab":"7","command":"open-link-private","private":true}`); strings.Contains(rerr, "-32003") {
		t.Fatalf("the Browser House was refused its own private link: %s", rerr)
	}
}

// TestOnlyThePersonWorksTheBrowsersOwnParts: its bubbles and pages, a step on a tab and an extension's button take the
// person. A plug-in they allowed the browser is refused, its tab named or not, and nothing reaches the browser.
func TestOnlyThePersonWorksTheBrowsersOwnParts(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	others := map[string]string{"an agent": run.book.IssueBrowserAgent(), "another plug-in": otherBrowserPluginToken(t, run)}
	for _, call := range [][2]string{
		{"browser.native", `{"action":"bookmark"}`},
		{"browser.native", `{"action":"print","tab":"7"}`},
		{"browser.extension", `{"id":"one","action":"open-popup"}`},
		{"browser.extension", `{"id":"one","action":"pin"}`},
	} {
		before := stub.count(call[0] + " {")
		for who, token := range others {
			if got, rerr := browserCall(t, run, token, call[0], call[1]); !strings.Contains(rerr, "-32003") {
				t.Errorf("%s on %s %s: %s %s", who, call[0], call[1], got, rerr)
			}
		}
		if stub.count(call[0]+" {") != before {
			t.Errorf("a refused %s reached the browser", call[0])
		}
		// The person's own goes through, to a stand-in that knows no such call.
		if _, rerr := browserCall(t, run, run.Person, call[0], call[1]); stub.count(call[0]+" {") != before+1 {
			t.Errorf("the person's %s never reached the browser: %s", call[0], rerr)
		}
	}
}

// TestOnlyThePersonOpensATabThatKeepsItsSite: browser.open's keepSite marks a tab as
// browser.keep-site does, which no agent may call, so an agent's open reaches the browser
// without it and the person's with it.
func TestOnlyThePersonOpensATabThatKeepsItsSite(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	marked := func() int {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		n := 0
		for _, c := range stub.calls {
			if strings.HasPrefix(c, "browser.open ") && strings.Contains(c, `"keepSite":true`) {
				n++
			}
		}
		return n
	}
	if _, rerr := browserCall(t, run, run.book.IssueBrowserAgent(), "browser.open", `{"url":"https://example.org/","space":"r","keepSite":true}`); rerr != "" || stub.count("browser.open") == 0 {
		t.Fatalf("the agent's open never reached the browser: %s", rerr)
	}
	if n := marked(); n != 0 {
		t.Fatalf("an agent marked a tab as keeping its site (%d)", n)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.open", `{"url":"https://example.net/","keepSite":true}`); rerr != "" {
		t.Fatalf("the person's open failed: %s", rerr)
	}
	if n := marked(); n != 1 {
		t.Fatalf("the person's mark did not reach the browser (%d)", n)
	}
}

// TestOnlyThePersonOpensAWindow: browser.open's window brings a new window to the front, so an agent's
// open and another plug-in's reach the browser without it and the person's with it.
func TestOnlyThePersonOpensAWindow(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	opened := func() (all, windows int) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		for _, c := range stub.calls {
			if strings.HasPrefix(c, "browser.open ") {
				all++
				if strings.Contains(c, `"window"`) {
					windows++
				}
			}
		}
		return all, windows
	}
	for i, one := range []struct{ who, token, input string }{
		{"an agent", run.book.IssueBrowserAgent(), `{"url":"https://example.org/","space":"r","window":true}`},
		{"another plug-in", otherBrowserPluginToken(t, run), `{"url":"https://example.com/","window":true}`},
	} {
		if _, rerr := browserCall(t, run, one.token, "browser.open", one.input); rerr != "" {
			t.Fatalf("%s's open failed: %s", one.who, rerr)
		}
		if all, windows := opened(); all != i+1 || windows != 0 {
			t.Fatalf("%s's open: %d reached the browser, %d of them with a window", one.who, all, windows)
		}
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.open", `{"url":"https://example.net/","window":true}`); rerr != "" {
		t.Fatalf("the person's open failed: %s", rerr)
	}
	if _, windows := opened(); windows != 1 {
		t.Fatalf("the person's window did not reach the browser (%d)", windows)
	}
}

// TestAChangeOfPrivateTabsIsSilent: whoever may not see private tabs and watches the tabs hears nothing when only private
// ones changed, one or many, as a list or as rows. A change of a visible tab arrives, without the private ones (#2645).
func TestAChangeOfPrivateTabsIsSilent(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	sequence := 0
	tab := func(id, profile, title string, index int) string {
		return fmt.Sprintf(`{"id":%q,"window":"%s-window","index":%d,"title":%q,"url":"https://%s.invalid/","profile":%q}`, id, profile, index, title, id, profile)
	}
	list := func(tabs ...string) string {
		sequence++
		return fmt.Sprintf(`snapshot {"sequence":%d,"contract":"0.1.0","tabs":[%s],"popups":[]}`, sequence, strings.Join(tabs, ","))
	}
	updated := func(tab string) string {
		sequence++
		return fmt.Sprintf(`tab.updated {"sequence":%d,"tab":%s}`, sequence, tab)
	}
	removed := func(id string) string {
		sequence++
		return fmt.Sprintf(`tab.removed {"sequence":%d,"tab":%q}`, sequence, id)
	}
	one, two := tab("1", "work", "one", 0), tab("2", "work", "two", 1)
	three, renamed := tab("3", "work", "three", 2), tab("1", "work", "one again", 0)
	p8, p9 := tab("8", "private", "secret", 0), tab("9", "private", "secret", 1)
	events := []string{
		list(one, two, p8, p9),
		// only private tabs changed: moved, all closed, opened again
		list(one, two, tab("9", "private", "secret", 0), tab("8", "private", "secret", 1)),
		list(one, two),
		list(p8, p9, one, two),
		updated(tab("8", "private", "secret too", 0)),
		removed("8"),
		// a visible one is told by itself, and the next list of private changes is measured against it
		updated(renamed),
		list(renamed, two, p8),
		updated(three),
		removed("2"),
		list(renamed, three, p8, p9),
		// a visible and a private one changed together
		list(one, two, p9),
	}
	stub.mu.Lock()
	stub.tabEvents = events
	stub.mu.Unlock()

	hears := func(token, params string, want int) (told []string, whole, refused string) {
		t.Helper()
		ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"browser.tabs","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		lines := bufio.NewReader(resp.Body)
		for len(told) < want {
			line, err := lines.ReadString('\n')
			if err != nil {
				t.Fatalf("the watch ended after %q: %v %s", told, err, whole+line)
			}
			var said struct {
				Error  json.RawMessage `json:"error"`
				Params struct {
					Event string `json:"event"`
					Data  struct {
						Sequence int `json:"sequence"`
						Tabs     []struct {
							ID string `json:"id"`
						} `json:"tabs"`
					} `json:"data"`
				} `json:"params"`
			}
			if err := json.Unmarshal([]byte(line), &said); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			if said.Error != nil {
				return told, whole, string(said.Error)
			}
			names := ""
			for _, tab := range said.Params.Data.Tabs {
				names += " " + tab.ID
			}
			told, whole = append(told, fmt.Sprintf("%d %s%s", said.Params.Data.Sequence, said.Params.Event, names)), whole+line
		}
		return told, whole, ""
	}
	// The last event is a visible change, so whatever was told before it has arrived. The numbers are this watcher's own.
	want := []string{"1 snapshot 1 2", "2 tab.updated", "3 tab.updated", "4 tab.removed", "5 snapshot 1 2"}
	// An agent may not follow the tabs at all.
	if _, _, refused := hears(run.book.IssueBrowserAgent(), `{"watch":true}`, 1); !strings.Contains(refused, "-32003") {
		t.Errorf("a browser agent follows the tabs: %s", refused)
	}
	for _, c := range []struct{ name, token string }{
		{"another plug-in", otherBrowserPluginToken(t, run)},
		{"the person without private", run.Person},
	} {
		told, whole, refused := hears(c.token, `{"watch":true}`, len(want))
		if refused != "" || strings.Join(told, "|") != strings.Join(want, "|") || strings.Contains(whole, "private") || strings.Contains(whole, "secret") {
			t.Errorf("%s was told %q, want %q: %s %s", c.name, told, want, whole, refused)
		}
	}
	if told, _, _ := hears(run.Person, `{"watch":true,"private":true}`, len(events)); len(told) < 4 || told[2] != "3 snapshot 1 2" || told[3] != "4 snapshot 8 9 1 2" {
		t.Errorf("the Browser House asking with private was told %q", told)
	}
}

// TestAStepOfAScriptCannotWatch: a watch never answers, so a step that asks for one is refused at once.
func TestAStepOfAScriptCannotWatch(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.tabEvents = []string{}
	stub.mu.Unlock()
	agent := run.book.IssueBrowserAgent()
	for _, verb := range []string{"tabs", "listed", "downloads", "snapshot"} {
		script, _ := json.Marshal(map[string]string{"script": fmt.Sprintf("return __step(%q, %q)", verb, `{"watch":true}`)})
		began := time.Now()
		got, rerr := browserCall(t, run, agent, "browser.run", string(script))
		if !strings.Contains(got+rerr, "a step of a script cannot watch") || time.Since(began) > 10*time.Second {
			t.Errorf("%s with a watch, after %s: %s %s", verb, time.Since(began), got, rerr)
		}
	}
}

const (
	extensionOne   = `{"id":"one","name":"One","icon":"","pinned":true,"hasPopup":true,"badge":"3"}`
	extensionTwo   = `{"id":"two","name":"Two","icon":"","pinned":false,"hasPopup":true,"badge":""}`
	extensionThree = `{"id":"three","name":"Three","icon":"","pinned":false,"hasPopup":true,"badge":""}`
)

// TestACallIsAnsweredForTheWindowItNames: a private window and a normal one stand beside each other and each follows its
// own extensions, whichever is in front. To whoever may not see it the private one is no window at all, and none of its
// changes is told.
func TestACallIsAnsweredForTheWindowItNames(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	set := func(work, private []string) {
		stub.mu.Lock()
		stub.extensions, stub.privateExtensions = work, private
		stub.mu.Unlock()
	}
	set([]string{extensionOne, extensionTwo}, []string{extensionTwo})
	stub.mu.Lock()
	stub.opened = []stubTab{{ID: "7", Window: "1", URL: "https://example.com/", Active: true, Profile: "work"}, {ID: "8", Window: "2", URL: "https://secret.example/", Active: true, Profile: "private"}}
	stub.mu.Unlock()
	for _, front := range []string{"work", "private"} {
		stub.show(front)
		for _, c := range []struct{ params, want string }{
			{`{"private":true,"window":"1"}`, "one two"}, {`{"private":true,"window":"2"}`, "two"}, {`{"window":"1"}`, "one two"}, {`{}`, "one two"},
		} {
			got, rerr := browserCall(t, run, run.Person, "browser.extension-list", c.params)
			if has := strings.Contains(got, `"one"`); rerr != "" || !strings.Contains(got, `"two"`) || has != strings.Contains(c.want, "one") {
				t.Errorf("%s with %s in front, want %s: %s %s", c.params, front, c.want, got, rerr)
			}
		}
	}
	other := otherBrowserPluginToken(t, run)
	stub.mu.Lock()
	stub.calls = nil
	stub.mu.Unlock()
	for route, params := range map[string]string{"browser.extension-list": `{"window":"2"}`, "browser.extension": `{"id":"two","action":"open-popup","window":"2"}`, "browser.split": `{"tabs":[],"window":"2"}`, "browser.native": `{"action":"downloads","window":"2"}`, "browser.context-menu": `{"window":"2"}`} {
		for name, token := range map[string]string{"another plug-in": other, "the person without private": run.Person} {
			if got, rerr := browserCall(t, run, token, route, params); rerr == "" || strings.Contains(got+rerr, "rivate window") && !strings.Contains(rerr, "-32003") {
				t.Errorf("%s on %s of the private window: %s %s", name, route, got, rerr)
			}
		}
		if stub.saw(route + " ") {
			t.Errorf("%s reached the private window: %v", route, stub.calls)
		}
	}
	theirs := follows(t, run, run.Person, "browser.extension-list", `{"watch":true,"private":true,"window":"2"}`)
	next := follows(t, run, other, "browser.extension-list", `{"watch":true}`)
	if line := theirs(); strings.Contains(line, `"one"`) {
		t.Errorf("the private window: %s", line)
	}
	if line := next(); !strings.Contains(line, `"event":"snapshot"`) || !strings.Contains(line, `"one"`) {
		t.Errorf("another plug-in: %s", line)
	}
	set([]string{extensionOne, extensionTwo}, []string{extensionTwo, extensionThree})
	if line := theirs(); !strings.Contains(line, `"three"`) {
		t.Errorf("the private window, after a change of its own: %s", line)
	}
	set([]string{extensionTwo}, []string{extensionTwo, extensionThree})
	if line := next(); strings.Contains(line, `"three"`) || strings.Contains(line, `"one"`) {
		t.Errorf("another plug-in was told of the private window's: %s", line)
	}
}

// follows reads a watch of a route line by line; "" is a watch that ended.
func follows(t *testing.T, run *Running, token, method string, params string) func() string {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(stop)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	lines := bufio.NewReader(resp.Body)
	return func() string {
		line, _ := lines.ReadString('\n')
		return line
	}
}

// browserRead is one way to ask a route of the browser that reads.
type browserRead struct{ route, params string }

// browserReads is every route of the browser that reads, as its contract says, with the input of the contract's own
// example, and again for every profile where it takes one. watched are those that can be followed.
func browserReads(t *testing.T) (asks, watched []browserRead) {
	t.Helper()
	files, _ := filepath.Glob("../contract/routes/browser/browser.*.json")
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var route struct {
			Name, Access string
			Input        struct{ Properties map[string]json.RawMessage }
			Example      struct{ Input map[string]any }
		}
		if err := json.Unmarshal(raw, &route); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if route.Access != "read" {
			continue
		}
		with := func(key string, value any) browserRead {
			input := maps.Clone(route.Example.Input)
			if input == nil {
				input = map[string]any{}
			}
			if key != "" {
				input[key] = value
			}
			params, _ := json.Marshal(input)
			return browserRead{route.Name, string(params)}
		}
		asks = append(asks, with("", nil))
		if _, takes := route.Input.Properties["profile"]; takes {
			for _, profile := range []string{"work", "private"} {
				asks = append(asks, with("profile", profile))
			}
		}
		if _, takes := route.Input.Properties["watch"]; takes {
			watched = append(watched, with("watch", true))
		}
	}
	if len(asks) < 20 {
		t.Fatalf("the contract lists only %d routes that read", len(asks))
	}
	return asks, watched
}

// TestEveryReadIsTheSameWhateverWindowIsInFront: every route that reads answers whoever may not see the private window
// the same, byte for byte, with that window closed, behind and in front, and a follower hears nothing of it. The routes
// are the contract's, so a new one is asked too; one that never answers here fails until the stand-in browser knows it.
// What an agent's script reads (browser.help) is asked beside them.
func TestEveryReadIsTheSameWhateverWindowIsInFront(t *testing.T) {
	t.Parallel()
	suggests := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `["intra",["intra jobs"],"",{}]`) }))
	t.Cleanup(suggests.Close)
	run, stub := startBrowserPackageStubEnv(t, map[string][]string{"browser": {"INTRA_SUGGEST_URL=" + suggests.URL + "/?q=", "INTRA_AGENT_ACTIVITY_MS=600000"}})
	asks, watched := browserReads(t)
	const theirs = "intra secret"
	stub.mu.Lock()
	stub.extensions, stub.privateExtensions = []string{extensionOne, extensionTwo}, []string{extensionTwo}
	stub.bookmarks = []stubBookmarkFolder{{Id: "bookmarks", Title: "Bookmarks", Items: []stubBookmark{{Id: "m1", Title: "intra marked", Url: "https://marked.example/"}}}}
	stub.closed = []string{`{"id":"12","title":"Closed","url":"https://closed.example/"}`}
	stub.visited = []stubPage{{Url: "https://intra.example/", Title: "Intra", VisitedAtMs: 1000}}
	stub.matches = []map[string]any{{"kind": "url", "title": "Intra page", "url": "https://example.com/"}, {"kind": "history", "title": "Intra", "url": "https://intra.example/"}}
	stub.tabEvents = []string{}
	stub.mu.Unlock()
	sequence := 0
	// The browser with a window in front, and a private one open or not, telling whoever follows its tabs.
	set := func(front string, private bool) {
		stub.show(front)
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.opened = []stubTab{{ID: "7", Window: "1", URL: "https://example.com/", Title: "Intra page", Active: true, Profile: "work"}}
		if private {
			stub.opened = append(stub.opened, stubTab{ID: "8", Window: "2", URL: "https://secret.example/", Title: theirs, Active: true, Profile: "private"})
		}
		tabs, _ := json.Marshal(stub.opened)
		sequence++
		stub.tabEvents = append(stub.tabEvents, fmt.Sprintf(`snapshot {"sequence":%d,"contract":"0.1.0","tabs":%s,"popups":[]}`, sequence, tabs))
	}
	callers := map[string]string{"another plug-in": otherBrowserPluginToken(t, run), "the person without private": run.Person}
	agent, nonce := run.book.IssueThreadAgent("chat-1"), regexp.MustCompile(`nonce="[0-9a-f]+"`)
	scripts := []string{"bookmarks.list()", "bookmarks.folders()", `bookmarks.search("intra")`, "tabs.list()", "tabs.groups()", "tabs.closed()", `history.search("")`, "downloads.list()", "sites.list()", "extensions.list()", "settings.get()"}
	// asksHistory says the person's yes was given.
	asksHistory := false
	answers := func() map[string]string {
		said := map[string]string{}
		if asksHistory {
			for _, script := range scripts {
				text, _ := runScript(t, run, agent, "JSON.stringify(await browser."+script+")")
				said["an agent's script on "+script] = nonce.ReplaceAllString(text, "")
			}
		}
		for name, token := range callers {
			for _, ask := range asks {
				got, rerr := browserCall(t, run, token, ask.route, ask.params)
				said[name+" on "+ask.route+" "+ask.params] = got + rerr
			}
		}
		return said
	}
	answered := map[string]bool{}
	set("work", false)
	done := asking(t, run, agent, `await browser.history.search("")`)
	answerAsk(t, run, "chat:chat-1", "approve")
	<-done
	asksHistory = true
	first := answers()
	for _, script := range scripts {
		if said := first["an agent's script on "+script]; strings.Contains(said, "Error") || !strings.Contains(said, "Looked at") {
			t.Errorf("%s: %s", script, said)
		}
	}
	answers() // reading a tab marks it as one an agent is on, whatever window is in front
	set("work", false)
	closed := answers()
	for key, said := range closed {
		if route := strings.Fields(strings.SplitN(key, " on ", 2)[1])[0]; !strings.Contains(said, `"code":`) {
			answered[route] = true
		}
	}
	var mu sync.Mutex
	heard := map[string][]string{}
	for name, token := range callers {
		for _, ask := range watched {
			key, next := name+" following "+ask.route, follows(t, run, token, ask.route, ask.params)
			first := next()
			if !strings.Contains(first, `"event":"snapshot"`) {
				t.Errorf("%s: %s", key, first)
			}
			go func() {
				for line := next(); line != ""; line = next() {
					mu.Lock()
					heard[key] = append(heard[key], line)
					mu.Unlock()
				}
			}()
		}
	}
	time.Sleep(500 * time.Millisecond) // icons that came late are told again
	mu.Lock()
	clear(heard)
	mu.Unlock()
	for _, state := range []struct {
		name, front string
		private     bool
	}{{"in front", "private", true}, {"behind", "work", true}, {"in front again", "private", true}, {"closed", "work", false}} {
		set(state.front, state.private)
		for key, said := range answers() {
			if said != closed[key] {
				t.Errorf("%s, with the private window %s\nwas: %s\nnow: %s", key, state.name, closed[key], said)
			}
			if strings.Contains(said, "secret") {
				t.Errorf("%s, with the private window %s: %s", key, state.name, said)
			}
		}
		time.Sleep(300 * time.Millisecond) // a follower looks again within this
	}
	mu.Lock()
	for key, lines := range heard {
		t.Errorf("%s, heard of the private window: %s", key, lines)
	}
	mu.Unlock()
	for _, ask := range asks {
		if !answered[ask.route] {
			got, rerr := browserCall(t, run, run.Person, ask.route, ask.params)
			t.Errorf("%s is not covered, it only refuses: %s %s", ask.route, got, rerr)
			answered[ask.route] = true
		}
	}
}

// TestAnOpenLandsInThePersonsOwnWindow: an open that does not ask for the private window lands where a
// link from another app does, and names its tab whatever window is in front.
func TestAnOpenLandsInThePersonsOwnWindow(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	other := otherBrowserPluginToken(t, run)
	for _, c := range []struct{ name, token, params, want string }{
		{"another plug-in", other, `{"url":"https://example.org/plug-in"}`, "work"},
		{"the person without private", run.Person, `{"url":"https://example.org/person"}`, "work"},
		{"the Browser House", run.Person, `{"url":"https://example.org/house","private":true}`, "private"},
	} {
		stub.show("work")
		before, rerr := browserCall(t, run, c.token, "browser.open", c.params)
		if rerr != "" || !strings.Contains(before, `"id":"7"`) {
			t.Errorf("%s with their own window in front: %s %s", c.name, before, rerr)
		}
		stub.mu.Lock()
		stub.calls = nil
		stub.mu.Unlock()
		stub.show("private")
		if got, rerr := browserCall(t, run, c.token, "browser.open", c.params); got != before {
			t.Errorf("%s with the private window in front: %s %s, before it: %s", c.name, got, rerr, before)
		}
		if made := stub.callWith("browser.open "); !strings.Contains(made, fmt.Sprintf(`"profile":%q`, c.want)) {
			t.Errorf("%s with the private window in front: want it in %s: %s", c.name, c.want, made)
		}
	}
	if got, rerr := browserCall(t, run, other, "browser.open", `{"url":"https://example.org/","profile":"private"}`); !strings.Contains(rerr, "-32003") {
		t.Errorf("another plug-in opened a private tab: %s %s", got, rerr)
	}
}
