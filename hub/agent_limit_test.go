package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var permissionMode = regexp.MustCompile(`--permission-mode=\w+`)

// An agent never gives another chat more than its own chat has now, whichever way it asks.
func TestAnAgentGivesNoChatMoreThanItsOwnHas(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	log := filepath.Join(folder, "log")
	h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript", "CLAUDE_ASKS="+filepath.Join(folder, "told"), "CLAUDE_LOG="+log)
	chat := func(permission string) string {
		t.Helper()
		return startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"claude-code","cwd":null,"title":"%[1]s","permission":"%[1]s"}`, permission)))
	}
	ask, edits, full, plan := chat("ask"), chat("edits"), chat("full"), chat("plan")
	askAgent, planAgent, stranger := chatToken(t, h, ask), chatToken(t, h, plan), h.run.book.IssueAgent()
	gone := chatToken(t, h, "no-such-chat")

	start := func(more string) string {
		return `{"provider":"claude-code","cwd":null,"title":"Worker"` + more + `}`
	}
	send := func(thread, more string) string {
		return fmt.Sprintf(`{"threadId":%q,"text":"do it"%s}`, thread, more)
	}
	before := string(h.must("threads.list", `{}`))
	for name, refused := range map[string]string{
		"ask starts full":            toolAs(t, h, askAgent, "threads_start", start(`,"text":"go","permission":"full"`)),
		"ask starts edits":           toolAs(t, h, askAgent, "threads_start", start(`,"permission":"edits"`)),
		"ask starts auto":            toolAs(t, h, askAgent, "threads_start", start(`,"permission":"auto"`)),
		"ask messages full":          toolAs(t, h, askAgent, "threads_send", send(full, "")),
		"ask messages edits":         toolAs(t, h, askAgent, "threads_send", send(edits, "")),
		"ask messages plan":          toolAs(t, h, askAgent, "threads_send", send(plan, "")),
		"ask lowers full first":      toolAs(t, h, askAgent, "threads_send", send(full, `,"permission":"ask"`)),
		"ask raises itself":          toolAs(t, h, askAgent, "threads_send", send(ask, `,"permission":"full"`)),
		"plan starts full":           toolAs(t, h, planAgent, "threads_start", start(`,"permission":"full"`)),
		"plan starts ask":            toolAs(t, h, planAgent, "threads_start", start(`,"ask":true`)),
		"plan messages full":         toolAs(t, h, planAgent, "threads_send", send(full, "")),
		"plan messages ask":          toolAs(t, h, planAgent, "threads_send", send(ask, "")),
		"no chat starts full":        toolAs(t, h, stranger, "threads_start", start(`,"permission":"full"`)),
		"no chat starts ask":         toolAs(t, h, stranger, "threads_start", start(`,"permission":"ask"`)),
		"no chat messages full":      toolAs(t, h, stranger, "threads_send", send(full, "")),
		"no chat messages ask":       toolAs(t, h, stranger, "threads_send", send(ask, "")),
		"ask steers full":            toolAs(t, h, askAgent, "threads_steer", send(full, "")),
		"plan steers ask":            toolAs(t, h, planAgent, "threads_steer", send(ask, "")),
		"no chat steers ask":         toolAs(t, h, stranger, "threads_steer", send(ask, "")),
		"an unknown chat's messages": toolAs(t, h, gone, "threads_send", send(ask, "")),
	} {
		if !strings.Contains(refused, "more than this chat may do") {
			t.Errorf("%s: %s", name, refused)
		}
	}
	if now := string(h.must("threads.list", `{}`)); now != before {
		t.Errorf("a refused call changed the chats:\n%s\n%s", before, now)
	}
	if said, _ := os.ReadFile(log); strings.Contains(string(said), "do it") || strings.Contains(string(said), "argv") {
		t.Errorf("a refused call ran Claude: %s", said)
	}

	// Left out, the permission is the calling chat's own.
	runs := func(token, mode string) string {
		t.Helper()
		worker := startedIn(t, toolAnswer(t, toolAs(t, h, token, "threads_start", start(`,"text":"go"`))))
		var began string
		until(t, "the worker starts", func() bool {
			said, _ := os.ReadFile(log)
			for line := range strings.Lines(string(said)) {
				if strings.Contains(line, "argv") && strings.Contains(line, worker) {
					began = line
				}
			}
			return began != ""
		})
		if got := permissionMode.FindString(began); got != mode {
			t.Errorf("a worker runs with %q, want %q: %s", got, mode, began)
		}
		return worker
	}
	runs(askAgent, "--permission-mode=default")
	planned := runs(planAgent, "--permission-mode=plan")
	runs(stranger, "--permission-mode=plan")
	if said := toolAs(t, h, planAgent, "threads_send", send(planned, `,"permission":"full"`)); !strings.Contains(said, "more than this chat may do") {
		t.Errorf("a planning chat took its worker out of plan mode: %s", said)
	}

	// An ask-first chat may plan, and the person has no limit.
	toolAnswer(t, toolAs(t, h, askAgent, "threads_start", start(`,"permission":"plan"`)))
	h.must("threads.send", send(planned, `,"permission":"full"`))
	h.must("threads.send", send(full, ""))

	// The limit is what the calling chat has now.
	h.must("threads.send", send(ask, `,"permission":"full"`))
	toolAnswer(t, toolAs(t, h, askAgent, "threads_start", start(`,"permission":"full"`)))
}

// Only the person answers an approval, and what a chat of theirs asks.
func TestAnAgentAnswersNoAsk(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript", "CLAUDE_ASKS="+filepath.Join(t.TempDir(), "told"))
	thread := startClaude(t, h, "run it", `"permission":"ask"`)
	row := asked(t, h, thread)
	other := startedIn(t, h.must("threads.start", `{"provider":"claude-code","cwd":null,"title":"Full"}`))
	body := fmt.Sprintf(`{"threadId":%q,"requestId":%q,"decision":"accept"}`, thread, row.Request.RequestID)
	for _, chat := range []string{other, thread} {
		if out, rerr := contractCaller(t, h.run)(chatToken(t, h, chat), "threads.answer", body); rerr == nil {
			t.Errorf("an agent answered an ask: %s", out)
		}
	}
	if standsAt(t, h, thread).Thread.Status != "waiting" {
		t.Error("the ask no longer waits for the person")
	}
}

// A thread that an agent starts names the thread it was started from, so that it can stand under it.
func TestAThreadAnAgentStartsNamesItsLead(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript", "CLAUDE_ASKS="+filepath.Join(t.TempDir(), "told"))
	lead := startedIn(t, h.must("threads.start", `{"provider":"claude-code","cwd":null,"title":"Lead","permission":"full"}`))
	started := startedIn(t, toolAnswer(t, toolAs(t, h, chatToken(t, h, lead), "threads_start", `{"provider":"claude-code","cwd":null,"title":"Worker","text":"go"}`)))
	type thread struct{ ID, ParentID, ChildKind string }
	var all struct{ Threads []thread }
	if err := json.Unmarshal(h.must("threads.list", `{}`), &all); err != nil {
		t.Fatal(err)
	}
	for _, want := range []thread{{ID: lead}, {ID: started, ParentID: lead, ChildKind: "started"}} {
		if !slices.Contains(all.Threads, want) {
			t.Errorf("no %+v among %+v", want, all.Threads)
		}
	}
}

// An agent puts threads under each other, as deep as it likes, and takes them out again. Whoever leads another hears from it,
// so an agent moves only what it may message.
func TestAnAgentPutsThreadsUnderALead(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript", "CLAUDE_ASKS="+filepath.Join(t.TempDir(), "told"))
	chat := func(title, permission string) string {
		t.Helper()
		return startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"claude-code","cwd":null,"title":%q,"permission":%q}`, title, permission)))
	}
	general, project, agent, asks := chat("General", "full"), chat("Project", "full"), chat("Agent", "full"), chat("Asks", "ask")
	token := chatToken(t, h, general)
	under := func(as, thread, lead string) string {
		t.Helper()
		if lead == "" {
			return toolAs(t, h, as, "threads_lead", fmt.Sprintf(`{"threadId":%q}`, thread))
		}
		return toolAs(t, h, as, "threads_lead", fmt.Sprintf(`{"threadId":%q,"leadId":%q}`, thread, lead))
	}
	toolAnswer(t, under(token, agent, project))
	toolAnswer(t, under(token, project, general))
	leads := func() map[string]string {
		t.Helper()
		var all struct {
			Threads []struct{ ID, LeadID string }
		}
		if err := json.Unmarshal(h.must("threads.list", `{}`), &all); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, one := range all.Threads {
			if one.LeadID != "" {
				out[one.ID] = one.LeadID
			}
		}
		return out
	}
	if got := leads(); got[agent] != project || got[project] != general || len(got) != 2 {
		t.Fatalf("the threads stand under %v", got)
	}
	if said := under(token, general, agent); !strings.Contains(said, "Take it out from there first") {
		t.Errorf("a lead went under one that it leads: %s", said)
	}
	for _, said := range []string{under(chatToken(t, h, asks), agent, asks), under(chatToken(t, h, asks), asks, general)} {
		if !strings.Contains(said, "more than this chat may do") {
			t.Errorf("an ask-first chat moved a thread with full access: %s", said)
		}
	}
	toolAnswer(t, under(token, agent, ""))
	if got := leads(); got[agent] != "" || got[project] != general {
		t.Errorf("taken out, the threads stand under %v", got)
	}
}

