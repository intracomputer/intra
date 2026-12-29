package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// knownTabs is a window with one page of every kind; only the first is an agent's to know of.
func (s *stubShell) knownTabs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.livesTabs = true
	s.opened = []stubTab{
		{ID: "10", Window: "1", URL: "https://open.example/", Title: "Words of open", Active: true},
		{ID: "11", Window: "1", URL: "https://www.chase.com/a?find=hidden", Title: "Words of locked"},
		{ID: "12", Window: "1", URL: "file:///hidden/letter.html", Title: "Words of file"},
		{ID: "13", Window: "1", URL: "chrome://settings/hidden", Title: "Words of own"},
		{ID: "14", Window: "2", URL: "https://private.example/hidden", Title: "Words of private", Profile: "private"},
	}
	s.placeTabs()
	s.closedTabs = []stubTab{
		{ID: "70", URL: "https://pear.example/", Title: "Words of closed"},
		{ID: "71", URL: "https://chase.com/hidden", Title: "Words of locked"},
		{ID: "72", URL: "file:///hidden/old.html", Title: "Words of file"},
		{ID: "73", URL: "chrome://history/hidden", Title: "Words of own"},
	}
	s.matches = []map[string]any{}
	for _, tab := range s.opened[:4] {
		s.matches = append(s.matches, map[string]any{"kind": "tab", "title": tab.Title, "url": tab.URL})
	}
}

// tellsOfHidden is the first word of a page an agent may not read in what it was told, "" for none.
func tellsOfHidden(text string) string {
	for _, word := range []string{"hidden", "chase", "private.example", "chrome://", "file:", "of locked", "of file", "of own", "of private"} {
		if strings.Contains(text, word) {
			return word
		}
	}
	return ""
}

// Whoever is not the person knows of a tab only when they may read its page, whichever way they ask; the person knows of all.
func TestTabsAreKnownToThoseWhoMayReadThem(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserCodeStub(t)
	stub.knownTabs()
	stub.popUp(`{"id":"20","window":"3","index":0,"url":"https://open.example/more","title":"Words of a popup","active":true,"opener":"10"}`,
		`{"id":"21","window":"3","index":0,"url":"https://chase.com/hidden","title":"Words of locked","active":true,"opener":"10"}`)
	agent := run.book.IssueThreadAgent("chat-1")
	reads := Manifest{Plugin: "reads-tabs", Permissions: []string{"browser.read", "browser.control", "code.prefill"}}
	if err := run.book.Declare(reads); err != nil {
		t.Fatal(err)
	}
	if err := run.book.Grant(reads.Plugin, reads.Permissions...); err != nil {
		t.Fatal(err)
	}
	plugin, err := run.book.Issue(reads.Plugin)
	if err != nil {
		t.Fatal(err)
	}

	for script, says := range map[string]string{
		`JSON.stringify(await tabs())`:                                               "Words of open",
		`JSON.stringify(await tabs()) + 1`:                                           "Words of a popup",
		`__step("tabs", "{}")`:                                                       "Words of open",
		`__step("listed", "{}")`:                                                     "Words of open",
		`JSON.stringify(await browser.tabs.list())`:                                  "Words of open",
		`JSON.stringify(await browser.tabs.closed())`:                                "Words of closed",
		`let why = ""; try { await attach("99") } catch (e) { why = e.message } why`: "Words of open",
		`let why = ""; try { await attach() } catch (e) { why = e.message } why`:     "Words of open",
		`await attach("10"); JSON.stringify(await page.snapshot())`:                  "heading",
	} {
		text, _ := runScript(t, run, agent, script)
		if word := tellsOfHidden(text); word != "" || !strings.Contains(text, says) {
			t.Errorf("a script's %s tells of %q: %s", script, word, text)
		}
	}
	for _, id := range []string{"11", "12", "13", "14", "21"} {
		for _, script := range []string{`await attach("%s")`, `await browser.tabs.show("%s")`, `__step("snapshot", '{"tab":"%s"}')`, `__step("navigate", '{"tab":"%s","kind":"reload"}')`, `__step("act", '{"tab":"%s","kind":"click","ref":"n2"}')`} {
			script = fmt.Sprintf(script, id)
			if text, failed := runScript(t, run, agent, script); !failed || tellsOfHidden(text) != "" {
				t.Errorf("a script's %s: failed %v: %s", script, failed, text)
			}
		}
	}

	asks := []struct{ route, params, says string }{
		{"browser.tabs", `{}`, "Words of open"},
		{"browser.omnibox", `{"query":""}`, "Words of open"},
		{"browser.omnibox", `{"query":"words"}`, "Words of open"},
		{"browser.autocomplete", `{"query":"words"}`, "Words of open"},
		{"browser.closed-tabs", `{}`, "Words of closed"},
		{"browser.activate", `{"tab":"10"}`, "Words of open"},
		{"browser.pin", `{"tabs":["10"]}`, "Words of open"},
	}
	for _, id := range []string{"11", "12", "13"} {
		asks = append(asks, []struct{ route, params, says string }{
			{"browser.activate", `{"tab":"` + id + `"}`, `"id":"` + id + `"`},
			{"browser.pin", `{"tabs":["` + id + `"]}`, ""},
			{"browser.ask", `{"tab":"` + id + `"}`, "no tab"},
			{"browser.snapshot", `{"tab":"` + id + `"}`, "-32003"},
		}...)
	}
	for _, one := range asks {
		got, rerr := browserCall(t, run, plugin, one.route, one.params)
		if word := tellsOfHidden(got + rerr); word != "" || !strings.Contains(got+rerr, one.says) {
			t.Errorf("a plug-in's %s %s tells of %q: %s %s", one.route, one.params, word, got, rerr)
		}
	}

	for route, words := range map[string][]string{
		"browser.tabs":         {"of open", "of locked", "of file", "of own", "of private", "?find=hidden", "file:///hidden/letter.html"},
		"browser.closed-tabs":  {"of closed", "of locked", "of file", "of own"},
		"browser.autocomplete": {"of open", "of locked", "of file", "of own"},
		"browser.omnibox":      {"of open", "of locked", "of file", "of own"},
	} {
		got, rerr := browserCall(t, run, run.Person, route, `{"query":"words","private":true}`)
		for _, word := range words {
			if !strings.Contains(got, word) {
				t.Errorf("the person's %s has no %q: %s %s", route, word, got, rerr)
			}
		}
	}
	for _, id := range []string{"11", "12", "13"} {
		if got, rerr := browserCall(t, run, run.Person, "browser.ask", `{"tab":"`+id+`"}`); !strings.Contains(got, "Words of") {
			t.Errorf("the person asks about tab %s: %s %s", id, got, rerr)
		}
	}
}

