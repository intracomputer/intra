package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type connectedServers struct {
	*engineHub
	root string
	log  *keptLog
}

func startWithServers(t *testing.T, env ...string) connectedServers {
	t.Helper()
	repo, _ := filepath.Abs("..")
	root, log := t.TempDir(), &keptLog{also: lineLog{t}}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  pluginsFolder(t, repo),
		Log:      log,
		Env: map[string][]string{"agents": append([]string{
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", "INTRA_CLAUDE_BINARY=/nonexistent/claude",
		}, env...)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return connectedServers{&engineHub{t: t, run: run}, root, log}
}

type addedServer struct {
	Server struct {
		ID       string
		Status   string
		Accounts []struct{ ID string }
	}
}

func (h connectedServers) change(method, params string, args ...any) addedServer {
	h.t.Helper()
	var out addedServer
	if err := json.Unmarshal(h.must("mcpservers."+method, fmt.Sprintf(params, args...)), &out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// Every kind of server a person can have: a local one, a remote one with two accounts, one switched
// off, one not signed in and one that does not start.
func (h connectedServers) add() {
	h.t.Helper()
	h.change("add", `{"name":"My files","kind":"local","command":"/bin/cat","args":["-u"],"env":{"FILES_KEY":"secret-env"},"auth":"none"}`)
	remote := h.change("add", `{"name":"Tracker","kind":"remote","url":"https://tracker.example/mcp","auth":"bearer"}`).Server
	h.change("connect-key", `{"serverId":%q,"accountId":%q,"key":"secret-home"}`, remote.ID, remote.Accounts[0].ID)
	work := h.change("add-account", `{"serverId":%q,"name":"Work"}`, remote.ID).Server.Accounts[1].ID
	h.change("connect-key", `{"serverId":%q,"accountId":%q,"key":"secret-work"}`, remote.ID, work)
	h.change("set-active-account", `{"serverId":%q,"accountId":%q}`, remote.ID, work)
	off := h.change("add", `{"name":"Off","kind":"local","command":"/bin/cat","env":{"OFF_KEY":"secret-off"},"auth":"none"}`).Server
	h.change("set-enabled", `{"id":%q,"enabled":false}`, off.ID)
	h.change("add", `{"name":"Mail","kind":"remote","url":"https://mail.example/mcp","auth":"bearer"}`)
	h.change("add", `{"name":"Broken","kind":"local","command":"/nonexistent/server","auth":"none"}`)
}

// The chat has its reply, and one notice for each server it goes without.
func (h connectedServers) says(t *testing.T, thread, reply string) {
	t.Helper()
	h.saysWithout(t, thread, reply, "Broken did not start, so this chat goes on without it. Check it in Settings, MCP.", needsSignIn)
}

const needsSignIn = "Mail needs you to sign in, so this chat goes on without it. Sign in from Settings, MCP."

func (h connectedServers) saysWithout(t *testing.T, thread, reply string, want ...string) {
	t.Helper()
	followUntilIdle(t, h.engineHub, thread)
	var said []string
	until(t, "the chat says which servers it goes without", func() bool {
		said = nil
		for _, row := range claudeRowsNow(t, h.engineHub, thread) {
			said = append(said, row.Kind+": "+row.Text)
		}
		all := strings.Join(said, "\n")
		for _, notice := range want {
			if !strings.Contains(all, notice) {
				return false
			}
		}
		return true
	})
	all := strings.Join(said, "\n")
	if strings.Count(all, "notice: ") != len(want) || !strings.Contains(all, reply) {
		t.Fatalf("the chat says:\n%s", all)
	}
}

// No secret is anywhere but where the servers are kept.
func (h connectedServers) keepsSecrets(t *testing.T) {
	t.Helper()
	places := map[string][]byte{"the hub's log": []byte(h.log.String()), "mcpservers.list": h.must("mcpservers.list", `{}`)}
	_ = filepath.WalkDir(h.root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() && entry.Name() != "mcpservers.json" {
			places[path], _ = os.ReadFile(path)
		}
		return nil
	})
	for place, data := range places {
		if at := bytes.Index(data, []byte("secret-")); at >= 0 {
			t.Errorf("a secret is in %s: %s", place, data[max(0, at-80):min(len(data), at+30)])
		}
	}
}

// What the CLI was given holds the enabled servers with the active account, and nothing of the rest.
func givesServers(t *testing.T, given string) {
	t.Helper()
	for _, want := range []string{"My-files", "/bin/cat", "secret-env", "Tracker", "https://tracker.example/mcp", "Bearer secret-work", "Broken"} {
		if !strings.Contains(given, want) {
			t.Errorf("the CLI was not given %s: %s", want, given)
		}
	}
	for _, never := range []string{"secret-home", "secret-off", "mail.example"} {
		if strings.Contains(given, never) {
			t.Errorf("the CLI was given %s: %s", never, given)
		}
	}
}

func linesWith(t *testing.T, path, has string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, has) {
			found = append(found, line)
		}
	}
	return strings.Join(found, "\n")
}

