package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Codex in a chat is given Intra's own server, and the browser works through it (#1895): it reads a
// page, works one that changes after a click, and works in a tab the person has open.
func TestCodexWorksInTheBrowser(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins := pluginsFolder(t, repo, "plugins/browser", "plugins/code")
	putCommand(t, filepath.Dir(plugins))
	log := filepath.Join(t.TempDir(), "codex.log")
	run, shell := startBrowserStubWith(t, plugins, t.TempDir(), false, map[string][]string{"agents": {
		"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_BINARY=/nonexistent/claude", "INTRA_CLAUDE_MANIFEST_URL=",
		"INTRA_CODEX_BINARY=" + filepath.Join(repo, "plugins/agents/test/codex.py"),
		"CODEX_RECORDING=" + recordingOf(t, "codex_mcp"),
		"CODEX_FAKE_LOG=" + log,
	}})
	waitForRoute(t, run, "browser.run")
	h := codexHub{&engineHub{t: t, run: run}, log}
	claudeRows(t, h.engineHub, h.start(t, "look it up"))
	shell.mu.Lock()
	shell.opened = []stubTab{{ID: "100", Window: "1", URL: "https://example.com/", Title: "Example Domain", Active: true}}
	shell.mu.Unlock()
	codex := h.server(t, "intra")

	if told := codex.ask("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"codex","version":"1"}}`); !strings.Contains(told, "You have a browser") {
		t.Fatalf("Codex is not told of the browser: %s", told)
	}
	if tools := codex.ask("tools/list", `{}`); !strings.Contains(tools, `"browser_run"`) || strings.Contains(tools, `"browser_open"`) {
		t.Fatalf("Codex's tools: %s", tools)
	}
	for _, task := range []struct{ script, did string }{
		{`await open("https://example.org/"); await page.snapshot()`, "Opened example.org, read “Example Domain”"},
		{`await page.getByRole("heading").click(); await page.getByText("Example").waitFor(); await page.text()`, "Clicked “Example Domain”, read “Example Domain”"},
		{`await attach("100"); await page.getByRole("heading").fill("Porto")`, "Typed into “Example Domain”"},
	} {
		script, _ := json.Marshal(task.script)
		if told := codex.ask("tools/call", fmt.Sprintf(`{"name":"browser_run","arguments":{"script":%s}}`, script)); !strings.Contains(told, "Did: "+task.did) {
			t.Errorf("Codex ran %s: %s", task.script, told)
		}
	}
}

// mcpServer is a server a chat's Codex was given, run as Codex runs it.
type mcpServer struct {
	t   *testing.T
	in  *json.Encoder
	out *bufio.Reader
}

func (h codexHub) server(t *testing.T, name string) mcpServer {
	t.Helper()
	var asked struct {
		Params struct{ Config map[string]json.RawMessage }
	}
	var given struct {
		Command string
		Args    []string
		Env     map[string]string
	}
	if err := json.Unmarshal([]byte(h.sent("thread/start")[0]), &asked); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(asked.Params.Config["mcp_servers."+name], &given); err != nil {
		t.Fatalf("Codex was given no server %s: %v", name, err)
	}
	server := exec.Command(given.Command, given.Args...)
	server.Env = os.Environ()
	for key, value := range given.Env {
		server.Env = append(server.Env, key+"="+value)
	}
	in, _ := server.StdinPipe()
	out, _ := server.StdoutPipe()
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = server.Wait()
	})
	return mcpServer{t, json.NewEncoder(in), bufio.NewReader(out)}
}

// ask is one request's answer, as the server wrote it.
func (s mcpServer) ask(method, params string) string {
	s.t.Helper()
	_ = s.in.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": json.RawMessage(params)})
	line, err := s.out.ReadString('\n')
	if err != nil {
		s.t.Fatalf("%s: %v", method, err)
	}
	return line
}
