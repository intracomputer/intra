package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The folder the hub before this one left (testdata/go-hub-folder.tar.gz, made up and written by the last Go hub, with what
// it answered about it) opens as it is: every answer is the same, and reading changes no file.
func TestTheFolderOfAnOlderAppOpens(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	if out, err := exec.Command("/usr/bin/tar", "-xzf", "testdata/go-hub-folder.tar.gz", "-C", base).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v %s", err, out)
	}
	root := filepath.Join(base, "root")
	var answers map[string]json.RawMessage
	raw, _ := os.ReadFile(filepath.Join(base, "answers.json"))
	if err := json.Unmarshal(raw, &answers); err != nil || len(answers) < 10 {
		t.Fatalf("the answers: %d %v", len(answers), err)
	}
	before := filesKept(t, root)
	if before["demo/captains/c1.json"] == "" {
		t.Fatal("the folder has no Lead's file")
	}
	run, call := breakStart(t, root)
	for ask, want := range answers {
		route, params, _ := strings.Cut(ask, " ")
		if route == "storage.captains.list" {
			continue // Leads are out, and their files stay: below, like every other.
		}
		got, failed := call(route, params)
		if failed {
			t.Errorf("%s: %.300s", ask, got)
			continue
		}
		if route == "theme.get" {
			want, got = json.RawMessage(personsOwn(t, string(want))), personsOwn(t, got)
		}
		if route == "shell.get" {
			// Newer than that app: the first minutes are over where somebody used Intra before.
			want = json.RawMessage(strings.Replace(string(want), "{", `{"welcome":"",`, 1))
		}
		alike(t, ask, string(want), got)
	}
	run.Close()
	after := filesKept(t, root)
	for name, was := range before {
		if after[name] != was {
			t.Errorf("reading changed %s:\n%.400s\n%.400s", name, was, after[name])
		}
	}
}

// personsOwn is theme.get without what the app alone decides: its version, its defaults and how far a slider goes. What the
// person chose stays, in every place it is told.
func personsOwn(t *testing.T, answer string) string {
	t.Helper()
	var all map[string]any
	if err := json.Unmarshal([]byte(answer), &all); err != nil {
		t.Fatal(err)
	}
	theme, _ := all["theme"].(map[string]any)
	chosen, _ := theme["overrides"].(map[string]any)
	base, _ := all["base"].(map[string]any)
	fields, _ := all["fields"].([]any)
	if len(chosen) == 0 || len(base) == 0 || len(fields) == 0 {
		t.Fatalf("theme.get tells no theme of the person's: %.300s", answer)
	}
	delete(all, "schemaVersion")
	for key := range base {
		if _, own := chosen[key]; !own {
			base[key] = "the app's"
		}
	}
	for _, it := range fields {
		field := it.(map[string]any)
		if _, own := chosen[field["key"].(string)]; !own {
			field["value"] = "the app's"
		}
		field["control"] = field["control"].(map[string]any)["kind"]
	}
	raw, _ := json.Marshal(all)
	return string(raw)
}