func TestClaudeHasTheConnectedServers(t *testing.T) {
	t.Parallel()
	test, _ := filepath.Abs("../plugins/agents/test")
	log := filepath.Join(t.TempDir(), "claude.log")
	h := startWithServers(t, "INTRA_CLAUDE_BINARY="+filepath.Join(test, "claude.py"),
		"CLAUDE_RECORDING="+recordingOf(t, "t3code/multi_turn/claude_transcript"), "CLAUDE_LOG="+log)
	h.add()
	thread := startClaude(t, h.engineHub, "Hello")
	h.says(t, thread, "assistant")
	givesServers(t, linesWith(t, log, `"servers"`))
	if argv := linesWith(t, log, `"argv"`); argv == "" || strings.Contains(argv, "secret-") {
		t.Errorf("Claude's command line: %s", argv)
	}
	h.keepsSecrets(t)
}

func TestCodexHasTheConnectedServers(t *testing.T) {
	t.Parallel()
	test, _ := filepath.Abs("../plugins/agents/test")
	log := filepath.Join(t.TempDir(), "codex.log")
	h := startWithServers(t, "INTRA_CODEX_BINARY="+filepath.Join(test, "codex.py"),
		"CODEX_RECORDING="+recordingOf(t, "t3code/simple/codex_transcript"), "CODEX_FAKE_LOG="+log)
	h.add()
	thread := codexHub{h.engineHub, log}.start(t, "Hello")
	h.says(t, thread, "assistant")
	givesServers(t, linesWith(t, log, `"method":"thread/start"`))
	h.keepsSecrets(t)
}

func TestOpenCodeHasTheConnectedServers(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "opencode.log")
	h := startWithServers(t, openCodeEnv(log)...)
	h.add()
	thread := openCodeHub{h.engineHub, log}.start(t, "Hello")
	h.says(t, thread, "Hello from OpenCode.")
	givesServers(t, linesWith(t, log, `/api/experimental/mcp/`))
	h.keepsSecrets(t)
}

// It never says that a server did not start.
func TestAntigravityHasTheConnectedServers(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "agy.log")
	h := startWithServers(t, antigravityEnv(log)...)
	h.add()
	thread := antigravityHub{h.engineHub, log}.start(t, "Hello")
	h.saysWithout(t, thread, "Hello from Antigravity.", needsSignIn)
	givesServers(t, linesWith(t, log, `"method":"session/new"`))
	h.keepsSecrets(t)
}

// Only the program that runs the agents is given the sign-ins.
func TestNobodyElseIsHandedTheConnectedServers(t *testing.T) {
	t.Parallel()
	h := startWithServers(t)
	h.add()
	if err := h.run.book.Declare(Manifest{Plugin: "board", Permissions: []string{"mcpservers.read", "mcpservers.write"}}); err != nil {
		t.Fatal(err)
	}
	if err := h.run.book.Grant("board", "mcpservers.read", "mcpservers.write"); err != nil {
		t.Fatal(err)
	}
	plugin, err := h.run.book.Issue("board")
	if err != nil {
		t.Fatal(err)
	}
	for who, token := range map[string]string{"the person": h.run.Person, "an agent": mintAgentToken(t, h.run), "another plug-in": plugin} {
		if said := callErr(t, h.run, token, "mcpservers.hand-over", `{}`); said == "" {
			t.Errorf("%s was handed the connected servers", who)
		}
	}
}

