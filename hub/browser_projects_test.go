package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type projectTree struct {
	Folders []struct {
		Id, Title, Project string
		Items              []struct{ Id, Title string }
	}
}

// says is each folder the sidebar is told of: its title, whose it is and its pages.
func (tree projectTree) says() string {
	var out []string
	for _, f := range tree.Folders {
		var titles []string
		for _, item := range f.Items {
			titles = append(titles, item.Title)
		}
		out = append(out, fmt.Sprintf("%s[%s]: %s", f.Title, f.Project, strings.Join(titles, ",")))
	}
	return strings.Join(out, "; ")
}

func bookmarkTree(t *testing.T, run *Running) projectTree {
	t.Helper()
	out, rerr := browserCall(t, run, run.Person, "browser.bookmark-tree", `{}`)
	var tree projectTree
	if err := json.Unmarshal([]byte(out), &tree); rerr != "" || err != nil {
		t.Fatalf("bookmark-tree: %s %v %s", rerr, err, out)
	}
	return tree
}

func browserKeys(t *testing.T, run *Running) (set func(key, value string), get func(key string) string) {
	return func(key, value string) {
			t.Helper()
			if _, rerr := browserCall(t, run, run.Person, "data.set", fmt.Sprintf(`{"plugin":"browser","key":%q,"value":%s}`, key, value)); rerr != "" {
				t.Fatal(rerr)
			}
		}, func(key string) string {
			out, _ := browserCall(t, run, run.Person, "data.get", fmt.Sprintf(`{"plugin":"browser","key":%q}`, key))
			return out
		}
}

// The sidebar hears nothing of our own "Projects", empty or not, and all of the person's.
func TestProjectsItselfIsNoFolderOfTheSidebar(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	set, _ := browserKeys(t, run)
	stub.keep(
		stubBookmarkFolder{Id: "mine", Title: "Projects", Parent: "other"},
		stubBookmarkFolder{Id: "p", Title: "Projects"},
		stubBookmarkFolder{Id: "a", Title: "Reading", Parent: "p", Items: []stubBookmark{{"a1", "A", "https://a.example/"}}},
		stubBookmarkFolder{Id: "b", Title: "b", Parent: "p"},
		stubBookmarkFolder{Id: "r", Title: "Reading", Items: []stubBookmark{{"r1", "R", "https://r.example/"}}},
	)
	set("project-folders/work/a", `{"project":"/a","title":"Reading"}`)
	set("project-folders/work/b", `{"project":"/b","title":"b"}`)
	if now, want := bookmarkTree(t, run).says(), "Projects[]: ; Reading[/a]: A; b[/b]: ; Reading[]: R"; now != want {
		t.Errorf("with folders of projects in it\n got %s\nwant %s", now, want)
	}
	set("project-folders/over", `{"id":"p"}`)
	stub.mu.Lock()
	stub.bookmarks = append(stub.bookmarks[:2:2], stub.bookmarks[4:]...)
	stub.mu.Unlock()
	if now, want := bookmarkTree(t, run).says(), "Projects[]: ; Reading[]: R"; now != want {
		t.Errorf("once its last folder is gone\n got %s\nwant %s", now, want)
	}
}
