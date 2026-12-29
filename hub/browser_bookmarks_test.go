package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// keep puts made-up bookmarks in the stub: two folders and the bar, one of them on a bank's site.
func (s *stubShell) keep(folders ...stubBookmarkFolder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookmarks = folders
}

func madeUpBookmarks() []stubBookmarkFolder {
	return []stubBookmarkFolder{
		{Id: "bookmarks", Title: "Bookmarks", Items: []stubBookmark{{"b1", "Lemon tart", "https://food.example/tart"}, {"b2", "My bank", "https://www.chase.com/home"}, {"b3", "Rye bread", "https://food.example/rye"}}},
		{Id: "f-read", Title: "Reading", Items: []stubBookmark{{"b4", "Tides", "https://sea.example/tides"}, {"b5", "Soup", "https://food.example/soup"}}},
		{Id: "f-money", Title: "Money", Items: []stubBookmark{{"b6", "Card", "https://chase.com/card"}}},
	}
}

func (s *stubShell) titlesIn(folder string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, f := range s.bookmarks {
		if f.Title == folder {
			for _, item := range f.Items {
				out = append(out, item.Title)
			}
		}
	}
	return strings.Join(out, ",")
}

// answerAsk waits for the question of an agent that is in no tab, and gives the person's answer.
func answerAsk(t *testing.T, run *Running, who, action string) (step string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		if !strings.Contains(said, `"tab":"`+who+`","state":"gate"`) {
			continue
		}
		if tabs, _, _ := strings.Cut(said, `"control"`); strings.Contains(tabs, who) {
			t.Errorf("a question in no tab is listed as a tab: %s", said)
		}
		if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", fmt.Sprintf(`{"tab":%q,"action":%q}`, who, action)); rerr != "" {
			t.Fatal(rerr)
		}
		return said
	}
	t.Fatalf("%s asked nothing", who)
	return ""
}

func asking(t *testing.T, run *Running, token, script string) chan string {
	done := make(chan string, 1)
	go func() {
		text, _ := runScript(t, run, token, script)
		done <- text
	}()
	return done
}

// The owner's own example: see the bookmarks, make a folder, and put some in it.
func TestAScriptKeepsThePersonsBookmarks(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	agent := run.book.IssueThreadAgent("chat-1")
	for _, one := range []struct{ does, script, says, did string }{
		{"lists them", `(await browser.bookmarks.list()).map((b) => b.title).join()`, "Lemon tart,Rye bread,Tides,Soup", "Looked at the bookmarks"},
		{"lists one folder", `(await browser.bookmarks.list("Reading")).map((b) => b.title + b.folder).join()`, "TidesReading,SoupReading", "Looked at the bookmarks"},
		{"lists the folders", `(await browser.bookmarks.folders()).map((f) => f.title + f.count).join()`, "Bookmarks2,Reading2,Money0", "Looked at the bookmarks"},
		{"searches", `(await browser.bookmarks.search("FOOD so")).map((b) => b.id).join()`, "b5", "Looked at the bookmarks"},
		{"makes a folder and moves three into it", `const made = await browser.bookmarks.addFolder("Recipes"); await browser.bookmarks.move(await browser.bookmarks.search("food"), made)`, `"moved": 3`, "Made the bookmarks folder “Recipes”, looked at the bookmarks, moved 3 bookmarks to “Recipes”"},
		{"moves one to a place", `await browser.bookmarks.move("b5", "Recipes", 0)`, `"moved": 1`, "Moved 1 bookmark to “Recipes”"},
		{"adds one", `(await browser.bookmarks.add({ title: "Pears", url: "https://food.example/pears" }, "Recipes")).title`, "Pears", "Bookmarked “Pears” in “Recipes”"},
		{"adds two to the bar", `(await browser.bookmarks.add([{ title: "A", url: "https://a.example/" }, { title: "B", url: "https://b.example/" }])).length`, "2", "Added 2 bookmarks to “Bookmarks”"},
		{"renames a folder", `await browser.bookmarks.renameFolder("Recipes", "Kitchen")`, "Kitchen", "Renamed the bookmarks folder “Recipes” to “Kitchen”"},
		{"is told what it can do", `await browser.help()`, "browser.bookmarks.move(ids, folder, index?)", ""},
	} {
		text, failed := runScript(t, run, agent, one.script)
		if failed || !strings.Contains(text, one.says) || !strings.Contains(text, one.did) {
			t.Errorf("a script %s: %s", one.does, text)
		}
	}
	if got := stub.titlesIn("Kitchen"); got != "Soup,Lemon tart,Rye bread,Pears" {
		t.Errorf("the folder holds %s", got)
	}
	if got := stub.titlesIn("Bookmarks"); got != "My bank,A,B" {
		t.Errorf("the bar holds %s", got)
	}
}

