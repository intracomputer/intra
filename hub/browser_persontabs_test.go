package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// personTabs is a window of made-up tabs: five an agent may know of, among one of a locked site and one of the private window.
func (s *stubShell) personTabs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.livesTabs = true
	s.opened = []stubTab{
		{ID: "1", Window: "1", URL: "https://mail.example/", Title: "Mail", Pinned: true},
		{ID: "2", Window: "1", URL: "https://www.chase.com/home", Title: "My bank"},
		{ID: "3", Window: "1", URL: "https://food.example/tart", Title: "Lemon tart", Active: true},
		{ID: "4", Window: "1", URL: "https://food.example/rye", Title: "Rye bread"},
		{ID: "5", Window: "1", URL: "https://home.example/", Title: "Family letter", Profile: "private"},
		{ID: "6", Window: "1", URL: "https://music.example/", Title: "Song", Audible: true},
		{ID: "8", Window: "1", URL: "https://sea.example/", Title: "Tides"},
	}
	s.placeTabs()
}

func (s *stubShell) placeTabs() {
	for i := range s.opened {
		s.opened[i].Index = i
	}
}

func (s *stubShell) strip() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, tab := range s.opened {
		title := tab.Title
		if tab.Pinned {
			title += "*"
		}
		if tab.Frozen {
			title += "~"
		}
		out = append(out, title)
	}
	return strings.Join(out, ",")
}

