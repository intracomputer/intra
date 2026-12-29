package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	hubset "intra/contract/generated/hub"
)

// The state report answers with no shell (plain browser: the shell never reported in), then
// with the shell's report, and names a refused delivery with its reason.
func TestStateReport(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	deliveries := filepath.Join(root, "plugins")
	bundleFolder(t, deliveries, "aaaaaaa", 1, map[string]string{"studio": "A"})
	if err := flip(deliveries, "aaaaaaa"); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Root: root, Deliveries: deliveries, Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	call := func(method, params string) (hubset.StateGetOutput, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var answer struct {
			Result json.RawMessage
			Error  json.RawMessage
		}
		if err := json.Unmarshal(body, &answer); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		var out hubset.StateGetOutput
		_ = json.Unmarshal(answer.Result, &out)
		return out, string(answer.Error)
	}
	state := func() hubset.StateGetOutput {
		t.Helper()
		out, rerr := call("state.get", `{}`)
		if rerr != "null" && rerr != "" {
			t.Fatalf("state.get: %s", rerr)
		}
		return out
	}

	// No window has reported in: the hub still answers, and says so.
	out := state()
	if out.ShellLoaded || out.ShellEngineSha != "" || out.Front != "" || out.BrowserBuild != "" {
		t.Fatalf("no window, but the report claims one: %+v", out)
	}
	if out.HubVersion != "aaaaaaa" {
		t.Fatalf("hub version %q, want the served bundle's sha", out.HubVersion)
	}
	if len(out.Plugins) != 1 || out.Plugins[0].Id != "studio" || out.Plugins[0].Sha != "A" {
		t.Fatalf("plug-ins %+v, want studio at its digest", out.Plugins)
	}
	if out.DeliveryRefused != "" || len(out.Errors) != 0 {
		t.Fatalf("refused %q errors %v, want none yet", out.DeliveryRefused, out.Errors)
	}

	// A delivery this hub refuses (same engine, a plug-in serving a set no contract has)
	// is named with its reason, and the served bundle stands.
	bundleFolder(t, deliveries, "ccccccc", 3, map[string]string{"studio": "C"})
	manifest, _ := json.Marshal(map[string]any{"name": "serves", "provides": []string{"nope@0"}, "programs": map[string]any{"routes": map[string]any{"command": []string{"node", "x.mjs"}}}})
	_ = os.MkdirAll(filepath.Join(deliveries, "ccccccc", "plugins", "serves"), 0o755)
	_ = os.WriteFile(filepath.Join(deliveries, "ccccccc", "plugins", "serves", "plugin.json"), manifest, 0o644)
	if err := flip(deliveries, "ccccccc"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		out = state()
		if strings.Contains(out.DeliveryRefused, "ccccccc") && strings.Contains(out.DeliveryRefused, `no route set "nope"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("refusal not recorded: %q", out.DeliveryRefused)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if out.HubVersion != "aaaaaaa" {
		t.Fatalf("hub version after refusal %q, want aaaaaaa still served", out.HubVersion)
	}

	// The window reports in: loaded, its sha, what is in front and over it, browser build.
	report := `{"engineSha":"shellsha","browserBuild":"159.0","front":"code","openSheets":["settings"]}`
	if _, rerr := call("shell.report", report); rerr != "null" && rerr != "" {
		t.Fatalf("shell.report: %s", rerr)
	}
	out = state()
	if !out.ShellLoaded || out.ShellEngineSha != "shellsha" || out.Front != "code" || out.BrowserBuild != "159.0" {
		t.Fatalf("window fields wrong: %+v", out)
	}
	if len(out.OpenSheets) != 1 || out.OpenSheets[0] != "settings" {
		t.Fatalf("open sheets %v", out.OpenSheets)
	}
	if len(out.Plugins) != 1 || out.Plugins[0].Id != "studio" {
		t.Fatalf("plug-ins %+v, want those the hub serves", out.Plugins)
	}
}
