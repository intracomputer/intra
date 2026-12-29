package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The MCP door by its answers alone: the person hands a token out and takes it back, a token is shown and
// may call what it was granted and nothing else, and what it changes reaches whoever follows it.
func TestAnMCPTokenOpensWhatItWasGivenUntilItIsTakenBack(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plugins, "board"), 0o755); err != nil {
		t.Fatal(err)
	}
	set, _, err := LoadRegistry(filepath.Join(repo, "contract/generated"))
	if err != nil {
		t.Fatal(err)
	}
	major := strings.Split(set.Contract()["theme"].Version, ".")[0]
	board := `{"name":"Board","uses":{"routes":["theme@` + major + `"]},"permissions":["theme.read","theme.write"]}`
	if err := os.WriteFile(filepath.Join(plugins, "board", "plugin.json"), []byte(board), 0o644); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: plugins, Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	send := func(method, path, token, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, method, run.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	type reply struct {
		URL, Token string
		Result     json.RawMessage
		Error      struct{ Code int }
	}
	post := func(path, token, body string) (got reply) {
		t.Helper()
		raw, _ := io.ReadAll(send(http.MethodPost, path, token, body).Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("%s: %s", path, raw)
		}
		return got
	}

	agent := post("/mcp/token", run.Person, `{"agent":true}`).Token
	given := post("/mcp/token", run.Person, `{"thread":"t1"}`)
	board, err = run.book.Issue("board")
	if err != nil || agent == "" || given.Token == "" || given.URL != run.URL+"/mcp" {
		t.Fatalf("the person got no tokens: %+v %v", given, err)
	}
	for name, token := range map[string]string{"a stranger": "nobody", "an agent": agent, "a plug-in": board} {
		if got := post("/mcp/token", token, `{"agent":true}`); got.Error.Code != forbidden || got.Token != "" {
			t.Fatalf("%s handed out a token: %+v", name, got)
		}
	}
	if got := post("/mcp/token", run.Person, `{"plugin":"board"}`); got.Error.Code != invalidParams || got.Token != "" {
		t.Fatalf("a plug-in's token was handed out: %+v", got)
	}

	mcp := func(token, method, params string) reply {
		t.Helper()
		return post("/mcp", token, `{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":`+params+`}`)
	}
	if got := mcp(board, "initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}`); !strings.Contains(string(got.Result), `"tools"`) || strings.Contains(string(got.Result), "You have a browser") {
		t.Fatalf("initialize: %s", got.Result)
	}
	if resp := send(http.MethodPost, "/mcp", board, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("a notification: %d", resp.StatusCode)
	}
	// Both are shown the theme; the plug-in nothing it wasn't granted but its own data's, and nobody what
	// isn't an agent's.
	for name, token := range map[string]string{"an agent": agent, "a plug-in": board} {
		var listed struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(mcp(token, "tools/list", `{}`).Result, &listed)
		names := map[string]bool{}
		for _, tool := range listed.Tools {
			names[tool.Name] = true
			if set, _, _ := strings.Cut(tool.Name, "_"); name == "a plug-in" && set != "theme" && set != "storage" {
				t.Errorf("a plug-in is shown %s", tool.Name)
			}
		}
		if !names["theme_get"] || names["data_set"] || names["program_attach"] || names["browser_run"] {
			t.Errorf("%s is shown %v", name, names)
		}
	}

	follow := send(http.MethodPost, "/rpc", run.Person, `{"jsonrpc":"2.0","id":1,"method":"theme.get","params":{"watch":true}}`)
	lines := bufio.NewScanner(follow.Body)
	lines.Buffer(nil, maxMessage)
	if !lines.Scan() || !strings.Contains(lines.Text(), `"snapshot"`) {
		t.Fatalf("theme.get: %s", lines.Text())
	}
	if got := mcp(board, "tools/call", `{"name":"theme_set","arguments":{"theme":{"id":"own","label":"Agent","base":"intra","overrides":{}},"mode":"dark"}}`); !strings.Contains(string(got.Result), `"structuredContent"`) {
		t.Fatalf("theme_set: %+v", got)
	}
	if !lines.Scan() || !strings.Contains(lines.Text(), `"label":"Agent"`) {
		t.Fatalf("the follower missed the change: %s", lines.Text())
	}
	if got := mcp(board, "tools/call", `{"name":"mcpservers_request","arguments":{}}`); got.Error.Code != forbidden {
		t.Fatalf("a plug-in called what it wasn't granted: %+v", got)
	}

	// Only the person takes it back, and then it opens nothing.
	taken := `{"token":"` + given.Token + `"}`
	if resp := send(http.MethodDelete, "/mcp/token", agent, taken); resp.StatusCode == http.StatusNoContent {
		t.Fatal("an agent took a token back")
	}
	if got := mcp(given.Token, "tools/list", `{}`); got.Result == nil {
		t.Fatalf("the token ended by an agent's word: %+v", got)
	}
	if resp := send(http.MethodDelete, "/mcp/token", run.Person, taken); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("taking it back: %d", resp.StatusCode)
	}
	if resp := send(http.MethodPost, "/mcp", given.Token, `{"jsonrpc":"2.0","id":8,"method":"tools/list"}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a token taken back still opens the door: %d", resp.StatusCode)
	}
	if got := post("/rpc", given.Token, `{"jsonrpc":"2.0","id":9,"method":"theme.get","params":{}}`); got.Error.Code != forbidden {
		t.Fatalf("a token taken back still calls: %+v", got)
	}
}