// serveTabs answers what changes a tab, on the kept ones; false leaves the call to the stub's plain answer.
func (s *stubShell) serveTabs(w http.ResponseWriter, env envelope) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.livesTabs {
		return false
	}
	var in struct {
		Tab, Id string
		Tabs    []string
		Index   int
	}
	_ = json.Unmarshal(env.Params, &in)
	lists := env.Method == "browser.close" || env.Method == "browser.pin" || env.Method == "browser.unpin" || env.Method == "browser.move"
	if lists && len(in.Tabs) == 1 {
		in.Tab = in.Tabs[0]
	}
	at := slices.IndexFunc(s.opened, func(tab stubTab) bool { return tab.ID == in.Tab })
	var result any
	switch env.Method {
	case "browser.closed-tabs":
		entries := []map[string]string{}
		for _, tab := range s.closedTabs {
			entries = append(entries, map[string]string{"id": "c" + tab.ID, "title": tab.Title, "url": tab.URL})
		}
		result = map[string]any{"entries": entries}
	case "browser.reopen-closed":
		i := slices.IndexFunc(s.closedTabs, func(tab stubTab) bool { return "c"+tab.ID == in.Id })
		if i >= 0 {
			tab := s.closedTabs[i]
			s.closedTabs = slices.Delete(s.closedTabs, i, i+1)
			tab.ID = "9" + tab.ID
			s.opened = slices.Insert(s.opened, min(tab.Index, len(s.opened)), tab)
			result = map[string]any{"done": true, "tab": tab.ID}
		} else {
			result = map[string]bool{"done": false}
		}
	case "browser.close":
		if at >= 0 {
			s.closedTabs = append(s.closedTabs, s.opened[at])
			s.opened = slices.Delete(s.opened, at, at+1)
		}
		result = map[string]any{"closed": []string{}}
		if at >= 0 {
			result = map[string]any{"closed": in.Tabs}
		}
	case "browser.pin", "browser.unpin", "browser.freeze", "browser.activate", "browser.move":
		if at < 0 {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"No tab with that id."}}`, env.ID)
			return true
		}
		tab := s.opened[at]
		switch env.Method {
		case "browser.pin":
			tab.Pinned = true
		case "browser.unpin":
			tab.Pinned = false
		case "browser.freeze":
			tab.Frozen = true
		case "browser.activate":
			for i := range s.opened {
				s.opened[i].Active = false
			}
			tab.Active = true
		case "browser.move":
			s.opened = slices.Delete(s.opened, at, at+1)
			at = min(in.Index, len(s.opened))
			s.opened = slices.Insert(s.opened, at, tab)
		}
		s.opened[at] = tab
		if !s.unnamedTabs {
			tab.Profile = cmp.Or(tab.Profile, "work")
		}
		result = map[string]any{"tab": tab}
		if lists {
			result = map[string]any{"tabs": []stubTab{tab}}
		}
	default:
		return false
	}
	s.placeTabs()
	raw, _ := json.Marshal(result)
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, env.ID, raw)
	return true
}

func tabData(t *testing.T, run *Running, key string) string {
	t.Helper()
	said, rerr := browserCall(t, run, run.Person, "data.list", fmt.Sprintf(`{"plugin":"browser","prefix":%q}`, key))
	if rerr != "" {
		t.Fatal(rerr)
	}
	return said
}

func TestAScriptWorksThePersonsTabs(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	agent := run.book.IssueThreadAgent("chat-1")
	for _, one := range []struct{ does, script, says, did, strip string }{
		{"lists them", `(await browser.tabs.list()).map((t) => t.title).join()`, "Mail,Lemon tart,Rye bread,Song,Tides", "Looked at the open tabs", ""},
		{"pins one", `await browser.tabs.pin("3")`, "", "Pinned 1 tab", "Mail*,My bank,Lemon tart*,Rye bread,Family letter,Song,Tides"},
		{"unpins two", `await browser.tabs.unpin(["1", "3"])`, "", "Unpinned 2 tabs", "Mail,My bank,Lemon tart,Rye bread,Family letter,Song,Tides"},
		{"moves one before another", `await browser.tabs.move("8", "4")`, "", "Moved the tab “Tides”", "Mail,My bank,Lemon tart,Tides,Rye bread,Family letter,Song"},
		{"moves one to the end", `await browser.tabs.move("8")`, "", "Moved the tab “Tides”", "Mail,My bank,Lemon tart,Rye bread,Family letter,Song,Tides"},
		{"groups two", `await browser.tabs.group(["3", "4"], "Recipes")`, "", "Put 2 tabs in the group “Recipes”", ""},
		{"adds to the group", `await browser.tabs.group("8", "Recipes"); (await browser.tabs.groups()).map((g) => g.name + g.count).join()`, "Recipes3", "Put 1 tab in the group “Recipes”", ""},
		{"renames it", `await browser.tabs.renameGroup("Recipes", "Kitchen"); (await browser.tabs.list()).filter((t) => t.group === "Kitchen").length`, "3", "Renamed the group “Recipes” to “Kitchen”", ""},
		{"takes one out", `await browser.tabs.ungroup("8"); (await browser.tabs.groups())[0].count`, "2", "Took 1 tab out of their group", ""},
		{"names one", `await browser.tabs.name("8", "High water"); (await browser.tabs.list()).find((t) => t.id === "8").name`, "High water", "Named the tab “Tides” “High water”", ""},
		{"puts one to sleep", `await browser.tabs.sleep("4")`, "", "Put 1 tab to sleep", "Mail,My bank,Lemon tart,Rye bread~,Family letter,Song,Tides"},
		{"tidies the rest it may see", `await browser.tabs.tidy()`, "", "Put 2 tabs to sleep", "Mail~,My bank,Lemon tart,Rye bread~,Family letter,Song,Tides~"},
		{"shows one", `await browser.tabs.show("4")`, "", "Showed “Rye bread”", ""},
		{"splits", `await browser.tabs.split("3", "4")`, "", "Put two tabs side by side", ""},
		{"opens one for the person", `await browser.tabs.open("https://pear.example/a"); (await tabs()).find((t) => t.url === "https://pear.example/a").yours ?? "theirs"`, "theirs", "Opened pear.example/a for you", ""},
	} {
		text, failed := runScript(t, run, agent, one.script)
		if failed || !strings.Contains(text, one.says) || !strings.Contains(strings.ToLower(text), strings.ToLower(one.did)) {
			t.Errorf("a script %s: %s", one.does, text)
		}
		if one.strip != "" && stub.strip() != one.strip {
			t.Errorf("after a script %s: %s", one.does, stub.strip())
		}
	}
	// The sidebar follows these: they are kept as it keeps them.
	if said := tabData(t, run, "tab-groups/work"); !strings.Contains(said, `"name":"Kitchen"`) || !strings.Contains(said, `"tabs":["3","4"]`) {
		t.Errorf("the groups are kept as %s", said)
	}
	if said := tabData(t, run, "tab-titles/work"); !strings.Contains(said, `"tab:8":"High water"`) {
		t.Errorf("the names are kept as %s", said)
	}
}

// A tab of a locked site or of the private window is in no list, and by no id.
func TestAScriptNeverSeesALockedTab(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	stub.closedTabs = []stubTab{{ID: "70", Window: "1", URL: "https://chase.com/card", Title: "Card"}, {ID: "71", Window: "1", URL: "https://pear.example/", Title: "Pears"}}
	agent := run.book.IssueThreadAgent("chat-1")
	before := stub.strip()
	text, failed := runScript(t, run, agent, `JSON.stringify([await browser.tabs.list(), await browser.tabs.closed(), JSON.parse(__step("tab-list", "{}"))])`)
	if failed || !strings.Contains(text, "Pears") || strings.Contains(text, "bank") || strings.Contains(text, "chase") || strings.Contains(text, "Family") {
		t.Errorf("the lists: %s", text)
	}
	for _, id := range []string{"2", "5"} {
		for _, call := range []string{`show("%s")`, `pin("%s")`, `unpin("%s")`, `sleep("%s")`, `move("%s")`, `move("3", "%s")`, `group("%s", "x")`, `ungroup("%s")`, `name("%s", "x")`, `split("3", "%s")`, `close("%s")`} {
			if text, failed := runScript(t, run, agent, `await browser.tabs.`+fmt.Sprintf(call, id)); !failed || !strings.Contains(text, "no tab") {
				t.Errorf("%s: %s", fmt.Sprintf(call, id), text)
			}
		}
	}
	for call, says := range map[string]string{`reopen("c70")`: "no closed tab", `open("https://chase.com/")`: "is locked", `open("javascript:alert(1)")`: "is no web address"} {
		if text, failed := runScript(t, run, agent, `await browser.tabs.`+call); !failed || !strings.Contains(text, says) {
			t.Errorf("%s: %s", call, text)
		}
	}
	if stub.strip() != before || stub.saw("browser.open") {
		t.Errorf("the tabs changed: %s", stub.strip())
	}
}

// An agent needs to know which profile a tab is in: one that names none, or one there is not here (#1612), is
// in no list, and no call reaches it. The person's own go on.
func TestAnAgentNeedsToKnowWhichProfileATabIsIn(t *testing.T) {
	t.Parallel()
	for name, profile := range map[string]string{"names none": "", "names one of an older browser": "personal"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tabsOfAProfileNotKnown(t, profile)
		})
	}
}

func tabsOfAProfileNotKnown(t *testing.T, profile string) {
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	agent, before := run.book.IssueThreadAgent("chat-1"), stub.strip()
	// It worked in one of them while its profile was known.
	if text, failed := runScript(t, run, agent, `await attach("4")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	stub.unnamedTabs = profile == ""
	for i := range stub.opened {
		stub.opened[i].Profile = profile
	}
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, `JSON.stringify([await browser.tabs.list(), await tabs()])`); failed || strings.Contains(text, "Rye") || strings.Contains(text, "Mail") {
		t.Errorf("the list: %s", text)
	}
	for _, call := range []string{`show("4")`, `pin("4")`, `sleep("4")`, `move("4")`, `group("4", "x")`, `name("4", "x")`, `close("4")`} {
		if text, failed := runScript(t, run, agent, `await browser.tabs.`+call); !failed || !strings.Contains(text, "no tab") {
			t.Errorf("%s: %s", call, text)
		}
	}
	for _, call := range []string{`page.snapshot()`, `page.goto("https://x.example/")`, `page.locator("a").click()`, `page.close()`} {
		if text, failed := runScript(t, run, agent, `await `+call); !failed || !strings.Contains(text, "not known now. Ask again later.") {
			t.Errorf("%s: %s", call, text)
		}
	}
	if stub.strip() != before || stub.saw("browser.snapshot") || stub.saw("browser.navigate") || stub.saw("browser.act") {
		t.Errorf("the browser was asked: %v", stub.calls)
	}
	if got, rerr := browserCall(t, run, run.Person, "browser.tabs", `{}`); rerr != "" || !strings.Contains(got, "Rye bread") {
		t.Errorf("the person's list: %s %s", got, rerr)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.close", `{"tabs":["4"]}`); rerr != "" {
		t.Errorf("the person closes it: %s", rerr)
	}
}

