package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sampleRoutes is the routes.json of the test's own plug-in: one tool, sample.add
// (testdata/samplestub serves it).
const sampleRoutes = `{
  "set": "sample",
  "version": "0.1.0",
  "description": "The sample's routes.",
  "types": {},
  "routes": [
    {
      "name": "sample.add",
      "description": "Add an item.",
      "access": "write",
      "agents": true,
      "permission": "sample.write",
      "budgetMs": 200,
      "input": {
        "description": "The new item.",
        "type": "object",
        "properties": {
          "title": { "description": "Not empty.", "type": "string" },
          "body": { "description": "Its text.", "type": "string" }
        },
        "required": ["title"]
      },
      "output": {
        "description": "The item as kept.",
        "type": "object",
        "properties": {
          "item": {
            "description": "The item.",
            "type": "object",
            "properties": {
              "id": { "description": "Its id.", "type": "string" },
              "title": { "description": "Its title.", "type": "string" },
              "body": { "description": "Its text.", "type": "string" }
            },
            "required": ["id", "title", "body"]
          }
        },
        "required": ["item"]
      },
      "example": {
        "input": { "title": "Groceries" },
        "output": { "item": { "id": "a", "title": "Groceries", "body": "" } }
      }
    }
  ]
}`

// A plug-in's routes.json is its tools: the hub serves a plug-in's add tool
// to agents over MCP and in GET /catalogue, its program writes the plug-in's own data, and a plug-in
// whose routes.json is wrong is refused alone. A plug-in that is gone takes its tool with it: the hub
// starts over the data, provider choice and place it left, and the data is there if it returns.
func TestAPluginDeclaresItsOwnTools(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	plugins := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(filepath.Join(plugins, "bad"), 0o755); err != nil {
		t.Fatal(err)
	}
	providerPlugin(t, plugins, "sample", []string{"sample@0"}, []string{goProgram(t, "samplestub")}, sampleRoutes)
	_ = os.WriteFile(filepath.Join(plugins, "bad/plugin.json"), []byte(`{"name": "Bad"}`), 0o644)
	_ = os.WriteFile(filepath.Join(plugins, "bad/routes.json"), []byte(`{"set": "sample", "version": "0.1.0", "description": "Not its id.", "routes": []}`), 0o644)
	var logs bytes.Buffer
	start := func() *Running {
		t.Helper()
		run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: plugins, Log: &logs})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	post := func(run *Running, path, token, body string) map[string]json.RawMessage {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer map[string]json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return answer
	}
	items := func(run *Running) string {
		t.Helper()
		answer := post(run, "/rpc", run.Person, `{"jsonrpc":"2.0","id":1,"method":"data.list","params":{"plugin":"sample","prefix":"items/"}}`)
		if answer["error"] != nil {
			t.Fatalf("data.list: %s", answer["error"])
		}
		return string(answer["result"])
	}

	run := start()
	if !strings.Contains(logs.String(), "plug-in bad is refused: routes.json: set is \"sample\"") {
		t.Fatalf("the bad plug-in was not refused by name:\n%s", logs.String())
	}
	agentOf := func(run *Running) (agent string) {
		t.Helper()
		_ = json.Unmarshal(post(run, "/mcp/token", run.Person, `{"agent":true}`)["token"], &agent)
		return agent
	}
	// offered says whether tools/list has sample_add, and what it requires.
	offered := func(run *Running) (string, bool) {
		t.Helper()
		var listed struct {
			Tools []struct {
				Name        string
				InputSchema struct{ Required []string }
			}
		}
		if err := json.Unmarshal(post(run, "/mcp", agentOf(run), `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)["result"], &listed); err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		for _, tool := range listed.Tools {
			if tool.Name == "sample_add" {
				return strings.Join(tool.InputSchema.Required, ","), true
			}
		}
		return "", false
	}
	agent := agentOf(run)
	if required, ok := offered(run); !ok || required != "title" {
		t.Fatalf("tools/list has no sample_add taking a title (offered %v, requires %q)", ok, required)
	}
	called := post(run, "/mcp", agent, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"sample_add","arguments":{"title":"Groceries","body":"Milk"}}}`)
	if called["error"] != nil || !strings.Contains(string(called["result"]), `Groceries`) {
		t.Fatalf("sample_add: %s %s", called["error"], called["result"])
	}
	refused := post(run, "/mcp", agent, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"sample_add","arguments":{"title":" "}}}`)
	if !strings.Contains(string(refused["error"]), "-32602") {
		t.Fatalf("an empty title was not refused: %s", refused["error"])
	}
	resp, err := http.Get(run.URL + "/catalogue")
	if err != nil {
		t.Fatal(err)
	}
	catalogue, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(catalogue, []byte(`"set":"sample"`)) {
		t.Fatalf("GET /catalogue has no sample set")
	}
	if got := items(run); !strings.Contains(got, `"title":"Groceries"`) {
		t.Fatalf("the item is not in the plug-in's data: %s", got)
	}
	for _, left := range []string{
		`{"jsonrpc":"2.0","id":6,"method":"shell.set","params":{"sidebarWidth":264,"sidebarCollapsed":false,"rightPanelWidth":340,"place":"sample"}}`,
	} {
		if answer := post(run, "/rpc", run.Person, left); answer["error"] != nil {
			t.Fatalf("%s: %s", left, answer["error"])
		}
	}
	run.Close()

	before := logs.Len()
	gone := filepath.Join(t.TempDir(), "sample")
	if err := os.Rename(filepath.Join(plugins, "sample"), gone); err != nil {
		t.Fatal(err)
	}
	run = start()
	if _, ok := offered(run); ok {
		t.Fatal("agents are still offered the tool of a plug-in that is gone")
	}
	run.Close()
	for _, line := range strings.Split(logs.String()[before:], "\n") {
		if strings.Contains(line, "sample") && !strings.Contains(line, "plug-in bad is refused") {
			t.Fatalf("the hub complained about a plug-in that is gone: %s", line)
		}
	}

	if err := os.Rename(gone, filepath.Join(plugins, "sample")); err != nil {
		t.Fatal(err)
	}
	run = start()
	defer run.Close()
	if got := items(run); !strings.Contains(got, `"title":"Groceries"`) {
		t.Fatalf("the item did not survive the restarts: %s", got)
	}
}
