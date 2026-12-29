package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// MCP server management on a throwaway hub: the person adds a custom server, connects it with an
// API key, adds and switches accounts, and an agent's change request changes nothing until the
// person allows it. Secrets (keys, tokens, env) are stored but never answered back.
func TestMCPServers(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  pluginsFolder(t, repo, "plugins/theme"),
		Log:      lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	call := func(token, method, params string) map[string]json.RawMessage {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)))
		req.Header.Set("Authorization", "Bearer "+token)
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
	var asMap = func(raw json.RawMessage) map[string]any {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("not an object: %s", raw)
		}
		return m
	}
	result := func(token, method, params string) map[string]any {
		return asMap(call(token, method, params)["result"])
	}
	serverOf := func(out map[string]any) map[string]any {
		s, _ := out["server"].(map[string]any)
		if s == nil {
			t.Fatalf("no server in %v", out)
		}
		return s
	}

	// Add a remote server: it starts not signed in, with no secret anywhere in the answer.
	added := serverOf(result(run.Person, "mcpservers.add",
		`{"name":"Linear","kind":"remote","url":"https://mcp.linear.example/mcp","auth":"bearer"}`))
	if added["name"] != "Linear" || added["status"] != "not-signed-in" {
		t.Fatalf("added server: %v", added)
	}
	serverID, _ := added["id"].(string)
	if serverID == "" {
		t.Fatalf("server has no id: %v", added)
	}
	accounts, _ := added["accounts"].([]any)
	if len(accounts) != 1 {
		t.Fatalf("a new server carries its first account: %v", added["accounts"])
	}
	first := accounts[0].(map[string]any)
	accountID, _ := first["id"].(string)
	if first["hasSecret"] == true {
		t.Fatalf("a fresh account claims a secret: %v", first)
	}

	// Connect with an API key: connected now, and the key itself is never handed back.
	connected := serverOf(result(run.Person, "mcpservers.connect-key",
		fmt.Sprintf(`{"serverId":%q,"accountId":%q,"key":"lin_secret_key_123"}`, serverID, accountID)))
	if connected["status"] != "connected" {
		t.Fatalf("key connect: %v", connected)
	}
	if strings.Contains(fmt.Sprint(connected), "lin_secret_key_123") {
		t.Fatalf("the API key leaked into the answer: %v", connected)
	}

	// Sign the account out: the secret goes, the account stays, and the server is not signed in.
	signedOut := serverOf(result(run.Person, "mcpservers.disconnect-account",
		fmt.Sprintf(`{"serverId":%q,"accountId":%q}`, serverID, accountID)))
	if signedOut["status"] != "not-signed-in" {
		t.Fatalf("sign-out did not clear the sign-in: %v", signedOut)
	}
	serverOf(result(run.Person, "mcpservers.connect-key",
		fmt.Sprintf(`{"serverId":%q,"accountId":%q,"key":"lin_secret_key_123"}`, serverID, accountID)))

	// A refusal about one input names it, so the form shows the message under that field.
	for _, c := range []struct{ params, field string }{
		{`{"name":" ","kind":"remote","url":"https://x.example/mcp","auth":"none"}`, "name"},
		{`{"name":"X","kind":"remote","url":"ftp://x.example","auth":"none"}`, "url"},
		{`{"name":"X","kind":"local","command":" ","auth":"none"}`, "command"},
	} {
		if msg, field := callFieldErr(t, run, run.Person, "mcpservers.add", c.params); msg == "" || field != c.field {
			t.Fatalf("mcpservers.add %s: refused %q naming field %q, want %q", c.params, msg, field, c.field)
		}
	}

	// A second account with a taken name is refused; a free name is fine, and switching is by id.
	added2 := serverOf(result(run.Person, "mcpservers.add-account",
		fmt.Sprintf(`{"serverId":%q,"name":"Work"}`, serverID)))
	accts := added2["accounts"].([]any)
	workID, _ := accts[1].(map[string]any)["id"].(string)
	if msg := callErr(t, run, run.Person, "mcpservers.add-account",
		fmt.Sprintf(`{"serverId":%q,"name":"Work"}`, serverID)); !strings.Contains(msg, "Work") {
		t.Fatalf("a taken account name was not refused with the name: %q", msg)
	}
	switched := serverOf(result(run.Person, "mcpservers.set-active-account",
		fmt.Sprintf(`{"serverId":%q,"accountId":%q}`, serverID, workID)))
	if switched["activeAccountId"] != workID {
		t.Fatalf("switch did not stick: %v", switched)
	}

	// The list reads back what was stored, still without the secret.
	listed := result(run.Person, "mcpservers.list", `{}`)
	servers, _ := listed["servers"].([]any)
	if len(servers) != 1 || strings.Contains(fmt.Sprint(listed), "lin_secret_key_123") {
		t.Fatalf("list: %v", listed)
	}

	// Its address changes and what was not named stays, the accounts too; a name another account has is refused.
	server := fmt.Sprintf(`"serverId":%q,"accountId":%q`, serverID, workID)
	moved := serverOf(result(run.Person, "mcpservers.update", fmt.Sprintf(`{"id":%q,"url":"https://moved.example/mcp"}`, serverID)))
	if moved["url"] != "https://moved.example/mcp" || moved["name"] != added["name"] || moved["activeAccountId"] != workID {
		t.Fatalf("update: %v", moved)
	}
	if msg := callErr(t, run, run.Person, "mcpservers.update", fmt.Sprintf(`{"id":%q,"url":"not an address"}`, serverID)); msg == "" {
		t.Fatal("an address that is none was taken")
	}
	renamed := serverOf(result(run.Person, "mcpservers.rename-account", fmt.Sprintf(`{%s,"name":" Studio "}`, server)))
	if got := renamed["accounts"].([]any)[1].(map[string]any); got["name"] != "Studio" || got["id"] != workID {
		t.Fatalf("rename: %v", renamed)
	}
	third := serverOf(result(run.Person, "mcpservers.add-account", fmt.Sprintf(`{"serverId":%q,"name":"Spare"}`, serverID)))
	if msg := callErr(t, run, run.Person, "mcpservers.rename-account", fmt.Sprintf(`{%s,"name":"Spare"}`, server)); !strings.Contains(msg, "Spare") {
		t.Fatalf("a taken name was given to another account: %q", msg)
	}
	// The account in use goes, and the first one that is left is used.
	left := serverOf(result(run.Person, "mcpservers.remove-account", fmt.Sprintf(`{%s}`, server)))
	if got := left["accounts"].([]any); len(got) != len(third["accounts"].([]any))-1 || left["activeAccountId"] != got[0].(map[string]any)["id"] {
		t.Fatalf("remove-account: %v", left)
	}
	if msg := callErr(t, run, run.Person, "mcpservers.set-active-account", fmt.Sprintf(`{%s}`, server)); msg == "" {
		t.Fatal("a removed account was switched to")
	}

	// The person's own switch: off sticks on the hub, and on again.
	serverOf(result(run.Person, "mcpservers.set-enabled", fmt.Sprintf(`{"id":%q,"enabled":false}`, serverID)))
	if got := result(run.Person, "mcpservers.list", `{}`)["servers"].([]any)[0].(map[string]any); got["enabled"] != false {
		t.Fatalf("disable did not stick: %v", got)
	}
	serverOf(result(run.Person, "mcpservers.set-enabled", fmt.Sprintf(`{"id":%q,"enabled":true}`, serverID)))
	if got := result(run.Person, "mcpservers.list", `{}`)["servers"].([]any)[0].(map[string]any); got["enabled"] != true {
		t.Fatalf("enable did not stick: %v", got)
	}

	// An agent asks for a change; nothing changes until the person allows it.
	agentToken := mintAgentToken(t, run)
	req := result(agentToken, "mcpservers.request",
		fmt.Sprintf(`{"action":"disable","serverId":%q,"reason":"too many tokens","from":"Claude"}`, serverID))
	pending, _ := req["request"].(map[string]any)
	requestID, _ := pending["id"].(string)
	if pending["status"] != "pending" || requestID == "" {
		t.Fatalf("agent request: %v", req)
	}
	listed2 := result(run.Person, "mcpservers.list", `{}`)
	if got := listed2["servers"].([]any)[0].(map[string]any); got["enabled"] != true {
		t.Fatalf("the agent's request applied itself: %v", got)
	}
	resolved := result(run.Person, "mcpservers.resolve-request",
		fmt.Sprintf(`{"id":%q,"allow":true}`, requestID))
	if resolved["request"].(map[string]any)["status"] != "done" {
		t.Fatalf("resolve: %v", resolved)
	}
	listed3 := result(run.Person, "mcpservers.list", `{}`)
	if got := listed3["servers"].([]any)[0].(map[string]any); got["enabled"] != false {
		t.Fatalf("allowed disable did not apply: %v", got)
	}

	// Remove the server; the list is empty again.
	result(run.Person, "mcpservers.remove", fmt.Sprintf(`{"id":%q}`, serverID))
	if got := result(run.Person, "mcpservers.list", `{}`)["servers"].([]any); len(got) != 0 {
		t.Fatalf("remove left servers: %v", got)
	}
}

