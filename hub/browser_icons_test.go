package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	pageIcon = "/p/IntraFavicons/00000000000000aa-64.png"
	siteIcon = "/p/IntraFavicons/00000000000000bb-64.png"
)

// iconRows is every row of an answer that names a page, by address, with its icon.
func iconRows(t *testing.T, answer string) map[string]string {
	t.Helper()
	rows := map[string]string{}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if url, ok := v["url"].(string); ok {
				icon, _ := v["favicon"].(string)
				rows[url] = icon
			}
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	var doc any
	if err := json.Unmarshal([]byte(answer), &doc); err != nil {
		t.Fatalf("%q: %v", answer, err)
	}
	walk(doc)
	return rows
}

// startIconBrowser has no tab open on any page of its lists: each is known only from the history,
// a bookmark, an import still waiting or a site the person put on New Tab.
func startIconBrowser(t *testing.T) (*Running, *stubShell) {
	t.Helper()
	run, stub, _ := startBrowserPackage(t, nil)
	waitForRoute(t, run, "browser.omnibox")
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.icons = map[string]string{"https://exact.invalid/page": pageIcon, "site.invalid": siteIcon}
	stub.bookmarks = []stubBookmarkFolder{{Id: "f1", Title: "First", Items: []stubBookmark{
		{Id: "b1", Title: "Marked", Url: "https://site.invalid/marked"},
		{Id: "b2", Title: "Plain", Url: "https://plain.invalid/marked"},
	}}}
	now := time.Now().UnixMilli()
	stub.visited = []stubPage{
		{"https://exact.invalid/page", "Exact", now, 9},
		{"https://site.invalid/deep", "Deep", now - 1, 5},
		{"https://plain.invalid/", "Plain", now - 2, 1},
	}
	stub.matches = []map[string]any{
		{"url": "https://site.invalid/", "title": "Site", "kind": "url", "meta": "", "fillIntoEdit": "", "keyword": "", "isDefault": true},
		{"url": "https://site.invalid/search?q=a", "title": "a", "kind": "search", "meta": "", "fillIntoEdit": "", "keyword": "", "isDefault": false},
	}
	return run, stub
}

// Every list of the Browser screens shows the icon the browser's own store has for a row's page, whether
// or not a tab ever showed it, and none where the store has none (#2520).
func TestBrowserListsShowTheIconsTheBrowserKnows(t *testing.T) {
	t.Parallel()
	run, stub := startIconBrowser(t)
	for _, list := range []struct {
		route, params string
		want          map[string]string
	}{
		{"browser.omnibox", `{"query":""}`, map[string]string{
			"https://site.invalid/marked": siteIcon, "https://plain.invalid/marked": "",
			"https://exact.invalid/page": pageIcon, "https://site.invalid/deep": siteIcon, "https://plain.invalid/": ""}},
		{"browser.autocomplete", `{"query":"a"}`, map[string]string{"https://site.invalid/": siteIcon, "https://site.invalid/search?q=a": ""}},
		{"browser.history-query", `{}`, map[string]string{"https://exact.invalid/page": pageIcon, "https://site.invalid/deep": siteIcon, "https://plain.invalid/": ""}},
		{"browser.bookmark-tree", `{}`, map[string]string{"https://site.invalid/marked": siteIcon, "https://plain.invalid/marked": ""}},
		{"browser.top-sites", `{}`, map[string]string{"https://exact.invalid/page": pageIcon, "https://site.invalid/deep": siteIcon, "https://plain.invalid/": ""}},
		{"browser.top-sites-add", `{"url":"https://site.invalid/"}`, map[string]string{"https://site.invalid/": siteIcon}},
	} {
		asked := stub.count("browser.icons")
		out, rerr := browserCall(t, run, run.Person, list.route, list.params)
		if rerr != "" {
			t.Fatalf("%s: %s", list.route, rerr)
		}
		rows := iconRows(t, out)
		for url, icon := range list.want {
			if got, there := rows[url]; !there || got != icon {
				t.Errorf("%s: %s has icon %q (listed: %t), want %q", list.route, url, got, there, icon)
			}
		}
		if n := stub.count("browser.icons") - asked; n != 1 {
			t.Errorf("%s asked for its icons %d times, want one question for the whole list", list.route, n)
		}
	}
}

