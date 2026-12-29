package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"testing"
	"time"
)

// bundleFolder lays out one delivered version: the repo's contract and page-only plug-ins whose
// index page says text.
func bundleFolder(t *testing.T, deliveries, sha string, at int64, pages map[string]string) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	dir := filepath.Join(deliveries, sha)
	if err := os.MkdirAll(filepath.Join(dir, "contract"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "contract/generated"), filepath.Join(dir, "contract/generated")); err != nil {
		t.Fatal(err)
	}
	sums := digests{Engine: "e", Plugins: map[string]string{}}
	for id, text := range pages {
		if err := os.MkdirAll(filepath.Join(dir, "plugins", id, "dist"), 0o755); err != nil {
			t.Fatal(err)
		}
		manifest, _ := json.Marshal(map[string]any{"name": id, "pages": map[string]string{"index": "dist/index.html"}})
		_ = os.WriteFile(filepath.Join(dir, "plugins", id, "plugin.json"), manifest, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "plugins", id, "dist/index.html"), []byte(text), 0o644)
		sums.Plugins[id] = text
	}
	raw, _ := json.Marshal(sums)
	_ = os.WriteFile(filepath.Join(dir, "digests.json"), raw, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "version"), []byte(fmt.Sprintf("%s %d\n", sha, at)), 0o644)
}

// A delivery flips current and the running hub serves it: a changed page, an added plug-in's page
// and a removed one's gone, on the same address, without a restart.
func TestDeliveryServedWithoutRestart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	deliveries := filepath.Join(root, "plugins")
	bundleFolder(t, deliveries, "aaaaaaa", 1, map[string]string{"studio": "A", "gone": "A"})
	bundleFolder(t, deliveries, "bbbbbbb", 2, map[string]string{"studio": "B", "added": "B"})
	if err := flip(deliveries, "aaaaaaa"); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Root: root, Deliveries: deliveries, Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	page := func() string {
		req, _ := http.NewRequest(http.MethodGet, run.URL+"/files/studio/index.html", nil)
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	served := func(plugin string) bool {
		req, _ := http.NewRequest(http.MethodGet, run.URL+"/files/"+plugin+"/index.html", nil)
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}
	if got := page(); got != "A" {
		t.Fatalf("before: page %q", got)
	}
	if !served("gone") || served("added") {
		t.Fatal("before: want gone served and added not")
	}
	// Gone's data in the root, as it stands before a delivery that no longer delivers it.
	for path, text := range map[string]string{
		filepath.Join(root, "gone", "values", "kept.json"): `"his"`,
		filepath.Join(root, "gone", "data", "kept.txt"):    "his data",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	flipped := time.Now()
	if err := flip(deliveries, "bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	for page() != "B" {
		if time.Since(flipped) > 3*time.Second {
			t.Fatal("the delivery was not served")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("flip to served: %s", time.Since(flipped).Round(time.Millisecond))
	if served("gone") || !served("added") {
		t.Fatal("after: want added served and gone not")
	}
	// A plug-in a delivery no longer delivers keeps its data in the root, untouched.
	for path, want := range map[string]string{
		filepath.Join(root, "gone", "values", "kept.json"): `"his"`,
		filepath.Join(root, "gone", "data", "kept.txt"):    "his data",
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("gone's data %s: %q, %v", path, got, err)
		}
	}
}