// The OAuth connect, against a fake MCP authorization server (outside Intra, so faked at its
// wire): discovery, the browser address, the loopback callback, and the token exchange.
func TestMCPOAuthConnect(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var tokenPosts []url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"authorization_servers":[%q]}`, "http://"+r.Host)
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q}`,
			"http://"+r.Host+"/authorize", "http://"+r.Host+"/token", "http://"+r.Host+"/register")
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		fmt.Fprint(w, `{"client_id":"intra-client","client_secret":"reg-secret"}`)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		tokenPosts = append(tokenPosts, r.Form)
		mu.Unlock()
		w.Header().Set("content-type", "application/json")
		fmt.Fprint(w, `{"access_token":"oauth-access-123","refresh_token":"oauth-refresh-456","token_type":"Bearer"}`)
	})
	fake := httptest.NewServer(mux)
	defer fake.Close()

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

	call := func(token, method, params string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var answer struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(body, &answer); err != nil || answer.Error != nil {
			t.Fatalf("%s: %s", method, body)
		}
		var out map[string]any
		if err := json.Unmarshal(answer.Result, &out); err != nil {
			t.Fatalf("%s result: %s", method, answer.Result)
		}
		return out
	}

	added := call(run.Person, "mcpservers.add",
		fmt.Sprintf(`{"name":"FakeCRM","kind":"remote","url":%q,"auth":"oauth"}`, fake.URL+"/mcp"))["server"].(map[string]any)
	serverID := added["id"].(string)

	started := call(run.Person, "mcpservers.connect-oauth-start", fmt.Sprintf(`{"serverId":%q}`, serverID))
	authorizeURL, _ := started["authorizeUrl"].(string)
	flowID, _ := started["flowId"].(string)
	if !strings.HasPrefix(authorizeURL, fake.URL+"/authorize?") || flowID == "" {
		t.Fatalf("oauth start: %v", started)
	}
	if started["redirectUrl"] == "" {
		t.Fatalf("no redirectUrl: %v", started)
	}
	authorize, _ := url.Parse(authorizeURL)
	codeState := authorize.Query().Get("state")
	if codeState == "" {
		t.Fatalf("no redirect state: %v", started)
	}
	// The browser comes back to the hub's loopback callback with the code.
	cbURL := run.URL + "/mcp/oauth/callback?code=authcode1&state=" + url.QueryEscape(codeState)
	resp, err := http.Get(cbURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("callback: %d", resp.StatusCode)
	}
	// Polling finishes the exchange and connects the account, without leaking the token.
	polled := call(run.Person, "mcpservers.connect-oauth-poll", fmt.Sprintf(`{"flowId":%q}`, flowID))
	if polled["status"] != "done" || strings.Contains(fmt.Sprint(polled), "oauth-access-123") {
		t.Fatalf("oauth poll: %v", polled)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(tokenPosts) != 1 || tokenPosts[0].Get("code") != "authcode1" ||
		tokenPosts[0].Get("client_id") != "intra-client" {
		t.Fatalf("token exchange: %v", tokenPosts)
	}
	listed := call(run.Person, "mcpservers.list", `{}`)
	servers := listed["servers"].([]any)
	if got := servers[0].(map[string]any); got["status"] != "connected" {
		t.Fatalf("after oauth the server is not connected: %v", got)
	}
}

// callErr calls a route as token and returns its JSON-RPC error message, or "" when it answered.
func callErr(t *testing.T, run *Running, token, method, params string) string {
	t.Helper()
	msg, _ := callFieldErr(t, run, token, method, params)
	return msg
}

// callFieldErr is a refusal's message and the field it names (error.data.field), "" for none.
func callFieldErr(t *testing.T, run *Running, token, method, params string) (string, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var answer struct {
		Error *struct {
			Message string `json:"message"`
			Data    struct {
				Field string `json:"field"`
			} `json:"data"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	if answer.Error == nil {
		return "", ""
	}
	return answer.Error.Message, answer.Error.Data.Field
}

func mintAgentToken(t *testing.T, run *Running) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, run.URL+"/mcp/token", strings.NewReader(`{"agent":true}`))
	req.Header.Set("Authorization", "Bearer "+run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Token == "" {
		t.Fatalf("agent token: %s (%v)", body, err)
	}
	return out.Token
}
