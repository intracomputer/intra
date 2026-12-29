package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	browsers "intra/contract/generated/browser"
)

// The import routes are the Browser package's own now: this program answers
// browser.import-sources, browser.import-profile and
// browser.extensions, behind the person-only rule it keeps itself. Every
// fixture here is synthetic and built in a temp folder; no test reads the
// person's own tree, a real cookie store or the real Keychain.

// importRouteNames are every import and cookie route the browser set holds.
func importRouteNames() []string {
	return []string{
		browsers.RouteBrowserImportSources,
		browsers.RouteBrowserImportProfile,
		browsers.RouteBrowserImportList,
		browsers.RouteBrowserImportRun,
		browsers.RouteBrowserExtensions,
	}
}

// movedImportRoutes are the three that landed in this package now: their refusal is the
// package's own person-only rule, not only the hub's reserved-set rule.
var movedImportRoutes = []string{
	browsers.RouteBrowserImportSources,
	browsers.RouteBrowserImportProfile,
	browsers.RouteBrowserExtensions,
}

// TestTheImportRoutesAreThePersonsAlone: an agent (plain and granted the browser routes) and
// another plug-in granted browser.read and browser.control are refused on every import and
// cookie route, nothing is read or written for them, and the three routes that landed here are
// refused by the package itself.
func TestTheImportRoutesAreThePersonsAlone(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStub(t)
	other := otherBrowserPluginToken(t, run)
	for _, name := range importRouteNames() {
		route := run.Hub.Registry.Route(name)
		if route.Agents {
			t.Fatalf("%s is listed to agents", name)
		}
		before, _ := os.ReadDir(run.browserData())
		for _, caller := range []struct{ name, token string }{
			{"a plain agent", run.book.IssueAgent()},
			{"a browser agent", run.book.IssueBrowserAgent()},
			{"another plug-in with browser control", other},
			{"no token", ""},
		} {
			_, rerr := browserCall(t, run, caller.token, name, `{"source":"chrome","profile":"Default","confirmed":true}`)
			if !strings.Contains(rerr, "-32003") {
				t.Fatalf("%s calling %s: %s", caller.name, name, rerr)
			}
		}
		if after, _ := os.ReadDir(run.browserData()); len(after) != len(before) {
			t.Fatalf("%s wrote into the Browser's data for a refused caller", name)
		}
	}
	for _, name := range movedImportRoutes {
		_, rerr := browserCall(t, run, other, name, `{"source":"chrome","profile":"Default","confirmed":true}`)
		if !strings.Contains(rerr, "only the person may") {
			t.Fatalf("%s refusal is not the package's: %s", name, rerr)
		}
	}
}