// A group that holds only tabs an agent may not know of is not told of.
func TestAScriptSeesNoGroupOfLockedTabs(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	if _, rerr := browserCall(t, run, run.Person, "data.set", `{"plugin":"browser","key":"tab-groups/work","value":{"seq":1,"groups":[{"id":"tg1","name":"Money","color":0,"open":true,"tabs":["2"]}],"anchors":{}}}`); rerr != "" {
		t.Fatal(rerr)
	}
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, agent, `JSON.stringify([await browser.tabs.groups(), await browser.tabs.list()])`); failed || strings.Contains(text, "Money") {
		t.Errorf("the groups: %s", text)
	}
	if text, failed := runScript(t, run, agent, `await browser.tabs.renameGroup("tg1", "x")`); !failed || !strings.Contains(text, "no group") {
		t.Errorf("it is renamed: %s", text)
	}
}

// With the private window in front a script works in the person's own tabs as before, in words that say nothing of that
// window. What is read then: TestEveryReadIsTheSameWhateverWindowIsInFront.
func TestAScriptWorksThePersonsTabsWithThePrivateWindowInFront(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	stub.closedTabs = []stubTab{{ID: "71", Window: "1", URL: "https://pear.example/", Title: "Pears"}}
	agent := run.book.IssueThreadAgent("chat-1")
	stub.show("private")
	for _, call := range []string{`show("3")`, `split("3", "4")`, `unsplit()`, `reopen("c71")`} {
		if text, failed := runScript(t, run, agent, `JSON.stringify(await browser.tabs.`+call+`)`); failed || strings.Contains(text, "Family") || strings.Contains(text, "rivate") {
			t.Errorf("%s: %s", call, text)
		}
	}
	if !strings.Contains(stub.strip(), "Pears") || !stub.saw(`"tab":"3"`) {
		t.Errorf("the browser was told: %v, and has %s", stub.calls, stub.strip())
	}
}

