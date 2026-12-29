package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func (s *stubShell) kept() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, f := range s.bookmarks {
		var titles []string
		for _, item := range f.Items {
			titles = append(titles, item.Title)
		}
		out = append(out, f.Title+": "+strings.Join(titles, ","))
	}
	return strings.Join(out, "; ")
}

func undo(t *testing.T, run *Running, who string) string {
	t.Helper()
	_, rerr := browserCall(t, run, run.Person, "browser.agent-control", fmt.Sprintf(`{"tab":%q,"action":"undo"}`, who))
	return rerr
}

// However much one script changed, the person takes it back with one press, and it is as it was.
func TestOneUndoTakesBackAllAScriptChanged(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	before := stub.kept()
	agent := run.book.IssueThreadAgent("chat-1")
	done := asking(t, run, agent, `
		const made = await browser.bookmarks.addFolder("Recipes");
		await browser.bookmarks.move(["b1", "b3", "b5"], made);
		await browser.bookmarks.move("b4", "bookmarks", 0);
		await browser.bookmarks.add({ title: "Pears", url: "https://food.example/pears" }, made);
		await browser.bookmarks.renameFolder("Reading", "Later");
		await browser.bookmarks.remove(["b1", "b4"]);`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Did: Made the bookmarks folder") {
		t.Fatal(text)
	}
	if now := stub.kept(); now == before {
		t.Fatalf("nothing changed: %s", now)
	}
	said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
	if !strings.Contains(said, `"tab":"chat:chat-1","did":"Made the bookmarks folder “Recipes”, moved 3 bookmarks to it, moved 1 bookmark to “Bookmarks”, bookmarked “Pears” in “Recipes”, renamed the bookmarks folder “Reading” to “Later” and deleted 2 bookmarks"`) {
		t.Errorf("the person is offered: %s", said)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" {
		t.Fatal(rerr)
	}
	if now := stub.kept(); now != before {
		t.Errorf("after the undo: %s\nbefore it all: %s", now, before)
	}
	if rerr := undo(t, run, "chat:chat-1"); !strings.Contains(rerr, "nothing to undo") {
		t.Errorf("a second press: %q", rerr)
	}
}

// What the person did meanwhile is theirs: a folder they put something in stays.
func TestAnUndoLeavesWhatThePersonAdded(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, agent, `await browser.bookmarks.move("b1", await browser.bookmarks.addFolder("Recipes"))`); failed {
		t.Fatal(text)
	}
	stub.addBookmark("recipes", "Mine", "https://mine.example/")
	// A folder of the person's in one the agent made keeps that one, too.
	other := run.book.IssueThreadAgent("chat-2")
	if text, failed := runScript(t, run, other, `await browser.bookmarks.addFolder("Trips")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	stub.bookmarks = append(stub.bookmarks, stubBookmarkFolder{Id: "f-rome", Title: "Rome", Parent: "trips"})
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-2"); !strings.Contains(rerr, "Nothing was undone") || stub.saw("folder-remove") {
		t.Errorf("a folder with a folder in it: %q", rerr)
	}
	// A script that only looked takes no Undo away.
	if text, failed := runScript(t, run, agent, `await browser.bookmarks.list()`); failed {
		t.Fatal(text)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" {
		t.Fatal(rerr)
	}
	if stub.titlesIn("Recipes") != "Mine" || stub.titlesIn("Bookmarks") != "Lemon tart,My bank,Rye bread" || stub.saw("folder-remove") {
		t.Errorf("after the undo: %s", stub.kept())
	}
}

// There is one list of bookmarks: an Undo is done in it whatever window is in front, and what the person deletes in the
// private window comes back too.
func TestAnUndoIsDoneWhateverWindowIsInFront(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	before := stub.kept()
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.bookmarks.renameFolder("Reading", "Later")`); failed {
		t.Fatal(text)
	}
	stub.show("private")
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.titlesIn("Reading") != "Tides,Soup" {
		t.Errorf("a script's change: %q, %s", rerr, stub.kept())
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.bookmark-remove", `{"bookmarkId":"b2","private":true}`); rerr != "" {
		t.Fatal(rerr)
	}
	if rerr := undo(t, run, "person"); rerr != "" || stub.kept() != before {
		t.Errorf("their own deletion: %q, %s", rerr, stub.kept())
	}
}