// A sign-in near its end is renewed before a chat gets it. A server too busy to renew it changes
// nothing; one that ended it has the chat ask for a new one.
func TestConnectedServerSignInIsRenewed(t *testing.T) {
	t.Parallel()
	var status, asked int
	var answer string
	var mu sync.Mutex
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		here := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			fmt.Fprintf(w, `{"authorization_servers":[%q]}`, here)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q}`, here+"/authorize", here+"/token", here+"/register")
		case "/register":
			fmt.Fprint(w, `{"client_id":"intra-client"}`)
		case "/token":
			mu.Lock()
			defer mu.Unlock()
			asked++
			if status != 0 {
				w.WriteHeader(status)
				fmt.Fprint(w, answer)
				return
			}
			_ = r.ParseForm()
			token := "secret-first"
			if r.Form.Get("grant_type") == "refresh_token" {
				token = "secret-renewed"
			}
			fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"secret-refresh","expires_in":60}`, token)
		}
	}))
	defer auth.Close()
	log := filepath.Join(t.TempDir(), "opencode.log")
	h := startWithServers(t, openCodeEnv(log)...)
	server := h.change("add", `{"name":"Notes","kind":"remote","url":%q,"auth":"oauth"}`, auth.URL+"/mcp").Server
	var flow struct{ FlowID, AuthorizeURL string }
	if err := json.Unmarshal(h.must("mcpservers.connect-oauth-start", fmt.Sprintf(`{"serverId":%q,"accountId":%q}`, server.ID, server.Accounts[0].ID)), &flow); err != nil {
		t.Fatal(err)
	}
	_, state, _ := strings.Cut(flow.AuthorizeURL, "state=")
	state, _, _ = strings.Cut(state, "&")
	back, err := http.Get(h.run.URL + "/mcp/oauth/callback?code=c&state=" + state)
	if err != nil {
		t.Fatal(err)
	}
	back.Body.Close()
	h.must("mcpservers.connect-oauth-poll", fmt.Sprintf(`{"flowId":%q}`, flow.FlowID))

	code := openCodeHub{h.engineHub, log}
	followUntilIdle(t, h.engineHub, code.start(t, "Hello"))
	if given := linesWith(t, log, "/api/experimental/mcp/"); !strings.Contains(given, "Bearer secret-renewed") {
		t.Fatalf("the CLI was given a sign-in about to end: %s", given)
	}

	says := func(with int, body string) {
		mu.Lock()
		defer mu.Unlock()
		status, answer, asked = with, body, 0
	}
	settings := func() string {
		var listed struct{ Servers []struct{ Status string } }
		_ = json.Unmarshal(h.must("mcpservers.list", `{}`), &listed)
		return fmt.Sprint(listed.Servers)
	}
	for with, body := range map[int]string{
		http.StatusTooManyRequests: "slow down",
		http.StatusRequestTimeout:  "",
		http.StatusBadRequest:      `{"error":"temporarily_unavailable"}`,
	} {
		says(with, body)
		thread := code.start(t, "Hello while it is busy")
		followUntilIdle(t, h.engineHub, thread)
		mu.Lock()
		if asked == 0 {
			t.Errorf("%d: the server was not asked to renew the sign-in", with)
		}
		mu.Unlock()
		if got := settings(); got != "[{connected}]" {
			t.Errorf("a server that answered %d ended the sign-in: Settings shows %s", with, got)
		}
	}

	says(http.StatusBadRequest, `{"error":"invalid_grant"}`)
	thread := code.start(t, "Hello again")
	followUntilIdle(t, h.engineHub, thread)
	until(t, "the chat asks for a sign-in", func() bool {
		return strings.Contains(fmt.Sprint(claudeRowsNow(t, h.engineHub, thread)), "Notes needs you to sign in")
	})
	if got := settings(); got != "[{expired}]" {
		t.Errorf("Settings shows %s", got)
	}
	h.keepsSecrets(t)
}
