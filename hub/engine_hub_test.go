package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A real hub with the real programs on a temporary root, called over RPC.
type engineHub struct {
	t   *testing.T
	run *Running
}

func startEngineHub(t *testing.T, extras ...string) *engineHub {
	t.Helper()
	return startEngineHubEnv(t, nil, extras...)
}

func startEngineHubEnv(t *testing.T, env map[string][]string, extras ...string) *engineHub {
	t.Helper()
	return startEngineHubAt(t, t.TempDir(), env, extras...)
}

// startEngineHubAt starts a hub on a root another one may have left.
func startEngineHubAt(t *testing.T, root string, env map[string][]string, extras ...string) *engineHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	plugins := pluginsFolder(t, repo, extras...)
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  plugins,
		Log:      lineLog{t},
		Env:      env,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &engineHub{t: t, run: run}
}

func (h *engineHub) raw(method, params string) (json.RawMessage, *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}) {
	h.t.Helper()
	return contractCaller(h.t, h.run)(h.run.Person, method, params)
}

func (h *engineHub) must(method, params string) json.RawMessage {
	h.t.Helper()
	out, rerr := h.raw(method, params)
	if rerr != nil {
		h.t.Fatalf("%s %s: %+v", method, params, rerr)
	}
	return out
}

func (h *engineHub) mustErr(method, params string) (int, string) {
	h.t.Helper()
	out, rerr := h.raw(method, params)
	if rerr == nil {
		h.t.Fatalf("%s %s: want an error, got %s", method, params, out)
	}
	return rerr.Code, rerr.Message
}

func (h *engineHub) thread(cwd string) string {
	h.t.Helper()
	params, _ := json.Marshal(map[string]any{"provider": "mock", "cwd": cwd, "title": "Engine workspace"})
	out := h.must("threads.start", string(params))
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		h.t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return started.Thread.ID
}

func writeTree(t *testing.T, folder string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