// Closing the person's own tabs asks, by whichever call; what they read is what goes.
func TestAScriptClosesThePersonsTabsOnlyWhenTheySaySo(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	agent := run.book.IssueThreadAgent("chat-1")
	const who, two = "chat:chat-1", `await browser.tabs.close(["3", "4"])`
	before := stub.strip()

	done := asking(t, run, agent, two)
	if step := answerAsk(t, run, who, "takeOver"); !strings.Contains(step, "close 2 tabs: “Lemon tart”, “Rye bread”") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || stub.strip() != before {
		t.Errorf("a refused close: %s", text)
	}

	done = asking(t, run, agent, `await attach("8"); await page.close()`)
	if step := answerAsk(t, run, who, "takeOver"); !strings.Contains(step, "close the tab “Tides”") {
		t.Errorf("page.close() on a tab of theirs asks %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || stub.strip() != before {
		t.Errorf("page.close() refused: %s", text)
	}

	done = asking(t, run, agent, two)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); strings.Contains(said, "gate") {
			break
		}
	}
	stub.mu.Lock()
	stub.opened[3].URL = "https://food.example/half-written"
	stub.mu.Unlock()
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "went to another page") || stub.strip() != before {
		t.Errorf("a tab that went elsewhere meanwhile: %s", text)
	}

	done = asking(t, run, agent, two)
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "Closed 2 tabs") || stub.strip() != "Mail*,My bank,Family letter,Song,Tides" {
		t.Errorf("an approved close: %s, %s", text, stub.strip())
	}
	if rerr := undo(t, run, who); rerr != "" || stub.strip() != before {
		t.Errorf("after the undo: %q, %s", rerr, stub.strip())
	}
}

