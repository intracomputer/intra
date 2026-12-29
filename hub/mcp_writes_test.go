package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The write faces through the MCP door, end to end on an isolated hub: threads_start and
// threads_send as an agent's token (what the intra CLI mints), and browser_import_run as the
// person's, since importing another browser's logins is the person's press alone (wire.go).
// Never his hub or his providers: a throwaway root, the mock provider behind the shim and a
// stub standing in for Chromium's browser shell.
func TestMCPWriteFaces(t *testing.T) {
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  pluginsFolder(t, repo, "plugins/theme"),
		Log:      lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	stub := &stubShell{}
	set := run.Hub.Registry.Contract()["browser"]
	stub.set, _ = json.Marshal(map[string]any{"set": "browser", "version": set.Version, "routes": set.Routes})
	shell := serveStub(t, run, stub)
	if result, rerr := browserCall(t, run, run.Person, "program.attach", fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, shell.URL)); result != `{"refused":[]}` {
		t.Fatalf("attach stub shell: %s %s", result, rerr)
	}

	post := func(path, token, body string) map[string]json.RawMessage {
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
	// The agent's token, as the CLI mints it: every route marked for agents, no others.
	var agent struct{ Token string }
	_ = json.Unmarshal(post("/mcp/token", run.Person, `{"agent":true}`)["token"], &agent.Token)
	if agent.Token == "" {
		t.Fatal("the person minted no agent token")
	}
	// One tool call through the door: its route's answer, or a JSON-RPC error.
	call := func(token, name, arguments string) map[string]json.RawMessage {
		t.Helper()
		return post("/mcp", token, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`)
	}
	// The route's answer (the tool result's structuredContent), or the JSON-RPC error.
	answered := func(answer map[string]json.RawMessage, what string) json.RawMessage {
		t.Helper()
		if answer["error"] != nil {
			t.Fatalf("%s: %s", what, answer["error"])
		}
		var result struct {
			Structured json.RawMessage `json:"structuredContent"`
		}
		if err := json.Unmarshal(answer["result"], &result); err != nil || result.Structured == nil {
			t.Fatalf("%s: no structured answer: %s %v", what, answer["result"], err)
		}
		return result.Structured
	}

	// threads.start: the agent opens a thread on the mock provider.
	var started struct {
		Thread struct{ Id string } `json:"thread"`
	}
	rawStart := answered(call(agent.Token, "threads_start", `{"provider":"mock","cwd":null,"title":"MCP writes"}`), "threads_start")
	_ = json.Unmarshal(rawStart, &started)
	if started.Thread.Id == "" {
		t.Fatalf("threads_start answered no thread: %s", rawStart)
	}
	// threads.send: the text reaches the thread as its user row (the run lands it a moment
	// after the call answers, so the thread is read again until it is there).
	answered(call(agent.Token, "threads_send", fmt.Sprintf(`{"threadId":%q,"text":"hello from the door"}`, started.Thread.Id)), "threads_send")
	follow := func() json.RawMessage {
		return answered(call(agent.Token, "threads_read", fmt.Sprintf(`{"thread":%q}`, started.Thread.Id)), "threads_read")
	}
	followed := follow()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(string(followed), "hello from the door"); followed = follow() {
		if time.Now().After(deadline) {
			t.Fatalf("the sent text is not in the thread: %s", followed)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// browser.import-run is the person's press alone and no MCP tool (agents: false): the
	// door must offer it to nobody, and the person's own call reaches the shell end to end.
	var noTool struct{ Code int }
	if refused := call(run.Person, "browser_import_run", `{"source":"chrome","profile":"Default","confirmed":true,"kinds":["bookmarks"],"into":"work"}`); refused["error"] == nil || json.Unmarshal(refused["error"], &noTool) != nil || noTool.Code != invalidParams {
		t.Fatalf("the MCP door offered browser_import_run: %v", refused)
	}
	if result, rerr := browserCall(t, run, run.Person, "browser.import-run", `{"source":"chrome","profile":"Default","confirmed":true,"kinds":["bookmarks"],"into":"work"}`); rerr != "" || !stub.saw("browser.import-run") {
		t.Fatalf("the person's browser.import-run: %s %s", result, rerr)
	}
	// And an agent's is refused before the shell sees it: it would plant another browser's logins.
	if _, rerr := browserCall(t, run, agent.Token, "browser.import-run", `{"source":"chrome","profile":"Default","confirmed":true,"kinds":["bookmarks"],"into":"work"}`); !strings.Contains(rerr, "only the person") {
		t.Fatalf("an agent imported from another browser: %s", rerr)
	}
}