// A place an agent names is among what it sees: the locked bookmark before it is counted by the browser alone.
func TestAPlaceAmongBookmarksSkipsTheLocked(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.bookmarks.move(["b4", "b5"], "bookmarks", 1)`); failed {
		t.Fatal(text)
	}
	if got := stub.titlesIn("Bookmarks"); got != "Lemon tart,My bank,Tides,Soup,Rye bread" {
		t.Errorf("the bar holds %s", got)
	}
}

func TestAScriptDeletesABookmarkOnlyWhenThePersonSaysSo(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	agent := run.book.IssueThreadAgent("chat-1")
	const who, two = "chat:chat-1", `await browser.bookmarks.remove(["b4", "b5"])`

	done := asking(t, run, agent, two)
	if step := answerAsk(t, run, who, "takeOver"); !strings.Contains(step, "delete 2 bookmarks: “Tides”, “Soup”") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || stub.saw("bookmark-remove") {
		t.Errorf("a refused deletion: %s", text)
	}
	// Nothing is left waiting for a hand back.
	if said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); strings.Contains(said, "state") {
		t.Errorf("after a no: %s", said)
	}

	// What the person said yes to is what goes: one that changed by then stays.
	done = asking(t, run, agent, two)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); strings.Contains(said, "gate") {
			break
		}
	}
	changed := madeUpBookmarks()
	changed[1].Items[0].Title = "Tide tables"
	stub.keep(changed...)
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "changed while the person was asked") || stub.saw("bookmark-remove") {
		t.Errorf("a bookmark that changed meanwhile: %s", text)
	}

	done = asking(t, run, agent, two)
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "Deleted 2 bookmarks") || stub.titlesIn("Reading") != "" {
		t.Errorf("an approved deletion: %s; left %s", text, stub.titlesIn("Reading"))
	}
}

// A page chose the title that stands in the question: it can hide nothing there, nor end its own quote.
func TestATitleInTheQuestionReadsAsItIs(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(stubBookmarkFolder{Id: "bookmarks", Title: "Bookmarks", Items: []stubBookmark{
		{"b1", "Cake\u201d, \u201cPie\u202e\u200b", "https://food.example/cake"},
		{"b2", "\u200b\u2066\u2069", "https://blank.example/"},
		{"b3", "Two\u2019\u2019 marks", "https://food.example/two"},
	}})
	done := asking(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.bookmarks.remove(["b1", "b2", "b3"])`)
	if step := answerAsk(t, run, "chat:chat-1", "approve"); !strings.Contains(step, "delete 3 bookmarks: “Cake', 'Pie”, “https://blank.example/”, “Two’ marks”") {
		t.Errorf("the person reads %+q", step)
	}
	if text := <-done; !strings.Contains(text, "Deleted 3 bookmarks") || stub.titlesIn("Bookmarks") != "" {
		t.Errorf("they are deleted all the same: %s", text)
	}
}

// folderInFolder is Reading with a folder in it, which has one of its own.
func folderInFolder() []stubBookmarkFolder {
	return append(madeUpBookmarks(),
		stubBookmarkFolder{Id: "f-sea", Title: "Sea", Parent: "f-read", Items: []stubBookmark{{"b7", "Whales", "https://sea.example/whales"}}},
		stubBookmarkFolder{Id: "f-deep", Title: "Deep", Parent: "f-sea", Items: []stubBookmark{{"b8", "Squid", "https://sea.example/squid"}}})
}