// One Undo for the pins, places, groups and names too; a tab the person put in the group since stays in it.
func TestOneUndoTakesBackTabs(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	before := stub.strip()
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `
		await browser.tabs.pin("8"); await browser.tabs.move("6", "3"); await browser.tabs.group(["3", "4"], "Recipes");
		await browser.tabs.name("4", "Bread"); await browser.tabs.open(["https://a.example/", "https://b.example/"])`); failed {
		t.Fatal(text)
	}
	groups := tabData(t, run, "tab-groups/work")
	if !strings.Contains(groups, `"tabs":["3","4"]`) {
		t.Fatalf("the groups are kept as %s", groups)
	}
	if _, rerr := browserCall(t, run, run.Person, "data.set", `{"plugin":"browser","key":"tab-groups/work","value":{"seq":1,"groups":[{"id":"tg1","name":"Recipes","color":0,"open":true,"tabs":["3","4","6"]}],"anchors":{}}}`); rerr != "" {
		t.Fatal(rerr)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" {
		t.Fatal(rerr)
	}
	if stub.strip() != before {
		t.Errorf("after the undo: %s", stub.strip())
	}
	if said := tabData(t, run, "tab-groups/work"); !strings.Contains(said, `"tabs":["6"]`) {
		t.Errorf("the groups after: %s", said)
	}
	if said := tabData(t, run, "tab-titles/work"); strings.Contains(said, "Bread") {
		t.Errorf("the names after: %s", said)
	}
}

// A tab the person took over waits for them.
func TestAScriptWaitsForATabThePersonTook(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"4","action":"takeOver"}`); rerr != "" {
		t.Fatal(rerr)
	}
	done := asking(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.tabs.pin("4")`)
	select {
	case text := <-done:
		t.Fatalf("it did not wait: %s", text)
	case <-time.After(300 * time.Millisecond):
	}
	if stub.saw("browser.pin") {
		t.Fatal("the browser was told")
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"4","action":"handBack"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if text := <-done; !strings.Contains(text, "Pinned 1 tab") {
		t.Errorf("after the hand back: %s", text)
	}
}

// An Undo goes on when the private window comes to the front meanwhile, and a split ends in the window it was made in.
func TestAnUndoOfTabsStaysInThePersonsWindow(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	stub.closedTabs = []stubTab{{ID: "71", Window: "1", Index: 7, URL: "https://pear.example/", Title: "Pears"}}
	before := stub.strip()
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `
		await browser.tabs.split("3", "4"); await browser.tabs.pin("8"); await browser.tabs.reopen("c71")`); failed {
		t.Fatal(text)
	}
	if !strings.Contains(stub.strip(), "Pears") {
		t.Fatalf("nothing was reopened: %s", stub.strip())
	}
	stub.mu.Lock()
	stub.before = func(method string) {
		if method == "browser.close" {
			stub.shownProfile = "private"
		}
	}
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.strip() != before || !stub.saw(`browser.split {"tabs":[],"window":"1"}`) {
		t.Errorf("%q, %s, %v", rerr, stub.strip(), stub.calls)
	}
}

