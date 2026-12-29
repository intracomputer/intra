package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// browser.suggest through the Browser package, against a local suggest endpoint:
// answers are cleaned and capped, cached by prefix, and an address, an empty query,
// a short answer or an offline endpoint is always a clean [].
func TestBrowserPackageServesSuggest(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var fetched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		mu.Lock()
		fetched = append(fetched, q)
		mu.Unlock()
		w.Header().Set("content-type", "application/json")
		switch q {
		case "intra":
			fmt.Fprint(w, `["intra",["intra jobs","intra login","internet","intra jobs"],"",{}]`)
		case "short":
			fmt.Fprint(w, `["x"]`)
		default:
			fmt.Fprintf(w, `[%q,[%q]]`, q, q+" one")
		}
	}))
	defer server.Close()
	plugins := browserPackageBundle(t)
	run, shell := startBrowserStubWith(t, plugins, t.TempDir(), false, map[string][]string{
		"browser": {"INTRA_SUGGEST_URL=" + server.URL + "/?q="},
	})
	waitForRoute(t, run, "browser.suggest")

	suggest := func(query string) []string {
		t.Helper()
		params, _ := json.Marshal(map[string]string{"query": query})
		got, rerr := browserCall(t, run, run.Person, "browser.suggest", string(params))
		if rerr != "" {
			t.Fatalf("browser.suggest(%q): %s", query, rerr)
		}
		var out struct {
			Suggestions []string `json:"suggestions"`
		}
		if err := json.Unmarshal([]byte(got), &out); err != nil {
			t.Fatalf("browser.suggest(%q): %s (%v)", query, got, err)
		}
		if out.Suggestions == nil {
			t.Fatalf("browser.suggest(%q): suggestions is null, want []", query)
		}
		return out.Suggestions
	}
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(fetched)
	}

	if got := suggest("intra"); len(got) != 3 || got[0] != "intra jobs" || got[1] != "intra login" || got[2] != "internet" {
		t.Fatalf("suggestions: %v", got)
	}
	// Prefix cache: "intra j" is answered from "intra" without a second fetch.
	if got := suggest("intra j"); len(got) != 1 || got[0] != "intra jobs" {
		t.Fatalf("prefix suggestions: %v", got)
	}
	if count() != 1 {
		t.Fatalf("fetch calls = %d, want 1 (prefix cache)", count())
	}

	addresses := []string{
		"https://example.com/secret?token=abc",
		"http://127.0.0.1:8080/admin",
		"example.com/path",
		"example.com:8080",
		"localhost",
		"localhost:3000/dev",
		"localhost is down",
		"127.0.0.1",
		"127.0.0.1:9000",
		"10.0.0.1 internal wiki",
		"[::1]:8080",
		"::1",
		"user@example.com",
	}
	for _, q := range addresses {
		if got := suggest(q); len(got) != 0 {
			t.Fatalf("browser.suggest(%q): got %v, want []", q, got)
		}
	}
	if got := suggest("10:30"); len(got) != 0 {
		t.Fatalf("browser.suggest(%q): got %v, want []", "10:30", got)
	}
	if count() != 1 {
		t.Fatalf("fetch calls = %d, want 1 for address-like queries", count())
	}

	// Ordinary searches still fetch, colons with spaces included.
	if got := suggest("meet me at 10:30"); len(got) != 1 {
		t.Fatalf("browser.suggest(%q): got %v, want the stubbed suggestion", "meet me at 10:30", got)
	}
	if count() != 2 {
		t.Fatalf("fetch calls = %d, want 2 for a search", count())
	}
	if got := suggest("  "); len(got) != 0 {
		t.Fatalf("empty query: got %v, want []", got)
	}
	if count() != 2 {
		t.Fatalf("fetch calls = %d, want 2 (empty query never fetches)", count())
	}
	if got := suggest("short"); len(got) != 0 {
		t.Fatalf("short answer: got %v, want []", got)
	}

	server.Close()
	if got := suggest("offline query"); len(got) != 0 {
		t.Fatalf("offline: got %v, want []", got)
	}
	if shell.saw("browser.suggest") {
		t.Fatal("browser.suggest reached the shell instead of the package")
	}
}
