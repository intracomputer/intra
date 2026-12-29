package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// stubPage is one page of the stub's history, as browser.history-query answers it.
type stubPage struct {
	Url         string `json:"url"`
	Title       string `json:"title"`
	VisitedAtMs int64  `json:"visitedAtMs"`
	Visits      int64  `json:"visits"`
}

// serveHistory keeps the browser's history: a page once, its later visit, every word matched.
func (s *stubShell) serveHistory(w io.Writer, id json.RawMessage, method string, params []byte) {
	var in struct {
		Pages     []stubPage
		Urls      []string
		Query     string
		Limit     int
		BeforeMs  int64
		Confirmed bool
		Range     string
		Kinds     []string
	}
	_ = json.Unmarshal(params, &in)
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := map[string]any{"done": true}
	switch method {
	case "browser.history-add":
		if s.historyTakes != nil {
			if *s.historyTakes--; *s.historyTakes < 0 {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"the browser is closing"}}`, id)
				return
			}
		}
		at := map[string]int{}
		for i, page := range s.visited {
			at[page.Url] = i
		}
		added, known := 0, 0
		for _, page := range in.Pages {
			i, has := at[page.Url]
			switch {
			case !strings.HasPrefix(page.Url, "http"):
			case !has:
				at[page.Url] = len(s.visited)
				s.visited = append(s.visited, page)
				added++
			case s.visited[i].VisitedAtMs < page.VisitedAtMs:
				s.visited[i] = page
				added++
			default:
				known++
			}
		}
		answer = map[string]any{"added": added, "known": known}
	case "browser.history-query":
		words := strings.Fields(strings.ToLower(in.Query))
		rows := []stubPage{}
		for _, page := range s.visited {
			text := strings.ToLower(page.Url + " " + page.Title)
			if in.BeforeMs > 0 && int64(page.VisitedAtMs) >= in.BeforeMs {
				continue
			}
			if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
				rows = append(rows, page)
			}
		}
		slices.SortStableFunc(rows, func(a, b stubPage) int { return int(b.VisitedAtMs - a.VisitedAtMs) })
		if in.Limit > 0 && len(rows) > in.Limit {
			rows = rows[:in.Limit]
		}
		answer = map[string]any{"rows": rows}
	case "browser.history-delete":
		// As the browser does: no list, or an empty one, deletes nothing and is refused.
		if len(in.Urls) == 0 {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32602,"message":"urls is required, from 1 to 500 addresses."}}`, id)
			return
		}
		s.visited = slices.DeleteFunc(s.visited, func(page stubPage) bool { return slices.Contains(in.Urls, page.Url) })
	case "browser.clear-data":
		if in.Confirmed && slices.Contains(in.Kinds, "history") {
			from := int64(0)
			if in.Range == "hour" {
				from = time.Now().Add(-time.Hour).UnixMilli()
			}
			s.visited = slices.DeleteFunc(s.visited, func(page stubPage) bool { return page.VisitedAtMs >= from })
		}
		answer = map[string]any{"stayed": []string{}}
	}
	raw, _ := json.Marshal(answer)
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, id, raw)
}

func (s *stubShell) pagesVisited() []stubPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.visited)
}

// clearHistory is the dialog's press: what the program remembers first, then the browser's own.
func clearHistory(t *testing.T, run *Running, span string) {
	t.Helper()
	for _, call := range [][2]string{{"browser.history-forget", `{"range":"` + span + `"}`}, {"browser-native.clear-data", `{"confirmed":true,"range":"` + span + `","kinds":["history"]}`}} {
		if _, rerr := browserCall(t, run, run.Person, call[0], call[1]); rerr != "" {
			t.Fatalf("%s: %s", call[0], rerr)
		}
	}
}

func noFile(path string) bool { _, err := os.Stat(path); return os.IsNotExist(err) }