// A browser that does not answer loses nothing: what is left is undone by the next press.
func TestAnUndoKeepsWhatTheBrowserDidNotAnswer(t *testing.T) {
	t.Parallel()
	for name, quiet := range map[string]func(second bool, method string) bool{
		"the second of four fails":           func(second bool, method string) bool { return second && method == "browser.folder-rename" },
		"nothing answers from the second on": func(second bool, _ string) bool { return second },
	} {
		run, stub := startBrowserPackageStub(t)
		stub.keep(append(madeUpBookmarks(), stubBookmarkFolder{Id: "f-c", Title: "C"}, stubBookmarkFolder{Id: "f-d", Title: "D"})...)
		before := stub.kept()
		if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `for (const one of ["Reading", "Money", "C", "D"]) await browser.bookmarks.renameFolder(one, one + "2")`); failed {
			t.Fatal(text)
		}
		renamed := 0
		stub.mu.Lock()
		stub.silent = func(method string) bool {
			if quiet(renamed == 1, method) {
				return true
			}
			if method == "browser.folder-rename" {
				renamed++
			}
			return false
		}
		stub.mu.Unlock()
		for range 2 {
			// A browser that answers nothing at all is told of before the undo begins.
			if rerr := undo(t, run, "chat:chat-1"); !strings.Contains(rerr, "did not answer") && !strings.Contains(rerr, "could not be read") {
				t.Errorf("%s: %q", name, rerr)
			}
		}
		if now := stub.kept(); !strings.Contains(now, "Reading2") || !strings.Contains(now, "Money2") || !strings.Contains(now, "C2") || strings.Contains(now, "D2") {
			t.Errorf("%s, and it holds %s", name, now)
		}
		stub.mu.Lock()
		stub.silent = nil
		stub.mu.Unlock()
		if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.kept() != before {
			t.Errorf("%s, then the next press: %q, %s", name, rerr, stub.kept())
		}
	}
}

// What the person deleted since is no reason to stop, and a bookmark whose folder is gone comes back in the bar.
func TestAnUndoGoesOnPastWhatIsGone(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	done := asking(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.bookmarks.renameFolder("Money", "Cash"); await browser.bookmarks.remove("b4"); await browser.bookmarks.renameFolder("Reading", "Later")`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "deleted 1 bookmark") {
		t.Fatal(text)
	}
	stub.mu.Lock()
	stub.bookmarks = slices.DeleteFunc(stub.bookmarks, func(f stubBookmarkFolder) bool { return f.Id == "f-read" })
	// The browser refuses what names a folder it does not have.
	stub.silent = func(method string) bool { return method == "browser.bookmark-move" }
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.kept() != "Bookmarks: Lemon tart,My bank,Rye bread,Tides; Money: Card" {
		t.Errorf("after the undo: %q, %s", rerr, stub.kept())
	}
	if rerr := undo(t, run, "chat:chat-1"); !strings.Contains(rerr, "nothing to undo") {
		t.Errorf("a second press: %q", rerr)
	}
}

// A browser that does not say what a folder is inside of cannot say that one is empty either.
func TestAnUndoRemovesNoFolderItCannotSeeInto(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	stub.flatFolders = true
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.bookmarks.addFolder("Trips")`); failed {
		t.Fatal(text)
	}
	stub.mu.Lock()
	stub.bookmarks = append(stub.bookmarks, stubBookmarkFolder{Id: "f-rome", Title: "Rome", Parent: "trips"})
	stub.mu.Unlock()
	if rerr := undo(t, run, "chat:chat-1"); !strings.Contains(rerr, "Nothing was undone") || stub.saw("folder-remove") {
		t.Errorf("a folder with a folder in it, untold: %q", rerr)
	}
}

