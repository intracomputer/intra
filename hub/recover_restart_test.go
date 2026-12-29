package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startRecoverHub starts a real hub on root with the real programs, the way
// startRealHubCoverage does, but the caller keeps root and plugins so the hub
// can be restarted on the same root the way the shell restarts it. It returns
// the plugins folder served, for the restart call: rebuilding it would rerun
// the program build under the synthetic HOME the first start already set.
func startRecoverHub(t *testing.T, root, plugins string) (*Running, string) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	if root == "" {
		root = t.TempDir()
	}
	if plugins == "" {
		plugins = pluginsFolder(t, repo, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")
	}
	home := t.TempDir()
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  plugins,
		Log:      lineLog{t},
		Env: map[string][]string{
			"": {"HOME=" + home},
		},
	})
	if err != nil {
		t.Fatalf("hub start on root %s: %v", root, err)
	}
	return run, plugins
}

// Hub restart under open Houses: data written before the restart is all
// there after it, the address file is rewritten, and a corrupt or missing
// address file does not stop the hub booting.
func TestRecoverHubRestartKeepsData(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	run, plugins := startRecoverHub(t, root, "")
	call := recoverCallFn(t, run, 30*time.Second)
	code := realHubTrade(t, run, "code")
	recoverMust(t, call, run.Person, "data.set", `{"plugin":"demo","key":"kept","value":{"n":1}}`)
	recoverMust(t, call, run.Person, "browser.agent-lock-add", `{"host":"kept.example"}`)
	providersOut := recoverMust(t, call, code, "providers.list", `{}`)
	var providers struct {
		Providers []struct {
			ID     string `json:"id"`
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	_ = json.Unmarshal(providersOut, &providers)
	provider, model := providers.Providers[0].ID, providers.Providers[0].Models[0].ID
	started := recoverMust(t, call, code, "threads.start",
		`{"provider":"`+provider+`","model":"`+model+`","cwd":null,"title":"Kept Thread","text":"Hi."}`)
	var st struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(started, &st); err != nil || st.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", started, err)
	}
	threadID := st.Thread.ID
	run.Close()

	// A corrupt address file and missing optional state must not stop the boot.
	if err := os.WriteFile(filepath.Join(root, "hub"), []byte("🎉{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pins.json"} {
		_ = os.Remove(filepath.Join(root, name))
	}
	// The plugins folder this hub served: recover it from the first run's layout
	// is not kept, so rebuild the same shape over the same root.
	run2, _ := startRecoverHub(t, root, plugins)
	defer run2.Close()
	call2 := recoverCallFn(t, run2, 30*time.Second)
	code2 := realHubTrade(t, run2, "code")

	out := recoverMust(t, call2, run2.Person, "data.get", `{"plugin":"demo","key":"kept"}`)
	if !strings.Contains(string(out), `"n":1`) {
		t.Fatalf("data.get after restart: %s", out)
	}
	out = recoverMust(t, call2, run2.Person, "browser.agent-locks", `{}`)
	if !strings.Contains(string(out), `"kept.example"`) {
		t.Fatalf("browser.agent-locks after restart: %s", out)
	}
	out = recoverMust(t, call2, code2, "threads.list", `{}`)
	if !strings.Contains(string(out), threadID) || !strings.Contains(string(out), "Kept Thread") {
		t.Fatalf("threads.list after restart: %s", out[:min(len(out), 600)])
	}
	raw, err := os.ReadFile(filepath.Join(root, "hub"))
	if err != nil || !strings.Contains(string(raw), `"url"`) {
		t.Fatalf("address file after restart: %q (%v)", raw, err)
	}
}

// A corrupt grants.json must not stop the hub booting: the corrupt bytes are
// kept aside, the hub serves with settled grants, and no other data is lost.
func TestRecoverCorruptGrantsBoots(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	run, plugins := startRecoverHub(t, root, "")
	call := recoverCallFn(t, run, 30*time.Second)
	recoverMust(t, call, run.Person, "data.set", `{"plugin":"demo","key":"kept","value":"kept"}`)
	run.Close()
	corrupt := "🎉{not json"
	if err := os.WriteFile(filepath.Join(root, "grants.json"), []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	run2, _ := startRecoverHub(t, root, plugins)
	defer run2.Close()
	call2 := recoverCallFn(t, run2, 30*time.Second)
	out := recoverMust(t, call2, run2.Person, "data.get", `{"plugin":"demo","key":"kept"}`)
	if !strings.Contains(string(out), "kept") {
		t.Fatalf("data after corrupt grants: %s", out)
	}
	// The corrupt bytes survive somewhere in the root, untouched.
	found := false
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(root, e.Name()))
		if err == nil && string(raw) == corrupt {
			found = true
		}
	}
	if !found {
		t.Fatal("corrupt grants.json bytes were destroyed instead of set aside")
	}
}

// One corrupt run checkpoint and one corrupt values file must not wedge the
// rest: pending runs still resume after a restart, other values still read
// and write, and the corrupt bytes stay on disk untouched.
func TestRecoverCorruptStateDoesNotWedgeOthers(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	run, plugins := startRecoverHub(t, root, "")
	call := recoverCallFn(t, run, 30*time.Second)
	recoverMust(t, call, run.Person, "data.set", `{"plugin":"demo","key":"good","value":1}`)
	// A corrupt values file beside the good one, and a corrupt run checkpoint.
	corrupt := "🎉{not json"
	valuesDir := filepath.Join(root, "demo", "values")
	if err := os.MkdirAll(valuesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	corruptValue := filepath.Join(valuesDir, "deadbeefdeadbeefdeadbeefdeadbeef.json")
	if err := os.WriteFile(corruptValue, []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	runsDir := filepath.Join(root, "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	corruptRun := filepath.Join(runsDir, "aaa-corrupt.json")
	if err := os.WriteFile(corruptRun, []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	// A pending send run for a real thread, checkpointed as a hub restart
	// would leave it (the run the hub itself wrote for the first send is
	// completed; this one waits).
	code := realHubTrade(t, run, "code")
	pOut := recoverMust(t, call, code, "providers.list", `{}`)
	var providers struct {
		Providers []struct {
			ID     string `json:"id"`
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	_ = json.Unmarshal(pOut, &providers)
	provider, model := providers.Providers[0].ID, providers.Providers[0].Models[0].ID
	started := recoverMust(t, call, code, "threads.start",
		`{"provider":"`+provider+`","model":"`+model+`","cwd":null,"title":"Resume Me","text":"Hi."}`)
	var st struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(started, &st); err != nil || st.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", started, err)
	}
	threadID := st.Thread.ID
	keepRun(t, root, "zzz-pending", threadID, `{"threadId":"`+threadID+`","text":"Are you still there?","idempotencyKey":"recover-probe-1"}`)
	run.Close()

	run2, _ := startRecoverHub(t, root, plugins)
	defer run2.Close()
	call2 := recoverCallFn(t, run2, 60*time.Second)
	// Other values still read and write despite the corrupt sibling.
	out := recoverMust(t, call2, run2.Person, "data.get", `{"plugin":"demo","key":"good"}`)
	if !strings.Contains(string(out), "1") {
		t.Fatalf("good value after restart: %s", out)
	}
	recoverMust(t, call2, run2.Person, "data.set", `{"plugin":"demo","key":"good2","value":2}`)
	// The pending run resumed despite the corrupt checkpoint sorting before it.
	deadline := time.Now().Add(60 * time.Second)
	for {
		status := runStatus(t, root, "zzz-pending")
		if status == "completed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending run never resumed beside a corrupt checkpoint: %s", status)
		}
		time.Sleep(500 * time.Millisecond)
	}
	// Corrupt bytes untouched.
	for _, f := range []string{corruptValue, corruptRun} {
		raw, err := os.ReadFile(f)
		if err != nil || string(raw) != corrupt {
			t.Fatalf("corrupt file %s changed: %q (%v)", f, raw, err)
		}
	}
}

// A read-only folder (the full-disk / unwritable stand-in): saves fail with a
// plain error, memory never claims a save the disk refused, the old data is
// intact, and the same save lands whole once writable again.
func TestRecoverReadOnlySave(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	call := recoverCallFn(t, env.run, 30*time.Second)
	root := env.run.root
	recoverMust(t, call, env.run.Person, "data.set", `{"plugin":"demo","key":"k","value":"first"}`)

	valuesDir := filepath.Join(root, "demo", "values")
	if err := os.Chmod(valuesDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(valuesDir, 0o755) }()
	_, rpcErr, err := call(env.run.Person, "data.set", `{"plugin":"demo","key":"k","value":"second"}`)
	if err != nil {
		t.Fatalf("data.set over read-only folder: transport %v", err)
	}
	if rpcErr == nil {
		t.Fatal("data.set over a read-only folder succeeded")
	}
	out, _, err := call(env.run.Person, "data.get", `{"plugin":"demo","key":"k"}`)
	if err != nil || !strings.Contains(string(out), "first") || strings.Contains(string(out), "second") {
		t.Fatalf("data.get after refused save: %s (%v)", out, err)
	}
	if err := os.Chmod(valuesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	recoverMust(t, call, env.run.Person, "data.set", `{"plugin":"demo","key":"k","value":"second"}`)
	out = recoverMust(t, call, env.run.Person, "data.get", `{"plugin":"demo","key":"k"}`)
	if !strings.Contains(string(out), "second") {
		t.Fatalf("data.get after writable save: %s", out)
	}
}

// A very large thread list answers whole.
func TestRecoverLargeThreadList(t *testing.T) {
	if testing.Short() {
		t.Skip("stress size (16 s): ./dev check --full runs it, without -short")
	}
	t.Parallel()
	env := startRealHubCoverage(t)
	call := recoverCallFn(t, env.run, 120*time.Second)
	pOut := recoverMust(t, call, env.code, "providers.list", `{}`)
	var providers struct {
		Providers []struct {
			ID     string `json:"id"`
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	_ = json.Unmarshal(pOut, &providers)
	provider, model := providers.Providers[0].ID, providers.Providers[0].Models[0].ID

	startThread := func(title string) string {
		params, _ := json.Marshal(map[string]any{
			"provider": provider, "model": model, "cwd": env.project,
			"title": title, "text": "Hi.",
		})
		out := recoverMust(t, call, env.code, "threads.start", string(params))
		var st struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(out, &st); err != nil || st.Thread.ID == "" {
			t.Fatalf("threads.start %s: %s (%v)", title, out, err)
		}
		return st.Thread.ID
	}
	// Enough threads that the list is a real payload, each answered once.
	const many = 60
	for range many {
		_ = realHubFollow(t, env, env.code, startThread("Bulk Thread"))
	}
	out := recoverMust(t, call, env.code, "threads.list", `{}`)
	if n := strings.Count(string(out), `"title":"Bulk Thread"`); n != many {
		t.Fatalf("threads.list holds %d bulk threads, want %d", n, many)
	}
}