// TestImportProfileQueuesBeforeTheBrowserAttaches: the first run's import, pressed before the
// shell has attached its browser, queues its bookmarks rather than dropping them; once the
// browser attaches every imported bookmark lands exactly once, and the import's extension list
// and source preview answer from the package.
func TestImportProfileQueuesBeforeTheBrowserAttaches(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	profile := filepath.Join(importHomeDir(home), "Google/Chrome/Default")
	longTitle := "Long Title " + strings.Repeat("a very long bookmark title that keeps going ", 6)
	want := map[string]string{}
	together := func(name string, n int) map[string]any {
		children := []any{}
		for i := 0; i < n; i++ {
			url := fmt.Sprintf("https://%s.invalid/%s/%03d", name, name, i)
			title := fmt.Sprintf("%s bookmark %03d", name, i)
			want[url] = title
			children = append(children, map[string]any{"type": "url", "name": title, "url": url})
		}
		return map[string]any{"type": "folder", "name": name, "children": children}
	}
	doc := map[string]any{"roots": map[string]any{"bookmark_bar": map[string]any{
		"type": "folder", "name": "Bookmarks bar", "children": []any{
			map[string]any{"type": "url", "name": longTitle, "url": "https://root.invalid/bookmark"},
			together("Folder One", 120),
			together("Outer Folder", 120),
			map[string]any{"type": "folder", "name": "Empty Folder", "children": []any{}},
		}}}}
	want["https://root.invalid/bookmark"] = longTitle
	rawDoc, _ := json.Marshal(doc)
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(profile, "Bookmarks")
	if err := os.WriteFile(source, rawDoc, 0o600); err != nil {
		t.Fatal(err)
	}
	before := sha256.Sum256(rawDoc)
	if err := os.MkdirAll(filepath.Join(profile, "Extensions/aaaa/1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "Extensions/aaaa/1.0/manifest.json"),
		[]byte(`{"name":"Plain extension","version":"1.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	run := startBrowserPrograms(t, browserPackageBundle(t), t.TempDir(), map[string][]string{
		"browser": {"HOME=" + home},
	})
	waitForRoute(t, run, browsers.RouteBrowserImportProfile)
	pending := filepath.Join(run.browserData(), "bookmarks-pending-import.json")

	// No browser is attached: the import succeeds by queueing, and says how many
	// bookmarks it took in.
	result, rerr := browserCall(t, run, run.Person, browsers.RouteBrowserImportProfile,
		`{"source":"chrome","profile":"Default"}`)
	if rerr != "" {
		t.Fatalf("import before attach failed (%s); the bookmarks must queue, not drop", rerr)
	}
	var imported struct {
		Imported           int64 `json:"imported"`
		ExtensionsImported int64 `json:"extensionsImported"`
	}
	if err := json.Unmarshal([]byte(result), &imported); err != nil || imported.Imported != int64(len(want)) {
		t.Fatalf("import before attach: %s (%v), want imported %d", result, err, len(want))
	}
	if imported.ExtensionsImported != 1 {
		t.Fatalf("extensions imported: %s", result)
	}
	if !pendingStat(pending) {
		t.Fatal("the import did not queue its bookmarks")
	}

	// The extension list and the source preview answer from the package, counts
	// only, and the source profile is never touched.
	if out, rerr := browserCall(t, run, run.Person, browsers.RouteBrowserExtensions, `{}`); rerr != "" ||
		!strings.Contains(out, `"storeId":"aaaa"`) || !strings.Contains(out, `"name":"Plain extension"`) {
		t.Fatalf("imported extensions: %s %s", out, rerr)
	}
	if out, rerr := browserCall(t, run, run.Person, browsers.RouteBrowserImportSources, `{}`); rerr != "" ||
		strings.Count(out, `"source":"`) != 1 || !strings.Contains(out, `"source":"chrome"`) ||
		!strings.Contains(out, fmt.Sprintf(`"bookmarks":%d`, len(want))) {
		t.Fatalf("import sources: %s %s", out, rerr)
	}

	// The browser attaches now; the queue drains on the next browser call.
	attachStubShell(t, run, false)
	type folderView struct {
		Title string `json:"title"`
		Items []struct {
			Title string `json:"title"`
			Url   string `json:"url"`
		} `json:"items"`
	}
	var folders []folderView
	deadline := time.Now().Add(20 * time.Second)
	for {
		out, rerr := browserCall(t, run, run.Person, browsers.RouteBrowserBookmarks, `{}`)
		if rerr == "" {
			var snap struct {
				Folders []folderView `json:"folders"`
			}
			if err := json.Unmarshal([]byte(out), &snap); err == nil {
				folders = snap.Folders
				total := 0
				for _, f := range folders {
					total += len(f.Items)
				}
				if total == len(want) && !pendingStat(pending) {
					break
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("queued bookmarks never fully landed after attach (pending exists: %v)", pendingStat(pending))
		}
		time.Sleep(10 * time.Millisecond)
	}

	seen := map[string]int{}
	titles := map[string]string{}
	folderTitles := map[string]bool{}
	for _, f := range folders {
		folderTitles[f.Title] = true
		for _, item := range f.Items {
			seen[item.Url]++
			titles[item.Url] = item.Title
		}
	}
	for url, title := range want {
		if seen[url] != 1 {
			t.Fatalf("%s landed %d times, want once", url, seen[url])
		}
		if titles[url] != title {
			t.Fatalf("%s landed as %q, want %q", url, titles[url], title)
		}
	}
	for _, folder := range []string{"Folder One", "Outer Folder"} {
		if !folderTitles[folder] {
			t.Fatalf("folder %q missing after attach: %v", folder, folderTitles)
		}
	}
	if after, err := os.ReadFile(source); err != nil || sha256.Sum256(after) != before {
		t.Fatalf("the source profile's Bookmarks changed: %v", err)
	}
}

// TestTheOldHubBookmarksAreCopiedOnce: the hub's own bookmark store, kept beside its root
// until the browser became the one bookmark store, is still copied into the browser once — by
// the package now — and the old file is left byte for byte.
func TestTheOldHubBookmarksAreCopiedOnce(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	legacy := `{"folders":[
		{"id":"bookmarks","title":"Bookmarks","items":[
			{"id":"b1","title":"Aside","url":"https://aside.example/"},
			{"id":"b2","title":"Easings","url":"https://easings.co/"}]},
		{"id":"design","title":"Design refs","items":[
			{"id":"b3","title":"Mobbin","url":"https://mobbin.example/"}]},
		{"id":"empty","title":"Empty","items":[]}]}`
	if err := os.WriteFile(filepath.Join(root, "bookmarks.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	run := startBrowserPrograms(t, browserPackageBundle(t), root, nil)
	waitForRoute(t, run, browsers.RouteBrowserBookmarkTree)
	stub := attachStubShell(t, run, false)
	deadline := time.Now().Add(20 * time.Second)
	for {
		browserCall(t, run, run.Person, browsers.RouteBrowserBookmarks, `{}`)
		if folders, items := stubBookmarkCount(stub); folders == 3 && items == 3 && pendingStat(filepath.Join(root, "bookmarks-copied.json")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the old store was not copied: %d folders", stubBookmarkFolders(stub))
		}
		time.Sleep(10 * time.Millisecond)
	}
	raw, err := os.ReadFile(filepath.Join(root, "bookmarks-copied.json"))
	if err != nil || !strings.Contains(string(raw), `"bookmarks":3`) {
		t.Fatalf("marker: %s %v", raw, err)
	}
	after, err := os.ReadFile(filepath.Join(root, "bookmarks.json"))
	if err != nil || string(after) != legacy {
		t.Fatalf("the old store changed: %v", err)
	}
	// A later call adds nothing: the marker skips it, and the browser's add dedupes anyway.
	for i := 0; i < 3; i++ {
		browserCall(t, run, run.Person, browsers.RouteBrowserBookmarks, `{}`)
		time.Sleep(10 * time.Millisecond)
	}
	if folders, items := stubBookmarkCount(stub); folders != 3 || items != 3 {
		t.Fatalf("a second copy duplicated: %d folders, %d items", folders, items)
	}
}

func stubBookmarkFolders(shell *stubShell) int {
	shell.mu.Lock()
	defer shell.mu.Unlock()
	return len(shell.bookmarks)
}

func stubBookmarkCount(shell *stubShell) (folders, items int) {
	shell.mu.Lock()
	defer shell.mu.Unlock()
	for _, f := range shell.bookmarks {
		folders++
		items += len(f.Items)
	}
	return folders, items
}

func pendingStat(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// importHomeDir is where detection looks, given a program's HOME.
func importHomeDir(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support")
	}
	return filepath.Join(home, ".config")
}

// TestImportProfileOfAHistoryOnlyProfile: a profile that keeps only history (Helium's does)
// still imports it into the browser's own history, without the pages never visited or never shown, and its
// missing Bookmarks file is no bookmarks at all; a Bookmarks file that is there but empty is a
// plain refusal that changes nothing.
func TestImportProfileOfAHistoryOnlyProfile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	profile := filepath.Join(importHomeDir(home), "Helium/User Data/Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(profile, "History")
	sql := `CREATE TABLE urls (id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER DEFAULT 0, last_visit_time INTEGER NOT NULL, hidden INTEGER DEFAULT 0);
		INSERT INTO urls (url, title, visit_count, last_visit_time, hidden) VALUES
		('https://one.invalid/', 'One', 2, 13300000000000000, 0), ('https://two.invalid/', '', 1, 13300000001000000, 0),
		('https://marked.invalid/', 'Only a bookmark', 0, 0, 0), ('https://redirect.invalid/', '', 1, 13300000000000000, 1);`
	if out, err := exec.Command("/usr/bin/sqlite3", history, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 fixture: %v: %s", err, out)
	}
	run := startBrowserPrograms(t, browserPackageBundle(t), t.TempDir(), map[string][]string{
		"browser": {"HOME=" + home},
	})
	stub := attachStubShell(t, run, false)
	waitForRoute(t, run, browsers.RouteBrowserImportProfile)

	result, rerr := browserCall(t, run, run.Person, browsers.RouteBrowserImportProfile,
		`{"source":"helium","profile":"Default"}`)
	if rerr != "" {
		t.Fatalf("a history-only profile was refused: %s", rerr)
	}
	var imported struct {
		Imported        int64 `json:"imported"`
		HistoryImported int64 `json:"historyImported"`
	}
	if err := json.Unmarshal([]byte(result), &imported); err != nil || imported.HistoryImported != 2 || imported.Imported != 0 {
		t.Fatalf("history-only import: %s (%v)", result, err)
	}
	stub.mu.Lock()
	visited := slices.Clone(stub.visited)
	stub.mu.Unlock()
	if want := []stubPage{{"https://one.invalid/", "One", 1655526400000, 2}, {"https://two.invalid/", "https://two.invalid/", 1655526401000, 1}}; !slices.Equal(visited, want) {
		t.Fatalf("the browser's history is %v, want %v", visited, want)
	}

	// A Bookmarks file that is there but empty is a plain refusal, and the source profile's
	// history is not read for it.
	if err := os.WriteFile(filepath.Join(profile, "Bookmarks"), []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, rerr := browserCall(t, run, run.Person, browsers.RouteBrowserImportProfile,
		`{"source":"helium","profile":"Default"}`); !strings.Contains(rerr, "-32602") ||
		!strings.Contains(rerr, "bookmarks file is empty") {
		t.Fatalf("an empty Bookmarks file: %s", rerr)
	}
}