func startedIn(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var out struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(raw, &out); err != nil || out.Thread.ID == "" {
		t.Fatalf("no chat was started: %s (%v)", raw, err)
	}
	return out.Thread.ID
}

// chatToken is the token of the agent that works in a chat, as its tools get it.
func chatToken(t *testing.T, h *engineHub, chat string) string {
	t.Helper()
	var minted struct{ Token string }
	raw := postAs(t, h, "/mcp/token", h.run.Person, fmt.Sprintf(`{"thread":%q}`, chat))
	if err := json.Unmarshal([]byte(raw), &minted); err != nil || minted.Token == "" {
		t.Fatalf("no token for a chat: %s", raw)
	}
	return minted.Token
}

// toolAnswer is what a tool answered, which must not be a refusal.
func toolAnswer(t *testing.T, raw string) json.RawMessage {
	t.Helper()
	var out struct {
		Result struct {
			IsError           bool
			StructuredContent json.RawMessage
		}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Result.IsError || out.Result.StructuredContent == nil {
		t.Fatalf("the tool refused: %s (%v)", raw, err)
	}
	return out.Result.StructuredContent
}

// What an agent writes is shown as an agent's, to its own chat too, and from one whose chat nobody knows: it lets go
// of nothing the person's Stop holds, and it steers no chat that asks the person something.
func TestAnAgentsMessageIsNeverThePersons(t *testing.T) {
	t.Parallel()
	// The least a chat may do, so an agent whose chat nobody knows may write to it too.
	planning := func(h *engineHub, provider, said string) string {
		t.Helper()
		thread := startedIn(t, toolAnswer(t, toolAs(t, h, h.run.book.IssueAgent(), "threads_start", fmt.Sprintf(`{"provider":%q,"cwd":null,"title":"Plan"}`, provider))))
		h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":%q}`, thread, said))
		return thread
	}
	hangs := func(t *testing.T) (*engineHub, func() string) {
		return startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_HANGS="+filepath.Join(t.TempDir(), "pid")), nil
	}
	works := func(t *testing.T) (*engineHub, func() string) {
		h := startCodexHub(t, "t3code/turn_interrupt/codex_transcript")
		h.settled(t)
		return h.engineHub, func() string { return strings.Join(h.sent("turn/start"), "\n") }
	}
	for provider, open := range map[string]func(*testing.T) (*engineHub, func() string){"claude-code": hangs, "codex": works} {
		for _, tool := range []string{"threads_send", "threads_steer"} {
			for _, from := range []string{"its own chat", "no chat"} {
				t.Run(provider+" "+tool+" from "+from, func(t *testing.T) {
					t.Parallel()
					h, turn := open(t)
					thread := planning(h, provider, "start")
					until(t, "it works", func() bool {
						return standsAt(t, h, thread).Thread.Status == "running" && (turn == nil || turn() != "")
					})
					h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"the person's, held"}`, thread))
					h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
					until(t, "it stopped", func() bool { return standsAt(t, h, thread).Thread.Status != "running" })
					held := func() bool {
						raw := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread)))
						return strings.Contains(raw, `"queueHeld":true`) && strings.Contains(raw, "the person's, held")
					}
					if !held() {
						t.Fatal("the Stop held nothing")
					}
					token := h.run.book.IssueAgent()
					if from == "its own chat" {
						token = chatToken(t, h, thread)
					}
					toolAnswer(t, toolAs(t, h, token, tool, fmt.Sprintf(`{"threadId":%q,"text":"an agent's"}`, thread)))
					if !held() {
						t.Error("an agent's message let go of what the person's Stop held")
					}
					if turn != nil {
						until(t, "Codex has the agent's message", func() bool { return strings.Contains(turn(), "an agent's") })
						for line := range strings.Lines(turn()) {
							if strings.Contains(line, "an agent's") && !strings.Contains(line, `"turnTrigger":"agent"`) {
								t.Errorf("Codex was told it is the person's: %s", line)
							}
						}
					}
					h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"go on"}`, thread))
					if held() {
						t.Error("the person's own message let go of nothing")
					}
				})
			}
		}
	}
	t.Run("a chat that asks", func(t *testing.T) {
		t.Parallel()
		h := startCodexHub(t, "t3code/plan_questions/codex_transcript")
		h.settled(t)
		thread := planning(h.engineHub, "codex", "ask me")
		asked(t, h.engineHub, thread)
		for from, token := range map[string]string{"its own chat": chatToken(t, h.engineHub, thread), "no chat": h.run.book.IssueAgent()} {
			said := toolAs(t, h.engineHub, token, "threads_steer", fmt.Sprintf(`{"threadId":%q,"text":"Strict schemas"}`, thread))
			if !strings.Contains(said, "waiting for the user to answer") {
				t.Errorf("an agent from %s steered it: %s", from, said)
			}
			// Sent, it waits for the reply's end: it is neither refused nor taken for the answer.
			words := "Later, from " + from
			toolAnswer(t, toolAs(t, h.engineHub, token, "threads_send", fmt.Sprintf(`{"threadId":%q,"text":%q}`, thread, words)))
			if now := standsAt(t, h.engineHub, thread).Thread.Status; now != "waiting" || len(h.sent("turn/steer")) != 0 || !strings.Contains(string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))), words) {
				t.Errorf("a message from %s: the chat is %s, steers: %v", from, now, h.sent("turn/steer"))
			}
		}
	})
}

// toolAs calls a tool through the MCP door as the holder of token, and answers its text.
func toolAs(t *testing.T, h *engineHub, token, tool, arguments string) string {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, arguments)
	return postAs(t, h, "/mcp", token, body)
}

func postAs(t *testing.T, h *engineHub, path, token, body string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, h.run.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return string(bytes.TrimSpace(raw))
}
