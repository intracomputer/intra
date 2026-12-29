package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestUndeliveredPluginDataLeftAsIs: a delivery that no longer brings a plug-in settles its
// grants to none and stops its programs, but its data in the root is left exactly as it was.
func TestUndeliveredPluginDataLeftAsIs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	deliveries := filepath.Join(root, "plugins")
	bundleFolder(t, deliveries, "aaaaaaa", 1, map[string]string{"notes": "A", "kept": "A"})
	bundleFolder(t, deliveries, "bbbbbbb", 2, map[string]string{"kept": "B"})
	if err := flip(deliveries, "aaaaaaa"); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Root: root, Deliveries: deliveries, Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	call := func(method, params string) (json.RawMessage, int) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		defer resp.Body.Close()
		var answer struct {
			Result json.RawMessage
			Error  *struct{ Code int }
		}
		if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if answer.Error != nil {
			return nil, answer.Error.Code
		}
		return answer.Result, 0
	}
	if _, code := call("data.set", `{"plugin":"notes","key":"draft/note1","value":{"text":"hi"}}`); code != 0 {
		t.Fatalf("seeding notes's data: code %d", code)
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
	if !served("notes") || !served("kept") {
		t.Fatal("before: notes and kept are not served")
	}

	notesData := func() map[string]string {
		out := map[string]string{}
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.Contains(path, string(filepath.Separator)+"notes"+string(filepath.Separator)) {
				return nil
			}
			raw, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			out[rel] = fmt.Sprintf("%x", sha256.Sum256(raw))
			return nil
		})
		return out
	}
	before := notesData()
	if len(before) == 0 {
		t.Fatal("no notes data found under the root to compare")
	}

	if err := flip(deliveries, "bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); served("notes"); {
		if time.Now().After(deadline) {
			t.Fatal("after: notes is still served")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !served("kept") {
		t.Fatal("after: kept is not served")
	}
	// The undelivered plug-in's data is untouched, and the person still reads it.
	after := notesData()
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("notes's data changed when it left the bundle:\nbefore %v\nafter  %v", before, after)
	}
	got, code := call("data.get", `{"plugin":"notes","key":"draft/note1"}`)
	if code != 0 || !strings.Contains(string(got), `"hi"`) {
		t.Fatalf("notes's row after it left: code %d, %s", code, got)
	}
}