// A tab the person closed since is no reason to stop; a browser that does not answer is, and nothing is lost by it.
func TestAnUndoOfTabsGoesOnPastAClosedTab(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `
		await browser.tabs.split("3", "4"); await browser.tabs.pin("4"); await browser.tabs.pin("8")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	stub.opened = slices.DeleteFunc(stub.opened, func(tab stubTab) bool { return tab.ID == "8" })
	split := false
	stub.silent = func(method string) bool {
		split = split || method == "browser.split"
		return split
	}
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-1"); !strings.Contains(rerr, "did not answer") || stub.strip() != "Mail*,My bank,Lemon tart,Rye bread,Family letter,Song" {
		t.Errorf("past the closed tab, up to where the browser did not answer: %q, %s", rerr, stub.strip())
	}
	stub.mu.Lock()
	stub.silent, stub.calls = nil, nil
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || !stub.saw("browser.split") {
		t.Errorf("the split view, by the next press: %q", rerr)
	}
}

// Another agent's tab is not the person's own: it is in no list, and by no id.
func TestAScriptSeesNoOtherAgentsTab(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-2"), `await open("https://theirs.example/")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	theirs := stub.opened[slices.IndexFunc(stub.opened, func(tab stubTab) bool { return strings.Contains(tab.URL, "theirs") })].ID
	stub.mu.Unlock()
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, agent, `JSON.stringify(await browser.tabs.list())`); failed || !strings.Contains(text, "Tides") || strings.Contains(text, "theirs") {
		t.Errorf("the list: %s", text)
	}
	for _, call := range []string{"pin", "close", "sleep"} {
		if text, failed := runScript(t, run, agent, fmt.Sprintf(`await browser.tabs.%s(%q)`, call, theirs)); !failed || !strings.Contains(text, "no tab") {
			t.Errorf("%s: %s", call, text)
		}
	}
}

func (s *stubShell) change(id string, how func(tab *stubTab)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	how(&s.opened[slices.IndexFunc(s.opened, func(tab stubTab) bool { return tab.ID == id })])
}

// What the person did in a tab while a script waited for it is judged before anything is done to it.
func TestATabIsJudgedAgainAfterTheWaitForIt(t *testing.T) {
	t.Parallel()
	for _, one := range []struct{ does, script, goes, says, not string }{
		{"close, on another page", `await browser.tabs.close(["3", "4"])`, "https://food.example/half-written", "closed 1 of 2", "Rye bread"},
		{"close, on a locked site", `await browser.tabs.close(["3", "4"])`, "https://chase.com/card", "closed 1 of 2", "Rye bread"},
		{"pin", `await browser.tabs.pin("4")`, "https://chase.com/card", "no tab", "browser.pin"},
		{"unpin", `await browser.tabs.unpin("1")`, "https://chase.com/card", "no tab", "browser.unpin"},
		{"sleep", `await browser.tabs.sleep("4")`, "https://chase.com/card", "no tab", "browser.freeze"},
		{"move", `await browser.tabs.move("4")`, "https://chase.com/card", "no tab", "browser.move"},
		{"split", `await browser.tabs.split("3", "4")`, "https://chase.com/card", "no tab", "browser.split"},
		{"split, the first of the two", `await browser.tabs.split("3", "4")`, "https://chase.com/card", "no tab", "browser.split"},
	} {
		t.Run(one.does, func(t *testing.T) {
			t.Parallel()
			run, stub := startBrowserPackageStub(t)
			stub.personTabs()
			held := "4"
			if one.does == "unpin" {
				held = "1"
			}
			control := func(action string) {
				t.Helper()
				if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", fmt.Sprintf(`{"tab":%q,"action":%q}`, held, action)); rerr != "" {
					t.Fatal(rerr)
				}
			}
			control("takeOver")
			read := stub.count("browser.tabs")
			done := asking(t, run, run.book.IssueThreadAgent("chat-1"), one.script)
			closes := strings.HasPrefix(one.does, "close")
			if closes {
				answerAsk(t, run, "chat:chat-1", "approve")
			}
			// It waits once it has read the tabs, and closed the one before.
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if closes && !strings.Contains(stub.strip(), "Lemon tart") || !closes && stub.count("browser.tabs") > read {
					break
				}
			}
			time.Sleep(200 * time.Millisecond)
			went := held
			if strings.HasSuffix(one.does, "the first of the two") {
				went = "3"
			}
			stub.change(went, func(tab *stubTab) { tab.URL = one.goes })
			control("handBack")
			text := <-done
			if !strings.Contains(text, one.says) {
				t.Errorf("after the wait: %s", text)
			}
			if closes && !strings.Contains(stub.strip(), one.not) || !closes && stub.saw(one.not) {
				t.Errorf("it was done: %s, %v", stub.strip(), stub.calls)
			}
		})
	}
}