// A page the person had bookmarked already is theirs, though an agent adds it again.
func TestAnUndoKeepsABookmarkThatWasThere(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	before := stub.kept()
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.bookmarks.add([{ title: "Tides", url: "https://sea.example/tides" }, { title: "New", url: "https://new.example/" }], "Reading")`); failed {
		t.Fatal(text)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.kept() != before {
		t.Errorf("after the undo: %q, %s", rerr, stub.kept())
	}
}

// Only the person undoes.
func TestAnAgentUndoesNothing(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	agent := run.book.IssueThreadAgent("chat-1")
	if text, failed := runScript(t, run, agent, `await browser.bookmarks.renameFolder("Reading", "Later")`); failed {
		t.Fatal(text)
	}
	if _, rerr := browserCall(t, run, agent, "browser.agent-control", `{"tab":"chat:chat-1","action":"undo"}`); rerr == "" || stub.titlesIn("Later") == "" {
		t.Errorf("an agent undid it: %q, %s", rerr, stub.kept())
	}
}

// What the person deletes comes back with one press for each time they deleted, newest first: at its place, with its name, its
// address and all that was in it, a folder with its look too. A bookmark that was deleted before its folder goes back into it.
func TestThePersonTakesBackWhatTheyDeleted(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(append(madeUpBookmarks(), stubBookmarkFolder{Id: "f-far", Title: "Far", Parent: "f-read", Items: []stubBookmark{{"b7", "Reef", "https://sea.example/reef"}}})...)
	first := stub.kept()
	must := func(method, input string) string {
		t.Helper()
		out, rerr := browserCall(t, run, run.Person, method, input)
		if rerr != "" {
			t.Fatalf("%s: %s", method, rerr)
		}
		return out
	}
	must("data.set", `{"plugin":"browser","key":"folder-marks/f-read","value":{"color":3,"icon":"star"}}`)
	must("browser.bookmark-remove", `{"bookmarkId":"b1","also":["b3"]}`)
	must("browser.bookmark-remove", `{"bookmarkId":"b4"}`)
	second := stub.kept()
	must("browser.folder-remove", `{"folderId":"f-read"}`)
	if now := stub.kept(); now != "Bookmarks: My bank; Money: Card" {
		t.Fatalf("after the deletions: %s", now)
	}
	if looks := must("data.list", `{"plugin":"browser","prefix":"folder-marks/"}`); strings.Contains(looks, "f-read") {
		t.Errorf("the look of a folder that is gone is still kept: %s", looks)
	}
	if said := must("browser.agent-activity", `{}`); !strings.Contains(said, `"undo":[{"tab":"person","did":"Deleted the bookmarks folder “Reading”"}]`) {
		t.Errorf("the window is told: %s", said)
	}
	if rerr := undo(t, run, "person"); rerr != "" || stub.kept() != second {
		t.Fatalf("the folder: %q\n%s\nbefore: %s", rerr, stub.kept(), second)
	}
	if looks := must("data.list", `{"plugin":"browser","prefix":"folder-marks/"}`); !strings.Contains(looks, `"key":"folder-marks/reading"`) || !strings.Contains(looks, `"star"`) {
		t.Errorf("the folder's look: %s", looks)
	}
	for range 2 {
		if rerr := undo(t, run, "person"); rerr != "" {
			t.Fatal(rerr)
		}
	}
	if now := stub.kept(); now != first {
		t.Errorf("after all of it: %s\nbefore: %s", now, first)
	}
	if rerr := undo(t, run, "person"); !strings.Contains(rerr, "nothing to undo") {
		t.Errorf("one press more: %q", rerr)
	}
}

// A bookmark takes another name where it is. With another address it is at the same place too, and what was deleted from beside it
// still comes back; the name it has while its page is open goes with it. Another address that fails never costs the old one.
func TestThePersonEditsABookmark(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	edit := func(input string) (string, string) {
		t.Helper()
		return browserCall(t, run, run.Person, "browser.bookmark-edit", input)
	}
	if out, rerr := edit(`{"bookmarkId":"b2","title":"The bank"}`); rerr != "" || !strings.Contains(out, `"bookmarkId":"b2"`) || stub.titlesIn("Bookmarks") != "Lemon tart,The bank,Rye bread" {
		t.Fatalf("a name: %s %q, %s", out, rerr, stub.kept())
	}
	if _, rerr := browserCall(t, run, run.Person, "data.set", `{"plugin":"browser","key":"tab-titles/work","value":{"titles":{"bm:b2":"The bank","tab:9":"Mine"}}}`); rerr != "" {
		t.Fatal(rerr)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.bookmark-remove", `{"bookmarkId":"b1"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if _, rerr := edit(`{"bookmarkId":"b2","url":"https://bank.example/home"}`); rerr != "" {
		t.Fatal(rerr)
	}
	if rerr := undo(t, run, "person"); rerr != "" {
		t.Fatal(rerr)
	}
	stub.mu.Lock()
	now := stub.bookmarks[0].Items[1]
	stub.mu.Unlock()
	if stub.titlesIn("Bookmarks") != "Lemon tart,The bank,Rye bread" || now.Url != "https://bank.example/home" {
		t.Errorf("another address: %+v, %s", now, stub.kept())
	}
	if names, _ := browserCall(t, run, run.Person, "data.list", `{"plugin":"browser","prefix":"tab-titles/"}`); !strings.Contains(names, `"bm:`+now.Id+`":"The bank"`) || strings.Contains(names, `"bm:b2"`) || !strings.Contains(names, `"tab:9":"Mine"`) {
		t.Errorf("its name while its page is open: %s", names)
	}
	stub.mu.Lock()
	first := stub.bookmarks[0].Items[0].Id
	stub.mu.Unlock()
	for _, refused := range []string{`{"bookmarkId":"gone","title":"X"}`, fmt.Sprintf(`{"bookmarkId":%q,"url":"low water at six"}`, first)} {
		if _, rerr := edit(refused); rerr == "" {
			t.Errorf("%s was taken", refused)
		}
	}
	// The new one is made first, and the old one goes only when it stands: a failure may leave two, never none.
	addresses := func() (out []string) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		for _, item := range stub.bookmarks[0].Items {
			out = append(out, item.Url)
		}
		return out
	}
	was := addresses()
	const other = "https://food.example/other"
	for _, step := range []struct {
		fails string
		left  []string
	}{
		{"browser.bookmark-add", was},
		{"browser.bookmark-move", was},
		{"browser.bookmark-remove", append([]string{other}, was...)},
	} {
		stub.mu.Lock()
		stub.silent = func(method string) bool { return method == step.fails }
		stub.mu.Unlock()
		_, rerr := edit(fmt.Sprintf(`{"bookmarkId":%q,"url":%q}`, first, other))
		left := addresses()
		slices.Sort(left)
		slices.Sort(step.left)
		if rerr == "" || !slices.Equal(left, step.left) {
			t.Errorf("%s fails: %q, left %v, not %v", step.fails, rerr, left, step.left)
		}
	}
	if _, rerr := browserCall(t, run, run.book.IssueThreadAgent("chat-1"), "browser.bookmark-edit", fmt.Sprintf(`{"bookmarkId":%q,"title":"X"}`, first)); rerr == "" {
		t.Error("an agent edited a bookmark by the window's own route")
	}
}

