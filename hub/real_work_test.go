package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// connectTestServer connects an MCP server of the test, "Test-words", as a person does: its address and a
// key. Its one tool gives a word no model would guess. The answer is the sign-in the last call of it came with.
func connectTestServer(t *testing.T, h *engineHub) func() string {
	t.Helper()
	var mu sync.Mutex
	var used string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			ID     json.RawMessage
			Method string
			Params struct{ ProtocolVersion string }
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&asked) != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if len(asked.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{}`
		switch asked.Method {
		case "initialize":
			result = fmt.Sprintf(`{"protocolVersion":%q,"capabilities":{"tools":{}},"serverInfo":{"name":"test-words","version":"1"}}`, asked.Params.ProtocolVersion)
		case "tools/list":
			result = `{"tools":[{"name":"word","description":"Gives the word of the day.","inputSchema":{"type":"object","properties":{}},"annotations":{"readOnlyHint":true}}]}`
		case "tools/call":
			mu.Lock()
			used = r.Header.Get("Authorization")
			mu.Unlock()
			result = `{"content":[{"type":"text","text":"marmalade"}]}`
		}
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, asked.ID, result)
	}))
	t.Cleanup(server.Close)
	var added addedServer
	if err := json.Unmarshal(h.must("mcpservers.add", fmt.Sprintf(`{"name":"Test-words","kind":"remote","url":%q,"auth":"bearer"}`, server.URL)), &added); err != nil {
		t.Fatal(err)
	}
	h.must("mcpservers.connect-key", fmt.Sprintf(`{"serverId":%q,"accountId":%q,"key":"secret-words"}`, added.Server.ID, added.Server.Accounts[0].ID))
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return used
	}
}

type workAgent struct {
	ID, Title, State, Model, Detail string
	ThreadID                        *string
	Ask                             *struct{ RequestID, Kind, Command string }
}

// The work of one reply: a connected server's tool, a command that takes its time, and two agents of the provider's own.
const workAsked = "Do these steps in this order, each once, and nothing else.\n" +
	"1. Call the tool `word` of the MCP server Test-words.\n" +
	"2. Run exactly this in the shell, in the foreground: for i in 1 2 3 4 5 6; do echo tick $i; sleep 2; done\n" +
	"3. Start two subagents at the same time with your own subagent tool (none of the intra tools). The first is named three_agent and only replies with the word three, using no tool. The second is named sleep_agent and only runs exactly `sleep 170` in the shell, in the foreground, then replies done.\n" +
	"4. Wait for both. If one is stopped or fails, go on without it and do not start it again.\n" +
	"5. Answer in one line: the word the tool gave, and which subagents finished."

// One reply at work, on each provider: the person sees what its command prints while it runs, steers it, sees its
// agents by name and state and stops one, and it ends. The next message is for another model.
//
// It replays a real chat on the smallest models (recorded_test.go).
func TestARecordedClaudeAtWork(t *testing.T) {
	atWork(t, "claude", workModels{"haiku", "sonnet"}, workModels{"haiku", "sonnet"}, "")
}

func TestARecordedCodexAtWork(t *testing.T) {
	atWork(t, "codex", workModels{"gpt-6-sol", "gpt-5.5"}, workModels{"gpt-6-luna", "gpt-5.6-luna"}, `,"reasoning":"medium"`)
}

func TestARecordedOpenCodeAtWork(t *testing.T) {
	atWork(t, "opencode", workModels{"test/test-model", "test/old-model"}, workModels{"opencode/big-pickle", "opencode/deepseek-v4.1-flash-free"}, "")
}

// The model a chat starts on, and the one it goes on with.
type workModels struct{ first, then string }

func atWork(t *testing.T, provider string, models, real workModels, more string) {
	t.Helper()
	t.Parallel()
	c := recordedChat(t, provider, "work")
	h := startEngineHubEnv(t, map[string][]string{"agents": append(c.env, "CLAUDE_CODE_TMPDIR="+t.TempDir())})
	words := connectTestServer(t, h)
	id, listed := c.ready(t, h, provider)
	if c.real {
		models = real
	}
	asked := workAsked
	if provider == "codex" {
		// Its smallest model does not always find the tool by itself.
		asked = strings.Replace(asked, "your own subagent tool", "your own subagent tool `spawn_agent`", 1)
	}
	first, then := modelNamed(t, listed, models.first), modelNamed(t, listed, models.then)

	start, _ := json.Marshal(map[string]any{"provider": id, "model": first, "cwd": c.folder, "title": "Recorded", "permission": "ask", "text": asked})
	if more != "" {
		start = []byte(strings.TrimSuffix(string(start), "}") + more + "}")
	}
	thread := startedIn(t, h.must("threads.start", string(start)))
	t.Cleanup(func() {
		if t.Failed() || c.real {
			logWork(t, h, thread)
		}
	})

	answered := map[string]bool{}
	allow := func(in, request, command string) {
		if answered[request] {
			return
		}
		answered[request] = true
		if strings.Contains(command, "echo tick") && !strings.Contains(command, "for i in 1 2 3") {
			t.Errorf("the person is asked about %q, not about all that runs", command)
		}
		word := "accept"
		if command != "" && !strings.Contains(command, "sleep") && !strings.Contains(command, "word") {
			word = "decline"
		}
		answer(t, h, in, request, fmt.Sprintf(`"decision":%q`, word))
	}
	live, steered, stopped := "", false, ""
	var agents []workAgent
	c.until(t, "the reply ends", func() bool {
		now := standsAt(t, h, thread)
		for _, row := range now.Rows {
			if row.Request != nil && row.Request.Decision == "" {
				allow(thread, row.Request.RequestID, row.Request.Command)
			}
			if row.Status == "running" && strings.Contains(row.Text, "tick ") && live == "" {
				live = row.Text
			}
		}
		if !steered && live != "" {
			steered = true
			h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"Also end your answer with the word lighthouse."}`, thread))
		}
		agents = workAgents(t, h, thread)
		done, sleeps := false, ""
		for _, one := range agents {
			if one.Ask != nil && one.ThreadID != nil {
				allow(*one.ThreadID, one.Ask.RequestID, one.Ask.Command)
			}
			done = done || one.State == "done"
			if one.State == "working" && one.Ask == nil && (one.ThreadID == nil || strings.Contains(rowsOf(h, *one.ThreadID), "sleep 170")) {
				sleeps = one.ID
			}
		}
		if done && sleeps != "" && stopped == "" && len(agents) == 2 {
			stopped = sleeps
			if out := string(h.must("threads.stop-subagent", fmt.Sprintf(`{"threadId":%q,"subagentId":%q}`, thread, stopped))); out != `{"stopped":true}` {
				t.Errorf("threads.stop-subagent: %s", out)
			}
		}
		return now.Thread.Status == "idle" && len(now.Rows) > 1
	})
	if live == "" || c.real && strings.Contains(live, "tick 6") {
		t.Errorf("the running command showed %q", live)
	}
	states := map[string]string{}
	for _, one := range agents {
		if strings.Contains(one.Detail, "<") {
			t.Errorf("an agent's answer shows its markup: %s", one.Detail)
		}
		for _, name := range []string{"three", "sleep"} {
			if strings.Contains(strings.ToLower(one.Title), name) {
				states[name] = one.State
			}
		}
	}
	if len(agents) != 2 || states["three"] != "done" || states["sleep"] != "stopped" {
		t.Errorf("the agents: %+v", agents)
	}
	rows := claudeRowsNow(t, h, thread)
	if last := rows[len(rows)-1]; last.Kind != "assistant_message" || !strings.Contains(last.Text, "marmalade") || !strings.Contains(strings.ToLower(last.Text), "lighthouse") {
		t.Errorf("the chat ends on %+v", last)
	}
	for _, row := range rows {
		// A steer moves OpenCode's command to the background: its row goes on until it ends, with all it printed.
		if row.Tool.Kind == "command" && strings.Contains(live, "tick ") && !c.real && (row.Status != "completed" || !strings.Contains(row.Text, "tick 6") || strings.Contains(row.Text, "background")) {
			t.Errorf("the command ended as %s with %q", row.Status, row.Text)
		}
	}
	called := false
	for _, row := range rows {
		called = called || row.Tool.Name == "word" && row.Status == "completed" && strings.Contains(row.Text, "marmalade")
	}
	if used := words(); !called || c.real && used != "Bearer secret-words" {
		t.Errorf("the connected server's tool: a row %v, signed in with %q", called, used)
	}

	if c.real && t.Failed() {
		return // No second turn is spent on a chat that is not kept.
	}
	again := "Which word did the tool give? Answer with that word alone, using no tool."
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"model":%q,"text":%q}`, thread, then, again))
	c.until(t, "the other model answers", func() bool {
		now := standsAt(t, h, thread)
		for _, row := range now.Rows {
			if row.Request != nil && row.Request.Decision == "" {
				allow(thread, row.Request.RequestID, row.Request.Command)
			}
		}
		return now.Thread.Status == "idle" && len(now.Rows) > len(rows)+1
	})
	now := claudeRowsNow(t, h, thread)
	if last, on := now[len(now)-1], standsAt(t, h, thread).Thread.Model; on != then || !strings.Contains(strings.ToLower(last.Text), "marmalade") {
		t.Errorf("on %s: %+v", on, last)
	}
}

// Codex waits for its only agent, the person stops that agent, and the reply ends: Codex itself tells an agent nothing of
// one that was interrupted, and its wait went on to its limit (#2124).
func TestARecordedCodexStopped(t *testing.T) {
	t.Parallel()
	c := recordedChat(t, "codex", "stopped")
	h := startEngineHubEnv(t, map[string][]string{"agents": c.env})
	id, listed := c.ready(t, h, "codex")
	model := "gpt-6-sol"
	if c.real {
		model = "gpt-6-luna"
	}
	start, _ := json.Marshal(map[string]any{"provider": id, "model": modelNamed(t, listed, model), "cwd": c.folder, "title": "Recorded", "permission": "full", "reasoning": "medium",
		"text": "Start one subagent named sleep_agent with your own tool `spawn_agent`. It only runs exactly `sleep 170` in the shell, in the foreground, then replies done. Then wait for it with your own wait tool, with a limit of 160 seconds. If it is stopped, do not wait again and do not start it again. Answer in one line whether it finished."})
	thread := startedIn(t, h.must("threads.start", string(start)))
	t.Cleanup(func() {
		if t.Failed() || c.real {
			logWork(t, h, thread)
		}
	})
	var agents []workAgent
	c.until(t, "the agent works", func() bool {
		agents = workAgents(t, h, thread)
		return len(agents) == 1 && agents[0].ThreadID != nil && strings.Contains(rowsOf(h, *agents[0].ThreadID), "sleep 170")
	})
	if c.real {
		time.Sleep(8 * time.Second) // Until Codex waits for it.
	}
	stopped := time.Now()
	h.must("threads.stop-subagent", fmt.Sprintf(`{"threadId":%q,"subagentId":%q}`, thread, agents[0].ID))
	c.until(t, "the reply ends", func() bool { return isIdle(t, h, thread) })
	if took := time.Since(stopped); took > 30*time.Second {
		t.Errorf("the reply ended %s after the stop", took)
	}
	if agents = workAgents(t, h, thread); agents[0].State != "stopped" {
		t.Errorf("its agent: %+v", agents)
	}
}

type listedModels struct {
	ID       string
	Ready    bool
	SignedIn *bool
	Models   []struct{ ID string }
}

// ready waits for the provider the chat is on, and answers its id: an account of the person's has one of its own.
func (c chat) ready(t *testing.T, h *engineHub, provider string) (id string, found listedModels) {
	t.Helper()
	kind := map[string]string{"claude": "claude-code"}[provider]
	if kind == "" {
		kind = provider
	}
	c.until(t, provider+" is ready", func() bool {
		var list struct{ Providers []listedModels }
		_ = json.Unmarshal(h.must("providers.list", `{}`), &list)
		for _, one := range list.Providers {
			if is, _, _ := strings.Cut(one.ID, ":"); is == kind && one.Ready && (one.SignedIn == nil || *one.SignedIn) {
				found = one
				return true
			}
		}
		return false
	})
	return found.ID, found
}

func modelNamed(t *testing.T, on listedModels, name string) string {
	t.Helper()
	for _, model := range on.Models {
		if model.ID == name || !strings.Contains(name, "/") && strings.Contains(model.ID, name) {
			return model.ID
		}
	}
	t.Fatalf("no %s among %+v", name, on.Models)
	return ""
}

func workAgents(t *testing.T, h *engineHub, thread string) []workAgent {
	t.Helper()
	var now struct{ Subagents []workAgent }
	if err := json.Unmarshal(h.must("threads.subagents", fmt.Sprintf(`{"threadId":%q}`, thread)), &now); err != nil {
		t.Fatal(err)
	}
	return now.Subagents
}

// logWork tells the chat as it stands, for who looks at a real one.
func logWork(t *testing.T, h *engineHub, thread string) {
	for _, row := range claudeRowsNow(t, h, thread) {
		t.Logf("%s | %s | %s %s | %.300s", row.Kind, row.Status, row.Tool.Name, row.Title, row.Text)
	}
	for _, one := range workAgents(t, h, thread) {
		t.Logf("agent %s | %s | %s | %s", one.Title, one.State, one.Model, one.Detail)
	}
}