// A theme saved before the kit took arene's colours (schema 7) keeps every value the person chose: at both ends of each
// slider as it went then, and the two colours an imported theme named otherwise.
func TestAThemeSavedBeforeAreneKeepsItsValues(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ saved, want string }{
		"least": {
			`{"accent":"#112233","prism":"#223344","iris.dark":"#334455","iris.light":"#445566","ground.light":0.85,"ground.dark":0.1,"contrast":0.5,"warmth":-1,"glass":0,"depth":0,"radius":2,"space":2}`,
			`{"accent":"#112233","prism":"#223344","iris.dark":"#334455","iris.light":"#445566","ground.light":0.85,"ground.dark":0.1,"contrast":0.5,"warmth":-1,"glass":0,"depth":0,"radius":2,"space":2}`,
		},
		"most": {
			`{"accent":"ink","ground.light":0.97,"ground.dark":0.25,"contrast":2,"warmth":1,"glass":1.5,"depth":2,"radius":12,"space":8}`,
			`{"accent":"ink","ground.light":0.97,"ground.dark":0.25,"contrast":2,"warmth":1,"glass":1.5,"depth":2,"radius":12,"space":8}`,
		},
		"imported": {
			`{"dark.page":"#101010","dark.text":"#eeeeee","dark.sunken":"#0a0a0a","dark.text3":"#777777","dark.highlight":"#334455","dark.focus":"#556677"}`,
			`{"dark.page":"#101010","dark.text":"#eeeeee","dark.side":"#0a0a0a","dark.text2":"#777777","dark.highlight":"#334455","dark.focus":"#556677"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			data := filepath.Join(root, "theme", "data")
			if err := os.MkdirAll(data, 0o700); err != nil {
				t.Fatal(err)
			}
			themes := `{"Mine":{"id":"own","label":"Mine","base":"intra","schemaVersion":7,"overrides":` + c.saved + `}}`
			for file, text := range map[string]string{"themes": themes, "theme": `{"saved":"Mine","mode":"light"}`} {
				if err := os.WriteFile(filepath.Join(data, file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			run, call := breakStart(t, root)
			defer run.Close()
			got, failed := call("theme.get", "{}")
			if failed {
				t.Fatalf("theme.get: %.300s", got)
			}
			var all struct {
				Theme struct{ Overrides map[string]any }
				Base  map[string]any
			}
			var want map[string]any
			if json.Unmarshal([]byte(got), &all) != nil || json.Unmarshal([]byte(c.want), &want) != nil {
				t.Fatalf("not JSON: %.300s", got)
			}
			if !reflect.DeepEqual(all.Theme.Overrides, want) {
				t.Errorf("the theme is %v, want %v", all.Theme.Overrides, want)
			}
			for key, value := range want {
				if !reflect.DeepEqual(all.Base[key], value) {
					t.Errorf("%s is painted %v, want %v", key, all.Base[key], value)
				}
			}
		})
	}
}

// A hub killed again and again while it saves keeps what it answered, whole.
func TestAKilledHubLosesNothingItAnswered(t *testing.T) {
	t.Parallel()
	bundle, root := t.TempDir(), t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	kept, maybe := map[string]int{}, map[string]int{}
	n := 0
	for round := range 12 {
		h := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa")).waitUp()
		pid := h.pid
		time.AfterFunc(time.Duration(20+round*17)*time.Millisecond, func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		for {
			n++
			key := fmt.Sprintf("k%d", n%7)
			if !h.saves(key, n) {
				maybe[key] = n // sent, never answered: either value is right
				break
			}
			kept[key] = n
			delete(maybe, key)
		}
		<-h.done
		_ = os.Remove(filepath.Join(root, "hub"))
	}
	h := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa")).waitUp()
	for key, want := range kept {
		value, _ := h.must("data.get", fmt.Sprintf(`{"plugin":"demo","key":%q}`, key))["value"].(map[string]any)
		if got, _ := value["n"].(float64); int(got) != want && int(got) != maybe[key] {
			t.Errorf("%s is %v, want %d", key, value["n"], want)
		}
	}
	t.Logf("%d saves, 12 kills", n)
}

// saves asks the hub to keep n, and says whether it answered: it may be killed at any moment.
func (h *hubProcess) saves(key string, n int) bool {
	body := rpcBody("data.set", fmt.Sprintf(`{"plugin":"demo","key":%q,"value":{"n":%d,"pad":%q}}`, key, n, strings.Repeat("p", 20000)))
	req, _ := http.NewRequest(http.MethodPost, h.addr.URL+"/rpc", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.addr.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return err == nil && strings.Contains(string(raw), `"result"`)
}

func filesKept(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "hub" || rel == "hub.lock" || rel == "grants.json" || strings.HasPrefix(rel, "perf/") {
			return nil
		}
		raw, err := os.ReadFile(path)
		info, _ := d.Info()
		files[rel] = info.Mode().String() + " " + string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// alike compares two answers: a sequence counts from each hub's own start.
func alike(t *testing.T, what, a, b string) {
	t.Helper()
	var x, y map[string]any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		t.Fatalf("%s: not JSON:\n%.300s\n%.300s", what, a, b)
	}
	delete(x, "sequence")
	delete(y, "sequence")
	if !reflect.DeepEqual(x, y) {
		t.Errorf("%s differs:\n%.900s\n%.900s", what, a, b)
	}
}