func TestAScriptDeletesAFolderOnlyWhenThePersonSaysSo(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(folderInFolder()...)
	before := stub.bookmarksJSON()
	agent := run.book.IssueThreadAgent("chat-1")
	const who, one = "chat:chat-1", `await browser.bookmarks.removeFolder("Reading")`

	done := asking(t, run, agent, one)
	if step := answerAsk(t, run, who, "takeOver"); !strings.Contains(step, "delete the bookmarks folder “Reading” with 2 folders and 4 bookmarks: “Tides”, “Soup”, “Whales” and 1 more") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || stub.saw("folder-remove") {
		t.Errorf("a refused deletion: %s", text)
	}

	// Something put in the innermost one while the person reads the question: nothing goes.
	done = asking(t, run, agent, one)
	until(t, "the question", func() bool {
		said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
		return strings.Contains(said, "gate")
	})
	changed := folderInFolder()
	changed[4].Items = append(changed[4].Items, stubBookmark{"b9", "New", "https://sea.example/new"})
	stub.keep(changed...)
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "changed while the person was asked") || stub.saw("folder-remove") {
		t.Errorf("a folder that changed meanwhile: %s", text)
	}

	stub.keep(folderInFolder()...)
	done = asking(t, run, agent, one)
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "Deleted the bookmarks folder “Reading” with 4 bookmarks") || stub.kept() != "Bookmarks: Lemon tart,My bank,Rye bread; Money: Card" {
		t.Errorf("an approved deletion: %s; left %s", text, stub.kept())
	}

	if rerr := undo(t, run, who); rerr != "" {
		t.Fatal(rerr)
	}
	// All has a new id but the place, the names and what is in what are the same.
	shape := func(raw string) string {
		var got struct{ Folders []stubBookmarkFolder }
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		called := map[string]string{}
		for _, f := range got.Folders {
			called[f.Id] = f.Title
		}
		out := []string{}
		for _, f := range got.Folders {
			line := called[f.Parent] + "/" + f.Title + ":"
			for _, item := range f.Items {
				line += item.Title + " " + item.Url + ","
			}
			out = append(out, line)
		}
		return strings.Join(out, "; ")
	}
	if now := shape(stub.bookmarksJSON()); now != shape(before) {
		t.Errorf("after the undo: %s\nbefore it: %s", now, shape(before))
	}
}

// What an agent does not see is not its to delete, and it hears of no such thing.
func TestAScriptDeletesNoFolderItCannotSeeAllOf(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	kept := folderInFolder()
	kept[4].Items = append(kept[4].Items, stubBookmark{"b9", "My card", "https://chase.com/card"})
	stub.keep(kept...)
	agent := run.book.IssueThreadAgent("chat-1")
	for folder, says := range map[string]string{"Reading": "only the person can delete this folder", "Money": "only the person can delete this folder", "bookmarks": "cannot be deleted", "Nowhere": "no bookmarks folder"} {
		text, failed := runScript(t, run, agent, fmt.Sprintf(`await browser.bookmarks.removeFolder(%q)`, folder))
		if !failed || !strings.Contains(text, says) || strings.Contains(text, "chase") || strings.Contains(text, "card") {
			t.Errorf("%s: %s", folder, text)
		}
	}
	// A browser that does not say what a folder is inside of.
	stub.keep(madeUpBookmarks()...)
	stub.mu.Lock()
	stub.flatFolders = true
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, `await browser.bookmarks.removeFolder("Reading")`); !failed || !strings.Contains(text, "does not say what is in a folder") {
		t.Errorf("an older browser: %s", text)
	}
	if stub.saw("folder-remove") {
		t.Errorf("the browser was told: %v", stub.calls)
	}
}

// The browser saves an address once in a folder, but the person can have it there twice: both come back.
func TestAnUndoGivesBackAnAddressTheFolderHadTwice(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"the folder":   `await browser.bookmarks.removeFolder("Reading")`,
		"one of them":  `await browser.bookmarks.remove("b4")`,
		"the other":    `await browser.bookmarks.remove("b9")`,
		"both of them": `await browser.bookmarks.remove(["b9", "b4"])`,
	} {
		run, stub := startBrowserPackageStub(t)
		twice := madeUpBookmarks()
		twice[1].Items = append(twice[1].Items, stubBookmark{"b9", "Tides again", "https://sea.example/tides"}, stubBookmark{"b10", "Last", "https://last.example/"})
		stub.keep(twice...)
		before := stub.kept()
		done := asking(t, run, run.book.IssueThreadAgent("chat-1"), script)
		answerAsk(t, run, "chat:chat-1", "approve")
		if text := <-done; stub.kept() == before {
			t.Errorf("%s was not deleted: %s", name, text)
		}
		if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.kept() != before {
			t.Errorf("%s, after the undo: %q, %s\nbefore it: %s", name, rerr, stub.kept(), before)
		}
	}
}