// Each window takes back its own deletion, by the name its answer gave it, whatever another window deleted since.
func TestAnUndoIsOfTheDeletionItNames(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(madeUpBookmarks()...)
	first := stub.kept()
	remove := func(route, input string) string {
		t.Helper()
		out, rerr := browserCall(t, run, run.Person, route, input)
		var said struct{ Undo string }
		if rerr != "" || json.Unmarshal([]byte(out), &said) != nil || said.Undo == "" {
			t.Fatalf("%s names no way back: %s %s", route, out, rerr)
		}
		return said.Undo
	}
	back := func(id string) (string, string) {
		t.Helper()
		return browserCall(t, run, run.Person, "browser.agent-control", fmt.Sprintf(`{"tab":"person","action":"undo","undo":%q}`, id))
	}
	mine := remove("browser.bookmark-remove", `{"bookmarkId":"b4"}`)
	theirs := remove("browser.folder-remove", `{"folderId":"f-money"}`)
	out, rerr := back(mine)
	if rerr != "" || !strings.Contains(out, `"back":["`) || !strings.Contains(stub.kept(), "Reading: Tides,Soup") || strings.Contains(stub.kept(), "Money") {
		t.Fatalf("mine: %s %q, %s", out, rerr, stub.kept())
	}
	if _, rerr := back(mine); !strings.Contains(rerr, "brought back already") {
		t.Errorf("a second time: %q", rerr)
	}
	if out, rerr := back(theirs); rerr != "" || strings.Count(out, `"back":["`) != 1 || stub.kept() != first {
		t.Errorf("theirs: %s %q\n%s\nbefore: %s", out, rerr, stub.kept(), first)
	}
}

