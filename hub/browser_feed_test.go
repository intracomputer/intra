package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// startBrowserPackage is a hub serving the real Browser plug-in beside the
// attached stub shell: the package's program answers the routes it claims and
// the shell the rest.
func startBrowserPackage(t *testing.T, env map[string][]string) (*Running, *stubShell, string) {
	t.Helper()
	return startBrowserPackageAt(t, t.TempDir(), env)
}

func startBrowserPackageAt(t *testing.T, root string, env map[string][]string) (*Running, *stubShell, string) {
	t.Helper()
	plugins := browserPackageBundle(t)
	run, stub := startBrowserStubWith(t, plugins, root, false, env)
	return run, stub, root
}

func browserData(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "browser", "data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The Browser package shapes bounded, ready-to-draw windows: the House never
// receives the whole history or bookmark store (issue #507), and the
// shell never answers the feed routes.
func TestBrowserFeedShapesBoundedWindows(t *testing.T) {
	t.Parallel()
	run, stub, root := startBrowserPackage(t, nil)
	waitForRoute(t, run, "browser.omnibox")
	var first []stubBookmark
	for i := 0; i < 30; i++ {
		first = append(first, stubBookmark{Id: fmt.Sprintf("a%d", i), Title: fmt.Sprintf("Alpha bookmark %02d", i), Url: fmt.Sprintf("https://alpha.invalid/%02d", i)})
	}
	second := []stubBookmark{{Id: "b0", Title: "Beta", Url: "https://beta.invalid/0"}, {Id: "b1", Title: "Beta", Url: "https://beta.invalid/1"}}
	stub.mu.Lock()
	stub.bookmarks = []stubBookmarkFolder{{Id: "f1", Title: "First", Items: first}, {Id: "f2", Title: "Second", Items: second}}
	for i := 0; i < 300; i++ {
		stub.visited = append(stub.visited, stubPage{fmt.Sprintf("https://site%03d.invalid/page", i), fmt.Sprintf("Synthetic page %03d", i), int64(1000 + i), 1})
	}
	stub.mu.Unlock()
	// A queued imported bookmark overlay is served by the tree too.
	pending := `{"folders":[{"id":"imp","title":"Imported","items":[{"title":"Pending","url":"https://pending.invalid/"}]}]}`
	if err := os.WriteFile(filepath.Join(browserData(t, root), "bookmarks-pending-import.json"), []byte(pending), 0o600); err != nil {
		t.Fatal(err)
	}

	// Bookmark tree: folder/item caps, counts over the whole store, pending merged.
	out, rerr := browserCall(t, run, run.Person, "browser.bookmark-tree", `{"folderLimit":1,"itemLimit":3}`)
	if rerr != "" {
		t.Fatalf("bookmark-tree: %s", rerr)
	}
	var tree struct {
		Folders []struct {
			Title     string                        `json:"title"`
			ItemCount int64                         `json:"itemCount"`
			Items     []struct{ Title, Url string } `json:"items"`
		} `json:"folders"`
		TotalFolders int64 `json:"totalFolders"`
		TotalItems   int64 `json:"totalItems"`
	}
	if err := json.Unmarshal([]byte(out), &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Folders) != 1 || len(tree.Folders[0].Items) != 3 || tree.Folders[0].ItemCount != 30 ||
		tree.TotalFolders != 3 || tree.TotalItems != 33 {
		t.Fatalf("bookmark-tree not bounded/merged: %s", out)
	}
	// Expanding opens the folder page further but still capped.
	out, rerr = browserCall(t, run, run.Person, "browser.bookmark-tree", `{"folderLimit":1,"itemLimit":3,"expanded":["f1"],"expandedLimit":5}`)
	if rerr != "" || !strings.Contains(out, `"title":"Alpha bookmark 04"`) || strings.Contains(out, `"title":"Alpha bookmark 05"`) {
		t.Fatalf("bookmark-tree expanded window: %s %s", out, rerr)
	}

	// A folder in a folder names the one it is in, the nearest that is shown.
	stub.mu.Lock()
	flat := stub.bookmarks
	stub.bookmarks = []stubBookmarkFolder{flat[0], {Id: "f3", Title: "Inside", Parent: "f1"}, {Id: "f4", Title: "Deeper", Parent: "f3"}, flat[1]}
	stub.mu.Unlock()
	stub.notifyBookmarks()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out, rerr = browserCall(t, run, run.Person, "browser.bookmark-tree", `{}`)
		var nested struct {
			Folders []struct{ Id, ParentId string }
		}
		if err := json.Unmarshal([]byte(out), &nested); err != nil {
			t.Fatalf("%s: %v", rerr, err)
		}
		in := map[string]string{}
		for _, f := range nested.Folders {
			in[f.Id] = f.ParentId
		}
		if in["f3"] == "f1" && in["f4"] == "f3" && in["f1"] == "" && in["f2"] == "" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("bookmark-tree does not say which folder a folder is in: %s", out)
		}
	}
	stub.mu.Lock()
	stub.bookmarks = flat
	stub.mu.Unlock()
	stub.notifyBookmarks()

	// Omnibox: bounded rows over tabs, bookmarks (including imported overlay) and history.
	out, rerr = browserCall(t, run, run.Person, "browser.omnibox", `{"query":"alpha","limit":4}`)
	if rerr != "" {
		t.Fatalf("omnibox: %s", rerr)
	}
	var omni struct {
		Rows  []struct{ Kind, Title, Url string } `json:"rows"`
		Exact bool                                `json:"exact"`
	}
	if err := json.Unmarshal([]byte(out), &omni); err != nil {
		t.Fatal(err)
	}
	if len(omni.Rows) != 4 || omni.Rows[0].Kind != "bookmark" {
		t.Fatalf("omnibox not bounded/ranked: %s", out)
	}
	if out, rerr := browserCall(t, run, run.Person, "browser.omnibox", `{"query":"pending","limit":10}`); rerr != "" || !strings.Contains(out, `"url":"https://pending.invalid/"`) {
		t.Fatalf("omnibox pending bookmark: %s %s", out, rerr)
	}
	// Its history rows are the browser's, the newest of those that match and never a page twice.
	out, rerr = browserCall(t, run, run.Person, "browser.omnibox", `{"query":"synthetic page 29","limit":3}`)
	if rerr != "" || strings.Count(out, `"kind":"history"`) != 3 || !strings.Contains(out, "site299") || !strings.Contains(out, "site297") {
		t.Fatalf("omnibox history: %s %s", out, rerr)
	}
	out, rerr = browserCall(t, run, run.Person, "browser.omnibox", `{"query":"https://site007.invalid/page"}`)
	if rerr != "" || !strings.Contains(out, `"exact":true`) {
		t.Fatalf("omnibox exact page: %s %s", out, rerr)
	}
	for _, route := range []string{"browser.omnibox", "browser.bookmark-tree"} {
		if stub.saw(route) {
			t.Fatalf("%s reached the shell instead of the package", route)
		}
	}
}