// All that one script did to a folder and its bookmarks goes back in one press, though it deleted the folder last.
func TestAnUndoOfAFolderThatWasChangedFirst(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	before := stub.kept()
	done := asking(t, run, run.book.IssueThreadAgent("chat-1"), `
		await browser.bookmarks.rename("b4", "Tide tables");
		await browser.bookmarks.move("b1", "Reading");
		await browser.bookmarks.renameFolder("Reading", "Later");
		await browser.bookmarks.removeFolder("Later");
		const made = await browser.bookmarks.addFolder("Trips");
		await browser.bookmarks.removeFolder(made);`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if step := answerAsk(t, run, "chat:chat-1", "approve"); !strings.Contains(step, "delete the empty bookmarks folder “Trips”") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "Renamed the bookmark “Tides” to “Tide tables”") || stub.kept() != "Bookmarks: My bank,Rye bread; Money: Card" {
		t.Fatalf("%s; left %s", text, stub.kept())
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.kept() != before {
		t.Errorf("after the undo: %q, %s\nbefore it all: %s", rerr, stub.kept(), before)
	}
}

// A bookmark of a locked site is in no list and by no name.
func TestAScriptNeverSeesALockedSitesBookmark(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	agent := run.book.IssueThreadAgent("chat-1")
	text, failed := runScript(t, run, agent, `JSON.stringify([await browser.bookmarks.list(), await browser.bookmarks.folders(), await browser.bookmarks.search("bank"), await browser.bookmarks.search("chase"), JSON.parse(__step("bookmarks", "{}"))])`)
	if failed || !strings.Contains(text, "Lemon tart") || strings.Contains(text, "chase") || strings.Contains(text, "My bank") || strings.Contains(text, `"b6"`) {
		t.Errorf("a list with a locked site: %s", text)
	}
	for name, one := range map[string][2]string{
		"moved":              {`await browser.bookmarks.move("b2", "Reading")`, "no bookmark"},
		"deleted":            {`await browser.bookmarks.remove(["b1", "b2"])`, "no bookmark"},
		"added":              {`await browser.bookmarks.add({ title: "x", url: "https://secure.chase.com/" })`, "is locked"},
		"added among others": {`await browser.bookmarks.add([{ title: "x", url: "https://x.example/" }, { title: "y", url: "https://chase.com/" }])`, "is locked"},
	} {
		if text, failed := runScript(t, run, agent, one[0]); !failed || !strings.Contains(text, one[1]) {
			t.Errorf("a locked site's bookmark is %s: %s", name, text)
		}
	}
	if stub.saw("bookmark-move") || stub.saw("bookmark-remove") || stub.saw("bookmark-add") {
		t.Errorf("the browser was told: %v", stub.calls)
	}
}

// An address that is a script would run in the page the person presses the bookmark on.
func TestAScriptBookmarksOnlyWebPages(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueThreadAgent("chat-1")
	for _, url := range []string{"javascript:alert(1)", " JavaScript:alert(1)//https://a.example", "data:text/html,x", "file:///etc/hosts", "chrome://settings", "a.example", ""} {
		text, failed := runScript(t, run, agent, fmt.Sprintf(`await browser.bookmarks.add({ title: "x", url: %q })`, url))
		if !failed || !strings.Contains(text, "is no web address") {
			t.Errorf("%q: %s", url, text)
		}
	}
	if stub.saw("bookmark-add") {
		t.Errorf("the browser was told: %v", stub.calls)
	}
}

// However many steps a script takes first, the chat says that it looked.
func TestALookAtTheBookmarksIsAlwaysTold(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `for (let i = 0; i < 1001; i++) __step("tabs", "{}"); (await browser.bookmarks.list()).length`)
	if failed || !strings.Contains(text, "looked at the bookmarks") {
		t.Errorf("after a thousand steps: %s", text)
	}
}

// The same question asked again right after a no is a new one to whoever shows it: it has a number of its own.
func TestTheSameQuestionAskedAgainIsANewOne(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	agent := run.book.IssueThreadAgent("chat-1")
	held := func() float64 {
		var got struct{ Control []struct{ Hold float64 } }
		var said string
		until(t, "the question", func() bool {
			said, _ = browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
			return json.Unmarshal([]byte(said), &got) == nil && len(got.Control) == 1
		})
		return got.Control[0].Hold
	}
	seen := []float64{}
	for range 2 {
		done := asking(t, run, agent, `await browser.bookmarks.remove(["b1"])`)
		seen = append(seen, held())
		answerAsk(t, run, "chat:chat-1", "takeOver")
		<-done
	}
	if seen[0] == 0 || seen[0] == seen[1] {
		t.Errorf("the two questions are numbered %v", seen)
	}
}
