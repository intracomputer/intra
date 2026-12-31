package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// contractCaller is the small RPC client these tests share: one call as `token`, an answer or its error.
func contractCaller(t *testing.T, run *Running) func(token, method, params string) (json.RawMessage, *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}) {
	t.Helper()
	return func(token, method, params string) (json.RawMessage, *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}) {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, run.URL+"/rpc",
			strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var msg struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&msg); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return msg.Result, msg.Error
	}
}

// codeHouseAlone is Code's manifest without its use of the viewer, the Terminal
// and Files packages, Git and Tasks, its provides and its routes program: these tests deliver only its House,
// with none of those to serve and no routes.json beside it, so it provides nothing.
func codeHouseAlone(t *testing.T, repo string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repo, "plugins/code", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	uses := manifest["uses"].(map[string]any)
	uses["routes"] = slices.DeleteFunc(uses["routes"].([]any), func(r any) bool {
		return r == "viewer@0" || r == "terminal@0" || r == "git@0" || r == "files@0" || r == "tasks@0"
	})
	manifest["permissions"] = slices.DeleteFunc(manifest["permissions"].([]any), func(p any) bool {
		return p == "viewer.open" || p == "terminal.use" || p == "git.read" || p == "git.write" || p == "files.read" || p == "files.write" || p == "tasks.write"
	})
	delete(manifest, "programs")
	delete(manifest, "provides")
	raw, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// streamed is one message of a watched call.
type streamed struct {
	Method string `json:"method"`
	Params struct {
		Event string          `json:"event"`
		Data  json.RawMessage `json:"data"`
	} `json:"params"`
}

// TestCodeServesNoWebPage: Code is a Rune House, so the hub serves no page for it. Its own door still works: traded for Code's token,
// the thread list streams its snapshot from plugins/agents on the mock, and providers.list answers.
func TestCodeServesNoWebPage(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins := pluginsFolder(t, repo)
	codeDir := filepath.Join(plugins, "code")
	if err := os.MkdirAll(codeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codeDir, "plugin.json"), codeHouseAlone(t, repo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "plugins/code/house"), filepath.Join(codeDir, "house")); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	call := contractCaller(t, run)

	// The delivered Code plug-in serves no web page: its manifest declares none, and /files/code
	// has nothing to give.
	manifest, err := os.ReadFile(filepath.Join(plugins, "code", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifest), `"pages"`) {
		t.Fatalf("code manifest declares pages: %s", manifest)
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, run.URL+"/files/code/index.html", nil)
	req.Header.Set("Authorization", "Bearer "+run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("a web page is still served for code")
	}

	// Code's own token, as the hub gives it to its program.
	token, err := run.book.issue(hubAsk{"plugin": "code"})
	if err != nil {
		t.Fatal(err)
	}

	providers, rpcErr := call(token, "providers.list", `{}`)
	if rpcErr != nil {
		t.Fatalf("providers.list as code: %+v", rpcErr)
	}
	var listed struct {
		Providers []struct {
			ID string `json:"id"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(providers, &listed); err != nil || len(listed.Providers) == 0 {
		t.Fatalf("providers.list as code: %s", providers)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	watchReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc",
		strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"threads.list","params":{"watch":true}}`))
	watchReq.Header.Set("Authorization", "Bearer "+token)
	watchResp, err := http.DefaultClient.Do(watchReq)
	if err != nil {
		t.Fatal(err)
	}
	defer watchResp.Body.Close()
	line, err := bufio.NewReader(watchResp.Body).ReadBytes('\n')
	if err != nil {
		t.Fatalf("threads.list watch: %v", err)
	}
	var first streamed
	if err := json.Unmarshal(line, &first); err != nil || first.Method != "event" || first.Params.Event != "snapshot" {
		t.Fatalf("threads.list first message: %s", line)
	}
	var threads struct {
		Threads []json.RawMessage `json:"threads"`
	}
	if err := json.Unmarshal(first.Params.Data, &threads); err != nil {
		t.Fatalf("threads.list snapshot: %s", line)
	}
}

