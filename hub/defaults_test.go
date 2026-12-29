package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// Code's defaults (model, effort, fast, mode) and its shortcut keymap are hub
// data records: a pick or rebind written before a hub restart reads back after it,
// so a new thread starts where the person left the picker and a rebound chord
// still fires (#372, #417). The hub runs with its production wiring (Start), which
// serves the data set; a hand-wired hub has no program for it.
func TestCodeSettingsSurviveAHubRestart(t *testing.T) {
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	open := func() *Running {
		run, err := Start(context.Background(), Config{
			Listen:   "127.0.0.1:0",
			Contract: filepath.Join(repo, "contract/generated"),
			Root:     root,
			Plugins:  t.TempDir(),
			Log:      lineLog{t},
		})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	call := func(run *Running, method, params string) map[string]json.RawMessage {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)))
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var answer map[string]json.RawMessage
		if err := json.Unmarshal(body, &answer); err != nil {
			t.Fatalf("%s: %v (%s)", method, err, body)
		}
		if answer["error"] != nil {
			t.Fatalf("%s: %s", method, answer["error"])
		}
		return answer
	}

	first := open()
	const saved = `{"provider":"claude","model":"opus","level":"High","fast":true,"ultracode":false,"permission":"full"}`
	call(first, "data.set", `{"plugin":"code","key":"defaults/model","value":`+saved+`}`)
	call(first, "data.set", `{"plugin":"code","key":"shortcut/keymap","value":{"thread-previous":"cmd-shift-k"}}`)
	first.Close()

	// The restart: a fresh hub and store over the same root.
	again := open()
	defer again.Close()
	var got struct {
		Value map[string]any `json:"value"`
	}
	if err := json.Unmarshal(call(again, "data.get", `{"plugin":"code","key":"defaults/model"}`)["result"], &got); err != nil {
		t.Fatal(err)
	}
	if got.Value["model"] != "opus" || got.Value["level"] != "High" || got.Value["permission"] != "full" || got.Value["fast"] != true {
		t.Fatalf("defaults after restart: %v", got.Value)
	}
	var keymap struct {
		Value map[string]string `json:"value"`
	}
	if err := json.Unmarshal(call(again, "data.get", `{"plugin":"code","key":"shortcut/keymap"}`)["result"], &keymap); err != nil {
		t.Fatal(err)
	}
	if keymap.Value["thread-previous"] != "cmd-shift-k" {
		t.Fatalf("keymap after restart: %v", keymap.Value)
	}
}