// A page the person went on in is theirs: an Undo closes only the ones they left as they came.
func TestAnUndoKeepsAnOpenedTabThePersonWentOnIn(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	stub.closedTabs = []stubTab{{ID: "70", Window: "1", Index: 7, URL: "https://pear.example/", Title: "Pears", CanGoBack: true}, {ID: "71", Window: "1", Index: 8, URL: "https://plum.example/", Title: "Plums", CanGoBack: true}}
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `
		await browser.tabs.reopen("c70"); await browser.tabs.reopen("c71"); await browser.tabs.open(["https://a.example/", "https://b.example/"])`); failed {
		t.Fatal(text)
	}
	stub.change("971", func(tab *stubTab) { tab.URL, tab.Title = "https://plum.example/jam", "Jam" })
	stub.mu.Lock()
	for i := range stub.opened {
		if strings.Contains(stub.opened[i].URL, "b.example") {
			stub.opened[i].CanGoBack, stub.opened[i].Title = true, "Written in"
		}
	}
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.strip() != "Mail*,My bank,Lemon tart,Rye bread,Family letter,Song,Tides,Jam,Written in" {
		t.Errorf("after the undo: %q, %s", rerr, stub.strip())
	}
}

// A tab that was put in a group, closed and brought back is out of the group again.
func TestAnUndoFindsAReopenedTabInItsGroup(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-2"), `await browser.tabs.group(["3", "4"], "Recipes")`); failed {
		t.Fatal(text)
	}
	done := asking(t, run, agent, `await browser.tabs.ungroup("4"); await browser.tabs.close("4")`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Closed 1 tab") && !strings.Contains(text, "closed 1 tab") {
		t.Fatal(text)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" {
		t.Fatal(rerr)
	}
	if said := tabData(t, run, "tab-groups/work"); !strings.Contains(said, `"tabs":["3","94"]`) {
		t.Errorf("the group after: %s", said)
	}
}

// What an agent worked in and closed is no closed tab of the person's, whoever closed it.
func TestAScriptSeesNoClosedTabOfAnAgent(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	stub.closedTabs = []stubTab{{ID: "71", Window: "1", URL: "https://pear.example/", Title: "Pears"}}
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-2"), `await open("https://theirs.example/one"); await page.close(); await open("https://theirs.example/two")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	two := &stub.opened[slices.IndexFunc(stub.opened, func(tab stubTab) bool { return strings.Contains(tab.URL, "two") })]
	two.URL = "https://theirs.example/three"
	id := two.ID
	stub.mu.Unlock()
	if _, rerr := browserCall(t, run, run.Person, "browser.close", fmt.Sprintf(`{"tabs":[%q]}`, id)); rerr != "" {
		t.Fatal(rerr)
	}
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `JSON.stringify(await browser.tabs.closed())`); failed || !strings.Contains(text, "Pears") || strings.Contains(text, "theirs") {
		t.Errorf("the closed tabs: %s", text)
	}
}