// TestUndeliveredCodeKeepsItsData: a delivery that no longer carries Code takes its
// grants, and leaves Code's data in the root exactly as it was. Removing a plug-in from the
// bundle must never delete or change that plug-in's data.
func TestUndeliveredCodeKeepsItsData(t *testing.T) {
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	deliveries := filepath.Join(root, "plugins")

	bin := filepath.Join(t.TempDir(), "gostub")
	buildCtx, buildCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer buildCancel()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", bin, "./testdata/gostub")
	build.WaitDelay = 5 * time.Second
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build stub: %v\n%s", err, out)
	}
	sets := filepath.Join(t.TempDir(), "sets.json")
	if err := os.WriteFile(sets, []byte(`[]`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_SETS", sets)

	layout := func(sha string, at int64, withCode bool) {
		t.Helper()
		dir := filepath.Join(deliveries, sha)
		if err := os.MkdirAll(filepath.Join(dir, "contract"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(repo, "contract/generated"), filepath.Join(dir, "contract/generated")); err != nil {
			t.Fatal(err)
		}
		pluginsDir := filepath.Join(dir, "plugins")
		stubDir := filepath.Join(pluginsDir, "agents")
		if err := os.MkdirAll(stubDir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest, _ := json.Marshal(map[string]any{
			"name":     "Agents",
			"provides": []string{"providers@0"},
			"programs": map[string]any{"routes": map[string]any{
				"command": []string{bin},
			}},
		})
		if err := os.WriteFile(filepath.Join(stubDir, "plugin.json"), manifest, 0o644); err != nil {
			t.Fatal(err)
		}
		plugins := map[string]string{"agents": "stub"}
		if withCode {
			codeDir := filepath.Join(pluginsDir, "code")
			if err := os.MkdirAll(codeDir, 0o755); err != nil {
				t.Fatal(err)
			}
			// The delivered copy carries a page so the test can watch Code stop being served.
			var manifest map[string]any
			if err := json.Unmarshal(codeHouseAlone(t, repo), &manifest); err != nil {
				t.Fatal(err)
			}
			manifest["pages"] = map[string]string{"index": "dist/index.html"}
			raw, _ := json.Marshal(manifest)
			if err := os.WriteFile(filepath.Join(codeDir, "plugin.json"), raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(codeDir, "dist"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(codeDir, "dist/index.html"), []byte("code"), 0o644); err != nil {
				t.Fatal(err)
			}
			plugins["code"] = "code"
		}
		sums := digests{Engine: "e", Plugins: plugins}
		raw, _ := json.Marshal(sums)
		if err := os.WriteFile(filepath.Join(dir, "digests.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "version"), []byte(fmt.Sprintf("%s %d", sha, at)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	layout("aaaaaaa", 1, true)
	layout("bbbbbbb", 2, false)
	if err := flip(deliveries, "aaaaaaa"); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Root: root, Deliveries: deliveries, Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	served := func() bool {
		req, _ := http.NewRequest(http.MethodGet, run.URL+"/files/code/index.html", nil)
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}
	if !served() {
		t.Fatal("code is delivered and not served")
	}
	dataDir, err := run.area("code", "data")
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("code data that must stay")
	if err := os.WriteFile(filepath.Join(dataDir, "kept.txt"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := flip(deliveries, "bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for served() {
		if time.Now().After(deadline) {
			t.Fatal("the delivery dropping code was not served")
		}
		time.Sleep(10 * time.Millisecond)
	}
	kept, err := os.ReadFile(filepath.Join(dataDir, "kept.txt"))
	if err != nil || string(kept) != string(data) {
		t.Fatalf("code data after it stopped being delivered: %q (%v)", kept, err)
	}
	if granted := run.book.Granted("code"); len(granted) != 0 {
		t.Fatalf("code grants after it stopped being delivered: %v", granted)
	}
}