// removes takes these out as the browser's own bubble or bookmarks page does, by the person and by no call: one removal, told once.
func (s *stubShell) removes(id, window string, ids ...string) (before []stubBookmarkFolder) {
	var was struct {
		Folders []json.RawMessage `json:"folders"`
	}
	_ = json.Unmarshal([]byte(s.bookmarksJSON()), &was)
	s.mu.Lock()
	before = slices.Clone(s.bookmarks)
	var left []stubBookmarkFolder
	for _, folder := range s.bookmarks {
		if slices.Contains(ids, folder.Id) || slices.Contains(ids, folder.Parent) {
			continue
		}
		folder.Items = slices.DeleteFunc(slices.Clone(folder.Items), func(item stubBookmark) bool { return slices.Contains(ids, item.Id) })
		left = append(left, folder)
	}
	s.bookmarks = left
	s.bookmarkSeq++
	s.removed = append(s.removed, map[string]any{"id": id, "profile": "work", "window": window, "before": was.Folders, "ids": ids})
	s.mu.Unlock()
	s.notifyBookmarks()
	return before
}

// puts is the browser's own undo, or any other change it makes: nothing is told as removed.
func (s *stubShell) puts(folders []stubBookmarkFolder) {
	s.mu.Lock()
	s.bookmarks, s.removed = folders, nil
	s.bookmarkSeq++
	s.mu.Unlock()
	s.notifyBookmarks()
}

// What the person removes in the browser's own bubble or pages is kept like a deletion of the sidebar, once however many went (#2842).
func TestThePersonTakesBackWhatTheyRemovedInTheBrowsersOwnScreens(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.keep(append(madeUpBookmarks(), stubBookmarkFolder{Id: "f-far", Title: "Far", Parent: "f-read", Items: []stubBookmark{{"b7", "Reef", "https://sea.example/reef"}}})...)
	first := stub.kept()
	told := func(want string) {
		t.Helper()
		eventually(t, "the window is told "+want, func() bool {
			said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{"private":true}`)
			return strings.Contains(said, want)
		})
	}
	quiet := func() {
		t.Helper()
		eventually(t, "nothing is offered any more", func() bool {
			said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`)
			return !strings.Contains(said, `"deleted"`)
		})
	}
	look := func() string {
		out, _ := browserCall(t, run, run.Person, "data.list", `{"plugin":"browser","prefix":"folder-marks/"}`)
		return out
	}
	if _, rerr := browserCall(t, run, run.Person, "data.set", `{"plugin":"browser","key":"folder-marks/f-read","value":{"color":3,"icon":"star"}}`); rerr != "" {
		t.Fatal(rerr)
	}

	// The browser's own undo is asked first, and what it did is not done again.
	before := stub.removes("r1", "w1", "b1", "b3")
	told(`"deleted":[{"id":"r1","window":"w1","did":"Deleted 2 bookmarks"}]`)
	// It may be a private one, whose number is not for a caller that may not see it.
	if said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); !strings.Contains(said, `"deleted":[{"id":"r1","window":"","did":"Deleted 2 bookmarks"}]`) {
		t.Errorf("another caller is told: %s", said)
	}
	stub.mu.Lock()
	stub.restores = func() bool { stub.puts(before); return true }
	stub.mu.Unlock()
	if rerr := undo(t, run, "person"); rerr != "" || stub.kept() != first || stub.saw("bookmark-add") {
		t.Fatalf("the browser's own undo: %q, %s", rerr, stub.kept())
	}
	quiet()

	// When something else was changed since, it is made again: a folder with all in it, and its look.
	stub.mu.Lock()
	stub.restores = nil
	stub.mu.Unlock()
	stub.removes("r2", "w1", "f-read")
	told(`"did":"Deleted the bookmarks folder “Reading”"`)
	if rerr := undo(t, run, "person"); rerr != "" || stub.kept() != first || !strings.Contains(look(), `"star"`) {
		t.Fatalf("a folder with a folder in it: %q\n%s\nbefore: %s\n%s", rerr, stub.kept(), first, look())
	}
	quiet()

	// Command-Z on the bookmarks page brings it back there: nothing is offered any more, and a press brings it back no second time.
	before = stub.removes("r3", "w1", "b2")
	told(`"id":"r3"`)
	stub.puts(before)
	quiet()
	if rerr := undo(t, run, "person"); !strings.Contains(rerr, "nothing to undo") || stub.kept() != first {
		t.Errorf("a press after the page's own undo: %q, %s", rerr, stub.kept())
	}

	stub.mu.Lock()
	if asked := strings.Join(stub.restored, " "); asked != "r1 r2" {
		t.Errorf("the browser's own undo was asked for %q", asked)
	}
	stub.mu.Unlock()
}