// A tab is in the list for as long as it is at a page that may be read, an agent's own too.
func TestATabLeavesTheListWithItsPage(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.knownTabs()
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, agent, `await open("https://mine.example/")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	mine := stub.opened[len(stub.opened)-1].ID
	stub.mu.Unlock()
	lists := func() string {
		text, failed := runScript(t, run, agent, `(await tabs()).map((one) => one.id + (one.yours ? "*" : "")).join()`)
		if failed {
			t.Fatal(text)
		}
		return strings.Split(text, "\n")[1]
	}
	moves := func(id, url string) { stub.change(id, func(tab *stubTab) { tab.URL = url }) }
	if got := lists(); !strings.Contains(got, "10,"+mine+"*") {
		t.Fatalf("the list: %q", got)
	}
	for _, away := range []string{"https://www.chase.com/hidden", "file:///hidden/a.html", "chrome://settings/hidden"} {
		moves(mine, away)
		if got := lists(); !strings.Contains(got, "10") || strings.Contains(got, mine) {
			t.Errorf("its own tab at %s: %q", away, got)
		}
		text, failed := runScript(t, run, agent, `await page.snapshot()`)
		if !failed || tellsOfHidden(text) != "" {
			t.Errorf("a step in it at %s: failed %v: %s", away, failed, text)
		}
		if text, _ := runScript(t, run, agent, `__step("navigate", '{"tab":"`+mine+`","kind":"url","url":"https://mine.example/"}')`); tellsOfHidden(text) != "" {
			t.Errorf("going on from %s: %s", away, text)
		}
		moves(mine, "https://mine.example/")
		moves("10", away)
		if got := lists(); strings.Contains(got, "10") && !strings.Contains(mine, "10") || !strings.Contains(got, mine+"*") {
			t.Errorf("the person's tab at %s: %q", away, got)
		}
		moves("10", "https://open.example/")
	}
	if got := lists(); !strings.Contains(got, "10,"+mine+"*") {
		t.Errorf("back again: %q", got)
	}
}

// Who follows the tabs is told that one is gone when it went to a page they may not read, and hears nothing more of it there.
func TestAFollowerHearsOfKnownTabsAlone(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	tab := func(id, url, profile string) string {
		return fmt.Sprintf(`{"id":%q,"window":"1","index":0,"url":%q,"title":"Words at %s","profile":%q}`, id, url, url, profile)
	}
	seq := 0
	event := func(name, key, value string) string {
		seq++
		return fmt.Sprintf(`%s {"sequence":%d,%q:%s}`, name, seq, key, value)
	}
	bank, popup := "https://chase.com/hidden", tab("20", "https://open.example/p", "work")
	events := []string{
		`snapshot {"sequence":0,"contract":"0.1.0","tabs":[` + strings.Join([]string{tab("1", "https://open.example/1", "work"), tab("2", bank, "work"), tab("3", "file:///hidden/a", "work"), tab("4", "chrome://settings/hidden", "work"), tab("5", "https://private.example/hidden", "private")}, ",") + `],"popups":[` + popup + `]}`,
		event("tab.updated", "tab", tab("2", bank+"/more", "work")),
		event("tab.updated", "tab", tab("3", "file:///hidden/b", "work")),
		event("tab.updated", "tab", tab("1", bank, "work")),
		event("tab.updated", "tab", tab("1", bank+"/again", "work")),
		event("popup.updated", "popup", tab("20", bank, "work")),
		event("tab.updated", "tab", tab("1", "https://open.example/back", "work")),
		event("tab.removed", "tab", `"2"`),
		event("tab.updated", "tab", tab("6", "https://open.example/last", "work")),
	}
	stub.mu.Lock()
	stub.tabEvents = events
	stub.mu.Unlock()
	hears := func(token, params string) (told []string, whole string) {
		next := follows(t, run, token, "browser.tabs", params)
		for !strings.Contains(whole, "/last") {
			line := next()
			var said struct {
				Params struct {
					Event string
					Data  struct {
						Tab, Popup json.RawMessage
						Tabs       []stubTab
					}
				}
			}
			if line == "" || json.Unmarshal([]byte(line), &said) != nil {
				t.Fatalf("the watch ended after %q: %s", told, line)
			}
			whole += line
			one := said.Params.Event
			for _, tab := range said.Params.Data.Tabs {
				one += " " + tab.ID
			}
			for _, raw := range []json.RawMessage{said.Params.Data.Tab, said.Params.Data.Popup} {
				var row stubTab
				if json.Unmarshal(raw, &row.ID) == nil || json.Unmarshal(raw, &row) == nil {
					one += " " + row.ID
				}
			}
			told = append(told, strings.TrimSpace(one))
		}
		return told, whole
	}
	want := []string{"snapshot 1", "tab.removed 1", "popup.removed 20", "tab.updated 1", "tab.updated 6"}
	if told, whole := hears(otherBrowserPluginToken(t, run), `{"watch":true}`); !slices.Equal(told, want) || tellsOfHidden(whole) != "" {
		t.Errorf("a plug-in was told %q, want %q: %s", told, want, whole)
	}
	if told, whole := hears(run.Person, `{"watch":true,"private":true}`); len(told) != len(events) || !strings.Contains(whole, "chase.com/hidden/again") || !strings.Contains(told[0], "1 2 3 4 5") {
		t.Errorf("the person was told %q", told)
	}
}

// What a site asks for is told to whoever is not the person without the site; the person reads both.
func TestAPromptIsToldWithoutItsSite(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent, plugin := run.book.IssueBrowserAgent(), otherBrowserPluginToken(t, run)
	if _, rerr := browserCall(t, run, agent, "browser.act", `{"tab":"7","kind":"click","ref":"n2"}`); rerr != "" {
		t.Fatal(rerr)
	}
	stub.moveTab("https://www.chase.com/hidden")
	stub.mu.Lock()
	stub.tabPrompt = "camera"
	stub.mu.Unlock()
	next := follows(t, run, run.Person, "browser.agent-activity", `{"watch":true}`)
	for line := next(); !strings.Contains(line, "the camera on www.chase.com"); line = next() {
		if line == "" {
			t.Fatal("the person hears of no camera")
		}
	}
	if got, rerr := browserCall(t, run, plugin, "browser.agent-activity", `{}`); !strings.Contains(got, `"the camera"`) || tellsOfHidden(got) != "" {
		t.Errorf("a plug-in was told %s %s", got, rerr)
	}
}
