package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// grantFolder lays out one delivered version whose plug-ins have the given manifests.
func grantFolder(t *testing.T, deliveries, sha string, at int64, manifests map[string]map[string]any) {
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
	for id, m := range manifests {
		_ = os.MkdirAll(filepath.Join(dir, "plugins", id), 0o755)
		raw, _ := json.Marshal(m)
		_ = os.WriteFile(filepath.Join(dir, "plugins", id, "plugin.json"), raw, 0o644)
		sums.Plugins[id] = sha
	}
	raw, _ := json.Marshal(sums)
	_ = os.WriteFile(filepath.Join(dir, "digests.json"), raw, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "version"), []byte(fmt.Sprintf("%s %d\n", sha, at)), 0o644)
}

// A delivered plug-in is granted what its plugin.json lists, with no ask: its own token reaches a route that
// needs it, a plug-in that does not list it is refused, and the grant goes when a delivery stops listing it
// or drops the plug-in.
func TestADeliveredPluginIsGrantedWhatItsManifestLists(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	deliveries := filepath.Join(root, "plugins")
	uses := map[string]any{"routes": []string{"perf@0"}}
	reader := map[string]any{"name": "Reader", "uses": uses, "permissions": []string{"perf.read"}}
	nosy := map[string]any{"name": "Nosy", "uses": uses}
	grantFolder(t, deliveries, "aaaaaaa", 1, map[string]map[string]any{"reader": reader, "nosy": nosy})
	grantFolder(t, deliveries, "bbbbbbb", 2, map[string]map[string]any{"reader": nosy, "nosy": nosy})
	grantFolder(t, deliveries, "ccccccc", 3, map[string]map[string]any{"nosy": nosy})
	if err := flip(deliveries, "aaaaaaa"); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Root: root, Deliveries: deliveries, Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	post := func(path, token, body string) map[string]any {
		req, _ := http.NewRequest(http.MethodPost, run.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&answer)
		return answer
	}
	tokenOf := func(plugin string) string {
		token, err := run.book.Issue(plugin)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	// perf.routes needs perf.read: the code it is refused with, or 0.
	list := func(token string) float64 {
		answer := post("/rpc", token, `{"jsonrpc":"2.0","id":1,"method":"perf.routes","params":{}}`)
		if e, ok := answer["error"].(map[string]any); ok {
			return e["code"].(float64)
		}
		return 0
	}
	settle := func(sha string, want func() bool) {
		if err := flip(deliveries, sha); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); !want(); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 3*time.Second {
				t.Fatalf("delivery %s: not settled", sha)
			}
		}
	}

	readerToken, nosyToken := tokenOf("reader"), tokenOf("nosy")
	if code := list(readerToken); code != 0 {
		t.Fatalf("reader reads perf.read: refused %v", code)
	}
	if code := list(nosyToken); code != forbidden {
		t.Fatalf("nosy lists nothing: got %v, want %d", code, forbidden)
	}
	settle("bbbbbbb", func() bool { return list(readerToken) == forbidden })
	settle("aaaaaaa", func() bool { return list(readerToken) == 0 })
	settle("ccccccc", func() bool { return list(readerToken) == forbidden })
	raw, _ := os.ReadFile(filepath.Join(root, "grants.json"))
	if strings.Contains(string(raw), "reader") {
		t.Fatalf("a dropped plug-in keeps its grant: %s", raw)
	}
}