// The Browser sidebar follows the star: browser.bookmark-tree watched streams
// the shaped window from the package and re-shapes it after each change of the
// browser's store, so a bookmark added outside the hub (Chromium's own star)
// reaches the House live (#548).
func TestBrowserBookmarkTreeWatchFollowsTheStore(t *testing.T) {
	t.Parallel()
	run, stub, _ := startBrowserPackage(t, nil)
	waitForRoute(t, run, "browser.bookmark-tree")
	stub.mu.Lock()
	stub.bookmarks = []stubBookmarkFolder{{Id: "bookmarks", Title: "Bookmarks", Items: []stubBookmark{}}}
	stub.mu.Unlock()

	req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"browser.bookmark-tree","params":{"watch":true,"itemLimit":5}}`))
	req.Header.Set("Authorization", "Bearer "+run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("content-type"), ndjson) {
		t.Fatalf("content-type %q, want a stream", resp.Header.Get("content-type"))
	}
	lines := bufio.NewReader(resp.Body)
	next := func() (string, string) {
		t.Helper()
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatalf("reading the watched tree: %v", err)
		}
		var msg struct {
			Method string `json:"method"`
			Params struct {
				Event string          `json:"event"`
				Data  json.RawMessage `json:"data"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("watched tree line %q: %v", line, err)
		}
		return msg.Params.Event, string(msg.Params.Data)
	}
	if event, data := next(); event != "snapshot" || strings.Contains(data, "Starred") {
		t.Fatalf("first watched tree event %q: %s", event, data)
	}
	// The star writes the browser's store, not the hub: the watch must still hear it.
	if _, rerr := browserCall(t, run, run.Person, "browser.bookmark-add", `{"folderId":"bookmarks","title":"Starred","url":"https://starred.invalid/"}`); rerr != "" {
		t.Fatalf("bookmark-add: %s", rerr)
	}
	if event, data := next(); event != "bookmarks.changed" || !strings.Contains(data, `"title":"Starred"`) {
		t.Fatalf("watched tree change %q: %s", event, data)
	}
}

