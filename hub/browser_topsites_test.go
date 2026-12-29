package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// New Tab's row through the Browser package: the person's added sites first, then
// history ranked by host, recent visits weighing more; a removed site stays
// off until added again. The shell never answers these: the package's program does.
func TestBrowserPackageServesTopSites(t *testing.T) {
	t.Parallel()
	plugins := browserPackageBundle(t)
	root := t.TempDir()
	now := time.Now().UnixMilli()
	day := int64(24 * 60 * 60 * 1000)
	visited := []stubPage{
		{"https://mail.example.com/inbox", "Inbox - Example Mail", now - day, 40},
		{"https://mail.example.com/sent", "Sent", now - 2*day, 3},
		{"https://www.figma.example/files", "Figma", now - day, 20},
		{"https://cal.example.org/", "", now - 3*day, 5},
		{"https://old.example.net/", "Old", now - 200*day, 900},
		{"file:///etc/hosts", "hosts", now, 99},
	}
	run, shell := startBrowserStubWith(t, plugins, root, false, nil)
	shell.mu.Lock()
	shell.visited = visited
	shell.mu.Unlock()
	waitForRoute(t, run, "browser.top-sites")

	row := func(method, params string) string {
		t.Helper()
		got, rerr := browserCall(t, run, run.Person, method, params)
		if rerr != "" {
			t.Fatalf("%s: %s", method, rerr)
		}
		var out struct {
			Sites []struct {
				Url   string `json:"url"`
				Title string `json:"title"`
				Host  string `json:"host"`
				Added bool   `json:"added"`
			} `json:"sites"`
		}
		if err := json.Unmarshal([]byte(got), &out); err != nil {
			t.Fatalf("%s: %s (%v)", method, got, err)
		}
		var parts []string
		for _, s := range out.Sites {
			mark := ""
			if s.Added {
				mark = "+"
			}
			parts = append(parts, fmt.Sprintf("%s%s=%s", mark, s.Host, s.Title))
		}
		return strings.Join(parts, " ")
	}

	if got, want := row("browser.top-sites", `{}`), "mail.example.com=Example Mail figma.example=Figma cal.example.org=cal.example.org"; got != want {
		t.Fatalf("top-sites from history:\n got %s\nwant %s", got, want)
	}
	if got, want := row("browser.top-sites-add", `{"url":"github.com","title":"GitHub"}`), "+github.com=GitHub mail.example.com=Example Mail figma.example=Figma cal.example.org=cal.example.org"; got != want {
		t.Fatalf("after add:\n got %s\nwant %s", got, want)
	}
	if got, want := row("browser.top-sites-remove", `{"url":"https://mail.example.com/inbox"}`), "+github.com=GitHub figma.example=Figma cal.example.org=cal.example.org"; got != want {
		t.Fatalf("after removing a visited site:\n got %s\nwant %s", got, want)
	}
	if got, want := row("browser.top-sites", `{"limit":2}`), "+github.com=GitHub figma.example=Figma"; got != want {
		t.Fatalf("limit 2:\n got %s\nwant %s", got, want)
	}
	if got, want := row("browser.top-sites-remove", `{"url":"https://github.com"}`), "figma.example=Figma cal.example.org=cal.example.org"; got != want {
		t.Fatalf("after removing an added site:\n got %s\nwant %s", got, want)
	}
	if got, want := row("browser.top-sites-add", `{"url":"https://mail.example.com/"}`), "+mail.example.com=mail.example.com figma.example=Figma cal.example.org=cal.example.org"; got != want {
		t.Fatalf("re-adding a removed site:\n got %s\nwant %s", got, want)
	}
	if _, rerr := browserCall(t, run, run.Person, "browser.top-sites-add", `{"url":"javascript:alert(1)"}`); rerr == "" {
		t.Fatal("top-sites-add took a non-http address")
	}
	for _, route := range []string{"browser.top-sites", "browser.top-sites-add", "browser.top-sites-remove"} {
		if shell.saw(route) {
			t.Fatalf("%s reached the shell instead of the package", route)
		}
	}
}
