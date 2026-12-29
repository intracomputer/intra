package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFilesListGivesAsManyEntriesAsAskedFor(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	files := map[string]string{}
	for i := range 620 {
		files[fmt.Sprintf("f%04d.txt", i)] = ""
	}
	writeTree(t, folder, files)
	id := h.thread(folder)
	count := func(params string) (int, bool) {
		var page struct {
			Entries    []any  `json:"entries"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(h.must("files.list", params), &page); err != nil {
			t.Fatal(err)
		}
		return len(page.Entries), page.NextCursor != ""
	}
	if n, more := count(args("threadId", id)); n != 500 || !more {
		t.Fatalf("first page: %d, more %v", n, more)
	}
	if n, more := count(args("threadId", id, "limit", 1000)); n != 620 || more {
		t.Fatalf("limit 1000: %d, more %v", n, more)
	}
}

// searched is what a search finds in the whole folder: while its first walk still runs the answer says so
// (`indexing`), and a caller asks again.
func searched(t *testing.T, h *filesHub, params string) string {
	t.Helper()
	var out string
	eventually(t, "the folder is walked", func() bool {
		out = string(h.must("files.search", params))
		return !strings.Contains(out, `"indexing":true`)
	})
	return out
}

func TestFilesSearchWithNothingTypedListsRecentFilesThenFolders(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	writeTree(t, folder, map[string]string{"committed.txt": "", "src/older.txt": "", "newer.txt": ""})
	git("init", "-q", "-b", "main")
	git("add", "committed.txt")
	git("commit", "-q", "-m", "one")
	for age, path := range []string{"newer.txt", "src/older.txt", "committed.txt"} {
		at := time.Now().Add(-time.Duration(age+1) * time.Hour)
		if err := os.Chtimes(filepath.Join(folder, path), at, at); err != nil {
			t.Fatal(err)
		}
	}
	var found struct {
		Matches []struct {
			Path string `json:"path"`
		} `json:"matches"`
	}
	if err := json.Unmarshal([]byte(searched(t, h, args("threadId", h.thread(folder), "query", ""))), &found); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, match := range found.Matches {
		paths = append(paths, match.Path)
	}
	if want := "committed.txt newer.txt src/older.txt src"; strings.Join(paths, " ") != want {
		t.Fatalf("committed first, then newest, then folders: %q, want %q", paths, want)
	}
}

func TestFilesSearchNamesFoldersLinksAndProjects(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{
		"top.txt": "", "src/deep/inner.txt": "", "public/favicon.svg": "<svg/>",
	})
	if err := os.Symlink("src", filepath.Join(folder, "linked")); err != nil {
		t.Fatal(err)
	}
	id := h.thread(folder)
	link := searched(t, h, args("threadId", id, "query", "linked"))
	if !strings.Contains(link, `"kind":"symlink"`) || !strings.Contains(link, `"targetKind":"directory"`) {
		t.Fatalf("a link to a folder says so: %s", link)
	}
	named := string(h.must("projects.files", args("cwd", folder, "query", "inner")))
	if !strings.Contains(named, `"path":"src/deep/inner.txt"`) {
		t.Fatalf("projects.files by name: %s", named)
	}
	pictures := string(h.must("projects.files", args("cwd", folder, "query", "", "pictures", true)))
	if !strings.Contains(pictures, `"path":"public/favicon.svg"`) || strings.Contains(pictures, "top.txt") || strings.Contains(pictures, `"directory"`) {
		t.Fatalf("projects.files pictures: %s", pictures)
	}
	found := string(h.must("projects.files", args("cwd", folder, "icon", true)))
	want := `{"entries":[{"name":"favicon.svg","kind":"file","size":6,"path":"public/favicon.svg"}]}`
	if found != want {
		t.Fatalf("projects.files icon: %s, want %s", found, want)
	}
}

func TestFilesSearchSeesAFolderSwappedForAnother(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{"src/alpha.txt": "", "new/beta.txt": ""})
	id := h.thread(folder)
	has := func(query, path string) bool {
		out := searched(t, h, args("threadId", id, "query", query))
		return strings.Contains(out, `"path":"`+path+`"`)
	}
	if !has("alpha", "src/alpha.txt") || !has("beta", "new/beta.txt") {
		t.Fatal("files.search did not find both")
	}
	for _, move := range [][2]string{{"src", "old"}, {"new", "src"}} {
		if err := os.Rename(filepath.Join(folder, move[0]), filepath.Join(folder, move[1])); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "each folder is found with what it now holds", func() bool {
		return has("beta", "src/beta.txt") && has("alpha", "old/alpha.txt") && !has("alpha", "src/alpha.txt")
	})
}

func TestFilesSearchSeesTheOpenedFolderReplaced(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	base := t.TempDir()
	folder := filepath.Join(base, "proj")
	writeTree(t, base, map[string]string{"proj/alpha.txt": "", "proj.new/beta.txt": ""})
	id := h.thread(folder)
	has := func(query string) bool {
		out := searched(t, h, args("threadId", id, "query", query))
		return strings.Contains(out, `"path":"`+query+`.txt"`)
	}
	if !has("alpha") {
		t.Fatal("files.search did not find alpha")
	}
	for _, move := range [][2]string{{"proj", "proj.old"}, {"proj.new", "proj"}} {
		if err := os.Rename(filepath.Join(base, move[0]), filepath.Join(base, move[1])); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the new folder is what is searched", func() bool {
		return has("beta") && !has("alpha")
	})
}

func TestFilesSearchLeavesOutLinksThatLeaveTheFolder(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	base := t.TempDir()
	folder := filepath.Join(base, "proj")
	writeTree(t, base, map[string]string{"proj/link-home.txt": "", "outside.txt": ""})
	for name, to := range map[string]string{"link-out": "../outside.txt", "link-in": "link-home.txt", "link-gone": "nowhere"} {
		if err := os.Symlink(to, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	id := h.thread(folder)
	out := searched(t, h, args("threadId", id, "query", "link"))
	if !strings.Contains(out, `"path":"link-in"`) || strings.Contains(out, "link-out") || strings.Contains(out, "link-gone") {
		t.Fatalf("only a link that stays inside is offered: %s", out)
	}
}

func TestFilesWatchIsNotFloodedByAnIgnoredFolder(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{".gitignore": "node_modules/\n"})
	gitRun(t, folder, "init", "-q")
	id := h.thread(folder)

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "files.watch", "params": map[string]any{"threadId": id, "watch": true}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	until := func(path string) (resyncs int) {
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				t.Fatalf("files.watch read: %v", err)
			}
			var msg struct {
				Method string `json:"method"`
				Params struct {
					Data struct {
						ResyncRequired bool `json:"resyncRequired"`
						Changes        []struct {
							Path string `json:"path"`
						} `json:"changes"`
					} `json:"data"`
				} `json:"params"`
			}
			if json.Unmarshal(line, &msg) != nil || msg.Method != "event" {
				continue
			}
			if msg.Params.Data.ResyncRequired {
				resyncs++
			}
			for _, c := range msg.Params.Data.Changes {
				if c.Path == path {
					return resyncs
				}
			}
		}
	}
	writeTree(t, folder, map[string]string{"first.txt": ""})
	until("first.txt")
	installed := map[string]string{}
	for i := range 9000 {
		installed[fmt.Sprintf("node_modules/p%d/f%d.js", i%30, i)] = ""
	}
	writeTree(t, folder, installed)
	writeTree(t, folder, map[string]string{"after.txt": ""})
	if n := until("after.txt"); n != 0 {
		t.Fatalf("an install in an ignored folder asked the screen to read the tree again %d times", n)
	}
}