// Several bookmarks are added, moved and removed with one call, in their order (#2570).
func TestSeveralBookmarksChangeWithOneCall(t *testing.T) {
	t.Parallel()
	run, stub, _ := startBrowserPackageAt(t, t.TempDir(), nil)
	waitForRoute(t, run, "browser.bookmark-add")
	stub.mu.Lock()
	stub.bookmarks = []stubBookmarkFolder{{Id: "one", Title: "One", Items: []stubBookmark{}}, {Id: "two", Title: "Two", Items: []stubBookmark{}}}
	stub.mu.Unlock()
	call := func(route, input string) string {
		t.Helper()
		out, rerr := browserCall(t, run, run.Person, route, input)
		if rerr != "" {
			t.Fatalf("%s: %s", route, rerr)
		}
		return string(out)
	}
	titles := func(folder int) string {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		all := []string{}
		for _, item := range stub.bookmarks[folder].Items {
			all = append(all, item.Title)
		}
		return strings.Join(all, " ")
	}
	var added struct {
		Bookmark struct{ Id string }
		Also     []struct{ Id string }
	}
	out := call("browser.bookmark-add", `{"folderId":"one","title":"A","url":"https://a.invalid/","also":[{"title":"B","url":"https://b.invalid/"},{"title":"C","url":"https://c.invalid/"}]}`)
	if err := json.Unmarshal([]byte(out), &added); err != nil || len(added.Also) != 2 || titles(0) != "A B C" {
		t.Fatalf("added %s (%v), the folder has %q", out, err, titles(0))
	}
	out = call("browser.bookmark-move", fmt.Sprintf(`{"bookmarkId":%q,"folderId":"two","index":0,"also":[{"bookmarkId":%q,"index":1}]}`, added.Bookmark.Id, added.Also[1].Id))
	if !strings.Contains(out, "true") || titles(0) != "B" || titles(1) != "A C" {
		t.Fatalf("moved %s: %q and %q", out, titles(0), titles(1))
	}
	out = call("browser.bookmark-remove", fmt.Sprintf(`{"bookmarkId":%q,"also":[%q,"gone"]}`, added.Bookmark.Id, added.Also[1].Id))
	if !strings.Contains(out, "false") || titles(1) != "" {
		t.Fatalf("removed %s with one that is not there: %q", out, titles(1))
	}
}