// What the private window's lists ask says so: the browser then writes nothing (#1692).
func TestBrowserPrivateListsAskForIconsAsPrivate(t *testing.T) {
	t.Parallel()
	run, stub := startIconBrowser(t)
	for _, call := range [][2]string{
		{"browser.omnibox", `{"query":"","profile":"private","private":true}`},
		{"browser.history-query", `{"profile":"private","private":true}`},
		{"browser.autocomplete", `{"query":"a","profile":"private","private":true}`},
	} {
		if _, rerr := browserCall(t, run, run.Person, call[0], call[1]); rerr != "" {
			t.Fatalf("%s: %s", call[0], rerr)
		}
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	asked := 0
	for _, call := range stub.calls {
		if strings.HasPrefix(call, "browser.icons ") {
			asked++
			if !strings.Contains(call, `"profile":"private"`) {
				t.Errorf("a private list asked as any other: %s", call)
			}
		}
	}
	if asked != 3 {
		t.Errorf("three private lists asked %d times", asked)
	}
}

// A store slow to answer never holds the words: the rows come without icons, and the sidebar, which
// follows its list, gets them after.
func TestBrowserRowsNeverWaitForIcons(t *testing.T) {
	t.Parallel()
	run, stub := startIconBrowser(t)
	stub.mu.Lock()
	stub.iconsWait = 1500 * time.Millisecond
	stub.mu.Unlock()
	began := time.Now()
	out, rerr := browserCall(t, run, run.Person, "browser.omnibox", `{"query":"exact"}`)
	if took := time.Since(began); rerr != "" || took > time.Second {
		t.Fatalf("the rows took %s: %s", took, rerr)
	}
	if icon, there := iconRows(t, out)["https://exact.invalid/page"]; !there || icon != "" {
		t.Fatalf("want the row without its icon: %s", out)
	}

	followIcon(t, run, `{"watch":true}`, 5*time.Second)
}

// followIcon follows the sidebar's bookmarks until one that came without its icon has it.
func followIcon(t *testing.T, run *Running, params string, cap time.Duration) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"browser.bookmark-tree","params":`+params+`}`))
	req.Header.Set("Authorization", "Bearer "+run.Person)
	resp, err := (&http.Client{Timeout: cap}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	for _, want := range []string{"", siteIcon} {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatalf("waiting for icon %q: %v", want, err)
		}
		if icon, there := iconRows(t, line)["https://site.invalid/marked"]; !there || icon != want {
			t.Fatalf("want icon %q: %s", want, line)
		}
	}
}

// A browser that starts on a busy Mac answers for icons long after the first lists are drawn. "Not answered yet" is
// never "has none": every list has them once they are there (2026-12-24, his bookmarks had none after a restart).
// 7 seconds is more than the 5 after which it once gave up, and two of them are less than a test may stand still.
func TestBrowserIconsComeHoweverLateTheBrowserIs(t *testing.T) {
	t.Parallel()
	for name, sets := range map[string]func(*stubShell){
		"it answers after 7 seconds":        func(s *stubShell) { s.iconsWait = 7 * time.Second },
		"it refuses first and answers then": func(s *stubShell) { s.iconsRefused = 3 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run, stub := startIconBrowser(t)
			stub.mu.Lock()
			sets(stub)
			stub.mu.Unlock()
			lists := [][3]string{
				{"browser.top-sites", `{}`, "https://exact.invalid/page"},
				{"browser.history-query", `{}`, "https://exact.invalid/page"},
				{"browser.omnibox", `{"query":""}`, "https://site.invalid/marked"},
			}
			out, rerr := browserCall(t, run, run.Person, lists[0][0], lists[0][1])
			if rerr != "" || !strings.Contains(out, `"iconsLate":true`) || iconRows(t, out)[lists[0][2]] != "" {
				t.Fatalf("a list without its icons must say so: %s %s", out, rerr)
			}
			followIcon(t, run, `{"watch":true,"private":true}`, 30*time.Second)
			// Those that are asked once have them at the next question, though the browser is still slow.
			for _, list := range lists {
				for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
					out, rerr := browserCall(t, run, run.Person, list[0], list[1])
					if rerr != "" {
						t.Fatalf("%s: %s", list[0], rerr)
					}
					if iconRows(t, out)[list[2]] != "" && !strings.Contains(out, "iconsLate") {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("%s never had its icons: %s", list[0], out)
					}
				}
			}
		})
	}
}

// A bookmark whose tab showed an icon on another host than its own, where a press or a script took it: the browser's store
// has that icon for the page alone, so the screen notes the page, and the list asks the store for it (2026-12-24, four or
// five of the owner's eleven bookmarks had none after a restart). With the history the note goes.
func TestBrowserBookmarkHasTheIconOfThePageItsTabWasOn(t *testing.T) {
	t.Parallel()
	run, stub := startIconBrowser(t)
	stub.mu.Lock()
	stub.icons["login.plain.invalid"] = pageIcon
	stub.icons["http://localhost:3000/login"] = pageIcon
	stub.bookmarks[0].Items = append(stub.bookmarks[0].Items, stubBookmark{Id: "b3", Title: "Dev", Url: "http://localhost:3000/"})
	stub.mu.Unlock()
	note := func(host, page string) {
		t.Helper()
		if _, rerr := browserCall(t, run, run.Person, "data.set", `{"plugin":"browser","key":"icon-homes/`+host+`","value":"`+page+`"}`); rerr != "" {
			t.Fatal(rerr)
		}
	}
	want := func(when, marked, plain, dev string) {
		t.Helper()
		out, rerr := browserCall(t, run, run.Person, "browser.bookmark-tree", `{}`)
		if rerr != "" {
			t.Fatal(rerr)
		}
		rows := iconRows(t, out)
		for url, icon := range map[string]string{"https://site.invalid/marked": marked, "https://plain.invalid/marked": plain, "http://localhost:3000/": dev} {
			if rows[url] != icon {
				t.Errorf("%s: %s has icon %q, want %q", when, url, rows[url], icon)
			}
		}
	}
	want("nothing noted", siteIcon, "", "")
	note("plain.invalid", "https://login.plain.invalid/")
	note("localhost:3000", "http://localhost:3000/login")
	note("site.invalid", "https://login.plain.invalid/")
	want("noted, and one with an icon of its own keeps that", siteIcon, pageIcon, pageIcon)
	if _, rerr := browserCall(t, run, run.Person, "browser.history-delete", `{"url":"https://login.plain.invalid/in"}`); rerr != "" {
		t.Fatal(rerr)
	}
	want("that page deleted from the history", siteIcon, "", pageIcon)
	clearHistory(t, run, "all")
	want("the history cleared", siteIcon, "", "")
}

// An import brings the source's icons too, once its bookmarks are in the browser: it keeps the icon of
// a page it knows, and drops any other.
func TestBrowserImportBringsTheIconsAfterTheBookmarks(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	profile := filepath.Join(importHomeDir(home), "Google/Chrome/Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	marks := `{"roots":{"bookmark_bar":{"type":"folder","name":"Bar","children":[{"type":"url","name":"Brought","url":"https://brought.invalid/"}]}}}`
	if err := os.WriteFile(filepath.Join(profile, "Bookmarks"), []byte(marks), 0o600); err != nil {
		t.Fatal(err)
	}
	run, stub, _ := startBrowserPackage(t, map[string][]string{"browser": {"HOME=" + home}})
	waitForRoute(t, run, "browser.import-profile")
	if _, rerr := browserCall(t, run, run.Person, "browser.import-profile", `{"source":"chrome","profile":"Default"}`); rerr != "" {
		t.Fatal(rerr)
	}
	for deadline := time.Now().Add(5 * time.Second); !stub.saw("browser.import-run"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the import never asked for the source's icons")
		}
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	added := false
	for _, call := range stub.calls {
		added = added || strings.HasPrefix(call, "browser.bookmark-add ")
		if strings.HasPrefix(call, "browser.import-run ") {
			if !added || !strings.Contains(call, `"kinds":["icons"]`) || !strings.Contains(call, `"source":"chrome"`) {
				t.Fatalf("bookmarks in first: %t, asked: %s", added, call)
			}
		}
	}
}
