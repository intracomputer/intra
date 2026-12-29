package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The folders to offer to somebody who has no project here yet: those Claude has worked in, and the
// repositories in the usual folders. Never one the Mac asks the person about, one behind a link, or a
// part of another.
func TestTheProjectsFoundAreTheFoldersWithWorkInThem(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	month := 30 * 24 * time.Hour
	folder := func(path string, ago time.Duration) {
		t.Helper()
		full := filepath.Join(home, path)
		if err := os.MkdirAll(full, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(full, time.Now().Add(-ago), time.Now().Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	workedIn := func(path string, ago time.Duration) {
		t.Helper()
		folder(path, 0)
		folder(".claude/projects/"+regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(filepath.Join(home, path), "-"), ago)
	}
	folder("Development/atlas/.git", 2*time.Hour)
	folder("Development/old one/.git", 2*month)
	folder("Development/not a repository", 0)
	folder("Development/deep/repository/.git", 0)
	folder("Documents/taxes/.git", 0)
	folder("elsewhere/.git", 0)
	folder("Development/.hidden/.git", 0)
	workedIn("Development/group/site.web", time.Hour)
	folder("Development/group/site.web/.git", month)
	workedIn("Development/group/site.web/server", 0)
	workedIn("Development/old one", 3*month)
	workedIn("notes", 3*time.Hour)
	workedIn("Development", 0)
	workedIn("Documents/letters", 0)
	workedIn("Desktop/draft", 0)
	workedIn("Downloads/thing", 0)
	folder(".claude/projects/"+strings.ReplaceAll(home, "/", "-")+"-gone", 0)
	if err := os.Symlink(filepath.Join(home, "Documents"), filepath.Join(home, "Projects")); err != nil {
		t.Fatal(err)
	}

	h := openAccountsHub(t, home, t.TempDir())
	var out struct {
		Folders []struct {
			Path, Relative string
			Recent         bool
		}
	}
	if err := json.Unmarshal(h.must("projects.found", `{}`), &out); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range out.Folders {
		if one.Path != filepath.Join(home, one.Relative) {
			t.Errorf("%s is said to be at %s", one.Relative, one.Path)
		}
		got = append(got, fmt.Sprintf("%s %v", one.Relative, one.Recent))
	}
	want := "Development/group/site.web true, Development/atlas true, notes true, Development/old one false"
	if strings.Join(got, ", ") != want {
		t.Fatalf("found %s\nwant  %s", strings.Join(got, ", "), want)
	}
	agent := h.run.book.IssueThreadAgent("a-chat")
	if _, refused := contractCaller(t, h.run)(agent, "projects.found", `{}`); refused == nil {
		t.Fatal("an agent was told the person's folders")
	}
}