// The browser's files kept at the hub root by earlier hubs move once into the
// Browser plug-in's data, where its program reads them: the imported spaces and the pending bookmark import all survive the move. The
// icon list the browser's own store replaced (#2520) is gone from both places.
func TestBrowserDataMovesUnderTheBrowserPackage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("spaces.json", `{"spaces":[{"id":"arc-work","title":"Work","source":"arc","profile":"Default","pins":[{"id":"p1","title":"Mail","url":"https://mail.invalid/"}]}]}`)
	write("bookmarks-pending-import.json", `{"folders":[{"id":"imp","title":"Imported","items":[{"title":"Queued","url":"https://queued.invalid/"}]}]}`)
	write("favicon-cache.json", `{}`)

	run, stub, _ := startBrowserPackageAt(t, root, nil)
	waitForRoute(t, run, "browser.spaces")

	dir := filepath.Join(root, "browser", "data")
	for _, at := range []string{root, dir} {
		if _, err := os.Stat(filepath.Join(at, "favicon-cache.json")); !os.IsNotExist(err) {
			t.Fatalf("the old icon list is still in %s: %v", at, err)
		}
	}
	for _, name := range []string{"spaces.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s did not move under the Browser's data: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("%s is still at the hub root: %v", name, err)
		}
	}
	// The queued import was drained on attach from its moved file; had it not
	// moved, the old copy would still sit at the root.
	if _, err := os.Stat(filepath.Join(root, "bookmarks-pending-import.json")); !os.IsNotExist(err) {
		t.Fatalf("bookmarks-pending-import.json is still at the hub root: %v", err)
	}
	// The spaces route is the package's: it reads the moved file, answers its
	// spaces and deduped pinned rows, and never reaches the shell.
	out, rerr := browserCall(t, run, run.Person, "browser.spaces", `{}`)
	var spacesOut struct {
		Spaces []struct {
			Id    string `json:"id"`
			Title string `json:"title"`
			Pins  []struct {
				Url string `json:"url"`
			} `json:"pins"`
		} `json:"spaces"`
		Pinned []struct {
			Url string `json:"url"`
		} `json:"pinned"`
	}
	if rerr != "" || json.Unmarshal([]byte(out), &spacesOut) != nil || len(spacesOut.Spaces) != 1 ||
		spacesOut.Spaces[0].Title != "Work" || len(spacesOut.Spaces[0].Pins) != 1 ||
		len(spacesOut.Pinned) != 1 || spacesOut.Pinned[0].Url != "https://mail.invalid/" {
		t.Fatalf("moved spaces not read: %s %s", out, rerr)
	}
	if stub.saw("browser.spaces") {
		t.Fatal("browser.spaces reached the shell instead of the package")
	}
	// The queued import drains in the background on attach; its row
	// reaches the tree once it lands.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		out, rerr := browserCall(t, run, run.Person, "browser.bookmark-tree", `{}`)
		if rerr == "" && strings.Contains(out, "https://queued.invalid/") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("moved pending bookmarks not read: %s %s", out, rerr)
		}
	}
}

func TestBrowserImportListDetectsProfilesLocally(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	run, stub, _ := startBrowserPackage(t, map[string][]string{"browser": {"HOME=" + home}})
	waitForRoute(t, run, "browser.import-list")
	homeDir := home
	if runtime.GOOS == "darwin" {
		homeDir = filepath.Join(home, "Library", "Application Support")
	} else {
		homeDir = filepath.Join(home, ".config")
	}
	profile := filepath.Join(homeDir, "Google/Chrome/Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "Bookmarks"), []byte(`{"roots":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, rerr := browserCall(t, run, run.Person, "browser.import-list", `{}`)
	// Exactly the synthetic profile: only its Bookmarks file exists, so a scan
	// that reached the person's real home would list more (or other flags).
	if rerr != "" || strings.Count(out, `"id":`) != 1 || !strings.Contains(out, `"id":"chrome"`) ||
		!strings.Contains(out, `"profile":"Default"`) || !strings.Contains(out, `"bookmarks":true`) ||
		!strings.Contains(out, `"history":false`) || !strings.Contains(out, `"passwords":false`) {
		t.Fatalf("import-list local detection: %s %s", out, rerr)
	}
	if stub.saw("browser.import-list") {
		t.Fatal("browser.import-list reached the shell instead of the package")
	}
	// A plain agent may not list installable sources: it is the person's route.
	if _, rerr := browserCall(t, run, run.book.IssueAgent(), "browser.import-list", `{}`); !strings.Contains(rerr, "-32003") {
		t.Fatalf("agent import-list: %s", rerr)
	}
}