// oldHistory writes the list an earlier Browser kept beside the browser's own: made-up pages.
func oldHistory(t *testing.T, dir string, count int) []stubPage {
	t.Helper()
	pages := []stubPage{}
	for i := range count {
		pages = append(pages, stubPage{fmt.Sprintf("https://old%05d.invalid/some/longer/path?of=%d", i, i), fmt.Sprintf("An old page, número %d", i), int64(1_500_000_000_000 + i), int64(i%7 + 1)})
	}
	raw, _ := json.Marshal(map[string]any{"entries": pages})
	if err := os.WriteFile(filepath.Join(dir, "history.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return pages
}

// There is one history (#2535): what an import brings is in every list with its icon; deleted in
// History, or cleared, it is in none.
func TestBrowserImportedPageIsInEveryListAndLeavesThemAll(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	profile := filepath.Join(importHomeDir(home), "Aside/User Data/Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	chromium := (time.Now().UnixMilli() + 11_644_473_600_000) * 1000
	sql := fmt.Sprintf(`CREATE TABLE urls (id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER, last_visit_time INTEGER, hidden INTEGER);
		INSERT INTO urls (url, title, visit_count, last_visit_time, hidden) VALUES ('https://brought.invalid/page', 'Brought', 9, %d, 0), ('https://other.invalid/', 'Other', 3, %d, 0);`, chromium, chromium)
	if out, err := exec.Command("/usr/bin/sqlite3", filepath.Join(profile, "History"), sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 fixture: %v: %s", err, out)
	}
	run, stub, _ := startBrowserPackage(t, map[string][]string{"browser": {"HOME=" + home}})
	waitForRoute(t, run, "browser.import-profile")
	stub.mu.Lock()
	stub.icons = map[string]string{"https://brought.invalid/page": pageIcon}
	stub.mu.Unlock()
	must := func(route, params string) string {
		t.Helper()
		out, rerr := browserCall(t, run, run.Person, route, params)
		if rerr != "" {
			t.Fatalf("%s: %s", route, rerr)
		}
		return out
	}
	lists := func(want bool) {
		t.Helper()
		for _, list := range [][2]string{{"browser.omnibox", `{"query":""}`}, {"browser.omnibox", `{"query":"brought"}`}, {"browser.history-query", `{}`}, {"browser.top-sites", `{}`}} {
			icon, there := iconRows(t, must(list[0], list[1]))["https://brought.invalid/page"]
			if there != want || (want && icon != pageIcon) {
				t.Errorf("%s %s lists the page: %t (icon %q), want %t", list[0], list[1], there, icon, want)
			}
		}
	}
	bring := func() string { return must("browser.import-profile", `{"source":"aside","profile":"Default"}`) }

	lists(false)
	if out := bring(); !strings.Contains(out, `"historyImported":2`) || !strings.Contains(out, `"historySkipped":0`) {
		t.Fatalf("the import: %s", out)
	}
	lists(true)
	// The address field completes to a page by how often it was visited (#2914).
	if out := must("browser.omnibox", `{"query":"brought"}`); !strings.Contains(out, `"visits":9`) {
		t.Fatalf("a page of the history says how often it was visited: %s", out)
	}
	if out := bring(); !strings.Contains(out, `"historyImported":0`) || !strings.Contains(out, `"historySkipped":2`) || len(stub.pagesVisited()) != 2 {
		t.Fatalf("a second import doubled: %s", out)
	}
	must("browser.history-delete", `{"url":"https://brought.invalid/page"}`)
	lists(false)
	bring()
	lists(true)
	clearHistory(t, run, "all")
	lists(false)
}

// A browser that does not take the history refuses the whole import: nothing of it is kept.
func TestBrowserImportNeedsTheBrowserForHistory(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	profile := filepath.Join(importHomeDir(home), "Aside/User Data/Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	sql := `CREATE TABLE urls (id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER, last_visit_time INTEGER);
		INSERT INTO urls VALUES (1, 'https://one.invalid/', 'One', 1, 13300000000000000);`
	if out, err := exec.Command("/usr/bin/sqlite3", filepath.Join(profile, "History"), sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 fixture: %v: %s", err, out)
	}
	marks := `{"roots":{"bookmark_bar":{"type":"folder","name":"Bar","children":[{"type":"url","name":"Marked","url":"https://marked.invalid/"}]}}}`
	if err := os.WriteFile(filepath.Join(profile, "Bookmarks"), []byte(marks), 0o600); err != nil {
		t.Fatal(err)
	}
	run, stub, root := startBrowserPackage(t, map[string][]string{"browser": {"HOME=" + home}})
	waitForRoute(t, run, "browser.import-profile")
	none := 0
	stub.mu.Lock()
	stub.historyTakes = &none
	stub.mu.Unlock()
	if _, rerr := browserCall(t, run, run.Person, "browser.import-profile", `{"source":"aside","profile":"Default"}`); !strings.Contains(rerr, "the browser is closing") {
		t.Fatalf("want the browser's own words: %s", rerr)
	}
	if stub.saw("browser.bookmark-add") || !noFile(filepath.Join(browserData(t, root), "bookmarks-pending-import.json")) {
		t.Fatal("a refused import left bookmarks behind")
	}
}

// The list an earlier Browser kept goes into the browser's history once, 50,000 pages with their old
// times, and then the file goes. Nobody waits for it: the address field answers meanwhile.
func TestBrowserCarriesTheOldHistoryOnce(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := browserData(t, root)
	pages := oldHistory(t, dir, 50_000)
	began := time.Now()
	run, stub, _ := startBrowserPackageAt(t, root, nil)
	waitForRoute(t, run, "browser.omnibox")
	if _, rerr := browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`); rerr != "" {
		t.Fatal(rerr)
	}
	first := time.Since(began)
	eventually(t, "the old list to go", func() bool { return noFile(filepath.Join(dir, "history.json")) })
	t.Logf("first answer after %s, all carried after %s, %d calls", first, time.Since(began), stub.count("browser.history-add"))
	if first > 5*time.Second {
		t.Errorf("the start took %s", first)
	}
	if !slices.Equal(stub.pagesVisited(), pages) {
		t.Fatal("the browser's history is not the old list")
	}
	eventually(t, "its mark to go", func() bool { return noFile(filepath.Join(dir, "history-carried.json")) })
}

// Cut short, the next start goes on where it was: a page deleted meanwhile stays deleted, one visited
// meanwhile keeps its later visit, and the rest is there once.
func TestBrowserCarryCutShortGoesOn(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := browserData(t, root)
	pages := oldHistory(t, dir, 3000)
	run, stub, _ := startBrowserPackageAt(t, root, nil)
	two := 2
	stub.mu.Lock()
	stub.historyTakes = &two
	stub.mu.Unlock()
	waitForRoute(t, run, "browser.omnibox")
	_, _ = browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`)
	eventually(t, "the browser to stop taking pages", func() bool { return stub.count("browser.history-add") > 2 })
	run.Close()
	if noFile(filepath.Join(dir, "history.json")) {
		t.Fatal("the list went before all of it was in the browser")
	}
	landed := stub.pagesVisited()
	if len(landed) == 0 || len(landed) >= len(pages) {
		t.Fatalf("%d of %d landed, want a part", len(landed), len(pages))
	}
	later := pages[len(pages)-1]
	later.VisitedAtMs += 1000
	want := append(append([]stubPage{}, landed[1:]...), later)
	want = append(want, pages[len(landed):len(pages)-1]...)

	run, stub, _ = startBrowserPackageAt(t, root, nil)
	stub.mu.Lock()
	stub.visited = append(slices.Clone(landed[1:]), later)
	stub.mu.Unlock()
	waitForRoute(t, run, "browser.omnibox")
	_, _ = browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`)
	eventually(t, "the old list to go", func() bool { return noFile(filepath.Join(dir, "history.json")) })
	if got := stub.pagesVisited(); !slices.Equal(got, want) {
		t.Fatalf("%d pages after the second start, want %d in order", len(got), len(want))
	}
}

// Clearing the last hour takes that hour's pages still on their way, and no older one.
func TestBrowserClearOfAnHourKeepsOlderPagesOnTheirWay(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := browserData(t, root)
	pages := oldHistory(t, dir, 3)
	pages[1].VisitedAtMs = time.Now().Add(-time.Minute).UnixMilli()
	raw, _ := json.Marshal(map[string]any{"entries": pages})
	if err := os.WriteFile(filepath.Join(dir, "history.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	run, stub, _ := startBrowserPackageAt(t, root, nil)
	none := 0
	stub.mu.Lock()
	stub.historyTakes = &none
	stub.mu.Unlock()
	waitForRoute(t, run, "browser.omnibox")
	_, _ = browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`)
	eventually(t, "the browser to refuse the pages", func() bool { return stub.count("browser.history-add") > 0 })
	clearHistory(t, run, "hour")
	run.Close()
	run, stub, _ = startBrowserPackageAt(t, root, nil)
	waitForRoute(t, run, "browser.omnibox")
	_, _ = browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`)
	eventually(t, "the old list to go", func() bool { return noFile(filepath.Join(dir, "history.json")) })
	if got := stub.pagesVisited(); !slices.Equal(got, []stubPage{pages[0], pages[2]}) {
		t.Fatalf("after clearing the last hour the history has %v", got)
	}
}

// Clearing history takes the pages still on their way, too.
func TestBrowserClearTakesTheOldHistoryToo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := browserData(t, root)
	oldHistory(t, dir, 3000)
	run, stub, _ := startBrowserPackageAt(t, root, nil)
	one := 1
	stub.mu.Lock()
	stub.historyTakes = &one
	stub.mu.Unlock()
	waitForRoute(t, run, "browser.omnibox")
	_, _ = browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`)
	eventually(t, "the browser to stop taking pages", func() bool { return stub.count("browser.history-add") > 1 })
	stub.mu.Lock()
	stub.historyTakes = nil
	stub.mu.Unlock()
	clearHistory(t, run, "all")
	if !noFile(filepath.Join(dir, "history.json")) || !noFile(filepath.Join(dir, "history-carried.json")) {
		t.Fatal("the old list outlived the clearing")
	}
	_, _ = browserCall(t, run, run.Person, "browser.omnibox", `{"query":""}`)
	if left := stub.pagesVisited(); len(left) != 0 {
		t.Fatalf("%d pages came back", len(left))
	}
}

// What the person deletes from History, a page or a day, comes back once by what its answer calls it, as it was. A day is
// whole however long it is, and nothing around it goes. Clearing takes the way back too.
func TestBrowserDeletedHistoryComesBack(t *testing.T) {
	t.Parallel()
	run, stub, _ := startBrowserPackage(t, nil)
	waitForRoute(t, run, "browser.history-restore")
	const day = int64(1_745_539_200_000)
	pages := []stubPage{{Url: "https://before.invalid/", Title: "Before", VisitedAtMs: day - 1, Visits: 1}, {Url: "https://after.invalid/", Title: "After", VisitedAtMs: day + 86_400_000, Visits: 2}}
	for i := range int64(1200) {
		pages = append(pages, stubPage{Url: fmt.Sprintf("https://day.invalid/%d", i), Title: fmt.Sprint("Page ", i), VisitedAtMs: day + i/3, Visits: i})
	}
	stub.mu.Lock()
	stub.visited = slices.Clone(pages)
	stub.mu.Unlock()
	call := func(route, params string) (string, string) { return browserCall(t, run, run.Person, route, params) }
	remove := func(params string) string {
		t.Helper()
		out, rerr := call("browser.history-delete", params)
		var got struct {
			Done bool
			Undo string
		}
		if err := json.Unmarshal([]byte(out), &got); rerr != "" || err != nil || !got.Done {
			t.Fatalf("delete %s: %s %s", params, out, rerr)
		}
		return got.Undo
	}
	left := func(want int) {
		t.Helper()
		if n := len(stub.pagesVisited()); n != want {
			t.Fatalf("%d pages are in the history, want %d", n, want)
		}
	}
	same := func() {
		t.Helper()
		by := func(a, b stubPage) int { return strings.Compare(a.Url, b.Url) }
		now, was := stub.pagesVisited(), slices.Clone(pages)
		slices.SortFunc(now, by)
		slices.SortFunc(was, by)
		if !slices.Equal(now, was) {
			t.Fatal("the history is not what it was")
		}
	}
	whole := fmt.Sprintf(`{"fromMs":%d,"toMs":%d}`, day, day+86_400_000)

	page := remove(`{"url":"https://day.invalid/7"}`)
	left(1201)
	if _, rerr := call("browser.history-restore", `{"undo":"`+page+`"}`); rerr != "" {
		t.Fatal(rerr)
	}
	same()
	if _, rerr := call("browser.history-restore", `{"undo":"`+page+`"}`); rerr == "" {
		t.Fatal("one deletion came back twice")
	}

	all := remove(whole)
	left(2)
	if again := remove(whole); again != "" {
		t.Fatal("a day with nothing in it has something to bring back")
	}
	if _, rerr := call("browser.history-restore", `{"undo":"`+all+`"}`); rerr != "" {
		t.Fatal(rerr)
	}
	same()

	all = remove(whole)
	clearHistory(t, run, "all")
	if _, rerr := call("browser.history-restore", `{"undo":"`+all+`"}`); rerr == "" {
		t.Fatal("what was cleared came back")
	}
	left(0)
	for _, bad := range []string{`{}`, `{"fromMs":5}`, `{"fromMs":5,"toMs":5}`} {
		if _, rerr := call("browser.history-delete", bad); rerr == "" {
			t.Fatalf("%s was not refused", bad)
		}
	}
	for route, params := range map[string]string{"browser.history-delete": whole, "browser.history-restore": `{"undo":"x"}`, "browser.history-forget": `{"range":"all"}`} {
		if _, rerr := browserCall(t, run, run.book.IssueThreadAgent("chat-1"), route, params); rerr == "" {
			t.Fatalf("an agent may call %s", route)
		}
	}
}
