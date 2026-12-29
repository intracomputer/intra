package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func extras(t *testing.T) (*Running, *stubShell) {
	run, stub := startBrowserPackageStub(t)
	stub.personTabs()
	stub.visits()
	stub.mu.Lock()
	now := time.Now().UnixMilli()
	for i := range stub.visited {
		stub.visited[i].VisitedAtMs += now - 10_000
	}
	stub.extensions = []string{`{"id":"id-Reader","name":"Reader","icon":"","pinned":true,"hasPopup":true}`, `{"id":"id-Colours","name":"Colours","icon":"","pinned":true,"hasPopup":true}`}
	stub.mu.Unlock()
	return run, stub
}

func newTabSites(t *testing.T, run *Running) string {
	t.Helper()
	said, rerr := browserCall(t, run, run.Person, "browser.top-sites", `{"limit":12}`)
	if rerr != "" {
		t.Fatal(rerr)
	}
	return said
}

func browserSettings(t *testing.T, run *Running) string {
	t.Helper()
	said, rerr := browserCall(t, run, run.Person, "browser.settings", `{}`)
	if rerr != "" {
		t.Fatal(rerr)
	}
	return said
}

// The most visited sites come from the person's history: none is told, and none taken off, before their yes.
func TestAScriptKeepsNewTabsSites(t *testing.T) {
	t.Parallel()
	run, _ := extras(t)
	agent := run.book.IssueThreadAgent("chat-1")
	before := newTabSites(t, run)
	for _, call := range []string{`list()`, `remove("https://food.example/")`, `remove("https://nothing.example/")`} {
		done := asking(t, run, agent, `JSON.stringify(await browser.sites.`+call+`)`)
		if step := answerAsk(t, run, "chat:chat-1", "takeOver"); !strings.Contains(step, "see your history and downloads") {
			t.Errorf("%s asks %s", call, step)
		}
		if text := <-done; !strings.Contains(text, "the person said no") || strings.Contains(text, "Tides") || newTabSites(t, run) != before {
			t.Errorf("%s after a no: %s", call, text)
		}
	}
	done := asking(t, run, agent, `JSON.stringify(await browser.sites.list())`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "https://food.example/") || !strings.Contains(text, "https://sea.example/") || strings.Contains(text, "chase") || !strings.Contains(text, "Looked at the sites on New Tab") {
		t.Errorf("the sites: %s", text)
	}
	text, failed := runScript(t, run, agent, `
		await browser.sites.add([{ title: "Pears", url: "pear.example" }, "https://food.example.org/"]);
		await browser.sites.remove("https://sea.example/")`)
	if failed || !strings.Contains(text, "Put 2 sites on New Tab, took sea.example off New Tab") {
		t.Errorf("a change: %s", text)
	}
	if now := newTabSites(t, run); !strings.Contains(now, `"title":"Pears"`) || !strings.Contains(now, `"host":"food.example.org"`) || strings.Contains(now, "sea.example") {
		t.Errorf("the row: %s", now)
	}
	// What the person did since stays: they put the tides back themselves, and an undo takes back the rest.
	if _, rerr := browserCall(t, run, run.Person, "browser.top-sites-add", `{"url":"https://sea.example/","title":"High water"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" {
		t.Fatal(rerr)
	}
	if now := newTabSites(t, run); strings.Contains(now, "Pears") || strings.Contains(now, "food.example.org") || !strings.Contains(now, "High water") {
		t.Errorf("after the undo: %s", now)
	}
	if _, failed := runScript(t, run, agent, `await browser.sites.remove("https://food.example/")`); failed || strings.Contains(newTabSites(t, run), "food.example") {
		t.Errorf("a visited one stays: %s", newTabSites(t, run))
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || !strings.Contains(newTabSites(t, run), "food.example") {
		t.Errorf("after the undo of a visited one: %q", rerr)
	}
}

// A locked site is not told of, not put there and not taken off.
func TestAScriptLeavesALockedSiteOnNewTab(t *testing.T) {
	t.Parallel()
	run, _ := extras(t)
	if _, rerr := browserCall(t, run, run.Person, "browser.top-sites-add", `{"url":"https://chase.com/","title":"My bank"}`); rerr != "" {
		t.Fatal(rerr)
	}
	before := newTabSites(t, run)
	agent := run.book.IssueThreadAgent("chat-1")
	done := asking(t, run, agent, `JSON.stringify([await browser.sites.list(), JSON.parse(__step("site-list", "{}"))])`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "food.example") || strings.Contains(text, "bank") || strings.Contains(text, "chase") {
		t.Errorf("the sites: %s", text)
	}
	for call, says := range map[string]string{`remove("https://chase.com/")`: "no site", `add("chase.com")`: "is locked", `add(["https://pear.example/", "https://www.chase.com/"])`: "is locked", `add("javascript:alert(1)")`: "no web address"} {
		if text, failed := runScript(t, run, agent, `await browser.sites.`+call); !failed || !strings.Contains(text, says) {
			t.Errorf("%s: %s", call, text)
		}
	}
	if now := newTabSites(t, run); now != before {
		t.Errorf("the row changed: %s", now)
	}
}

func TestAScriptSeesExtensionsAndSetsSettings(t *testing.T) {
	t.Parallel()
	run, stub := extras(t)
	agent := run.book.IssueThreadAgent("chat-1")
	before := browserSettings(t, run)
	for _, one := range []struct{ script, says, did string }{
		{`(await browser.extensions.list()).map((e) => e.name + e.pinned).join()`, "Readertrue,Colourstrue", "Looked at which extensions are on"},
		{`(await browser.settings.get()).suggestEnabled`, "true", "Looked at the browser's settings"},
		{`(await browser.settings.set({ addressInSidebar: true })).addressInSidebar`, "true", "Set search suggestions on and the address in the sidebar"},
	} {
		if text, failed := runScript(t, run, agent, one.script); failed || !strings.Contains(text, one.says) || !strings.Contains(text, one.did) {
			t.Errorf("%s: %s", one.script, text)
		}
	}
	if browserSettings(t, run) == before {
		t.Error("the setting was not kept")
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || browserSettings(t, run) != before {
		t.Errorf("after the undo: %q, %s", rerr, browserSettings(t, run))
	}
	// Off is no question; on again sends what they type out, so it is one, and a no leaves it off.
	if text, failed := runScript(t, run, agent, `await browser.settings.set({ suggestEnabled: false })`); failed || !strings.Contains(browserSettings(t, run), `"suggestEnabled":false`) {
		t.Errorf("suggestions off: %s", text)
	}
	const on = `await browser.settings.set({ suggestEnabled: true })`
	done := asking(t, run, agent, on)
	if step := answerAsk(t, run, "chat:chat-1", "takeOver"); !strings.Contains(step, "what you type in the address box goes to Google") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || !strings.Contains(browserSettings(t, run), `"suggestEnabled":false`) {
		t.Errorf("after a no: %s", text)
	}
	done = asking(t, run, agent, on)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Set search suggestions on") || browserSettings(t, run) != before {
		t.Errorf("after a yes: %s", text)
	}
	// These two are all there is; nor is there a step that works an extension.
	for _, script := range []string{`await browser.settings.set({ passwords: true })`, `await browser.settings.set({ suggestEnabled: false, locks: [] })`, `await browser.settings.set({})`, `__step("extension", '{"id":"id-Reader","action":"open-popup"}')`} {
		if text, failed := runScript(t, run, agent, script); !failed {
			t.Errorf("%s: %s", script, text)
		}
	}
	if stub.saw("browser.extension {") || browserSettings(t, run) != before {
		t.Errorf("something changed: %s, %v", browserSettings(t, run), stub.calls)
	}
}

// These are the person's whatever window is in front, and nothing a script reads of them says which that is.
func TestAScriptChangesThePersonsRowWithThePrivateWindowInFront(t *testing.T) {
	t.Parallel()
	run, stub := extras(t)
	agent := run.book.IssueThreadAgent("chat-1")
	done := asking(t, run, agent, `await browser.history.search()`)
	answerAsk(t, run, "chat:chat-1", "approve")
	<-done
	stub.show("private")
	for _, call := range []string{`sites.add("https://pear.example/")`, `sites.remove("https://food.example/")`, `settings.set({ suggestEnabled: false })`} {
		if text, failed := runScript(t, run, agent, `JSON.stringify(await browser.`+call+`)`); failed || strings.Contains(text, "rivate") {
			t.Errorf("%s: %s", call, text)
		}
	}
	if said := browserSettings(t, run); !strings.Contains(said, `"suggestEnabled":false`) || !strings.Contains(newTabSites(t, run), "pear") {
		t.Errorf("not everything changed: %s", said)
	}
}

// Find and picture in picture are of the page a script works in, under the guards of any act there.
func TestAScriptFindsInItsPage(t *testing.T) {
	t.Parallel()
	run, stub := extras(t)
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, agent, `await attach("3"); (await page.find("lemon")).total`); failed || !strings.Contains(text, "3") || !strings.Contains(text, "Looked for “lemon” on the page") || !stub.saw(`"text":"lemon"`) {
		t.Errorf("a find: %s", text)
	}
	if text, failed := runScript(t, run, agent, `await attach("3"); await page.pictureInPicture()`); failed || !strings.Contains(text, "ut the video in a small window") {
		t.Errorf("picture in picture: %s", text)
	}
	stub.mu.Lock()
	find := slices.IndexFunc(stub.calls, func(call string) bool { return strings.HasPrefix(call, "browser.find") })
	woke := slices.ContainsFunc(stub.calls[:find], func(call string) bool {
		return strings.HasPrefix(call, "browser.snapshot") && strings.Contains(call, `"awake":true`)
	})
	stub.mu.Unlock()
	if !woke {
		t.Error("a tab behind the others was not woken first, so it finds nothing")
	}
	finds, pips := stub.count("browser.find"), stub.count("browser.pip")
	for _, id := range []string{"2", "5"} {
		for _, step := range []string{"find", "pip"} {
			if text, failed := runScript(t, run, agent, `__step("`+step+`", '{"tab":"`+id+`","text":"a"}')`); !failed {
				t.Errorf("%s in the closed tab %s: %s", step, id, text)
			}
		}
	}
	if stub.count("browser.find") != finds || stub.count("browser.pip") != pips {
		t.Errorf("the browser was told: %v", stub.calls)
	}
	stub.mu.Lock()
	stub.showsPassword = true
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, `await attach("3"); JSON.stringify(await page.find("a"))`); !failed || !strings.Contains(text, "shows a password") || strings.Contains(text, `"total"`) {
		t.Errorf("a find beside a password in plain sight: %s", text)
	}
}

// Settings the person changed since are theirs: an Undo says there is nothing to take back and leaves them.
func TestAnUndoLeavesSettingsThePersonChanged(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.settings.set({ suggestEnabled: false })`); failed {
		t.Fatal(text)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.settings-set", `{"addressInSidebar":true}`); rerr != "" {
		t.Fatal(rerr)
	}
	theirs := browserSettings(t, run)
	if rerr := undo(t, run, "chat:chat-1"); !strings.Contains(rerr, "Nothing was undone") || browserSettings(t, run) != theirs {
		t.Errorf("after the undo: %q, %s", rerr, browserSettings(t, run))
	}
}
