package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A task as the agent that delegated it reads it.
type childTask struct {
	TaskID        string
	ChildThreadID string
	ChildRunID    string
	Status        string
	WorkState     string
	Provider      string `json:"providerInstanceId"`
	Model         string
	Summary       string
	Next          string
	Asks          bool `json:"hasPendingQuestion"`
	TimedOut      bool `json:"waitTimedOut"`
}

// A chat whose agent runs other agents.
type boss struct {
	t     *testing.T
	h     *engineHub
	chat  string
	token string
}

func bossOf(t *testing.T, h *engineHub, chat string) boss {
	t.Helper()
	return boss{t, h, chat, chatToken(t, h, chat)}
}

func mockChat(t *testing.T, h *engineHub, text string) string {
	t.Helper()
	return startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":null,"title":"Chat","text":%q}`, text)))
}

func (b boss) tool(name, arguments string) string {
	b.t.Helper()
	return toolAs(b.t, b.h, b.token, name, arguments)
}

func (b boss) delegate(title, task string) childTask {
	b.t.Helper()
	return b.read(b.tool("delegate_task", fmt.Sprintf(`{"task":%q,"title":%q}`, task, title)))
}

func (b boss) status(task string) childTask {
	b.t.Helper()
	return b.read(b.tool("task_status", fmt.Sprintf(`{"taskId":%q}`, task)))
}

func (b boss) read(raw string) (out childTask) {
	b.t.Helper()
	if err := json.Unmarshal(toolAnswer(b.t, raw), &out); err != nil || out.TaskID == "" {
		b.t.Fatalf("not a task: %s (%v)", raw, err)
	}
	return out
}

type listedAgent struct {
	ID, Agent, Title, State, ThreadID, Model, Detail string
}

func subagentsOf(t *testing.T, h *engineHub, chat string) []listedAgent {
	t.Helper()
	var now struct{ Subagents []listedAgent }
	if err := json.Unmarshal(h.must("threads.subagents", fmt.Sprintf(`{"threadId":%q}`, chat)), &now); err != nil {
		t.Fatal(err)
	}
	return now.Subagents
}

func rowsOf(h *engineHub, chat string) string {
	return string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, chat)))
}

// What a chat of the scripted provider answers a message with that is no command of its script.
const heard = "You said: "

// woken is what the chat was last told that started a reply, or "".
func woken(h *engineHub, chat string) string {
	_, said, _ := strings.Cut(rowsOf(h, chat), heard)
	return said
}

func isIdle(t *testing.T, h *engineHub, chat string) bool {
	t.Helper()
	return standsAt(t, h, chat).Thread.Status == "idle"
}

func refusedTool(raw string) bool {
	return strings.Contains(raw, `"error"`) || strings.Contains(raw, `"isError":true`)
}

// A child belongs to the chat that delegated it. One that ends while its chat replies joins that reply,
// and one that ends later wakes the chat, once.
func TestADelegatedTaskWakesItsChatOnce(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/stream 3")
	b := bossOf(t, h, chat)
	until(t, "the chat replies", func() bool { return strings.Contains(rowsOf(h, chat), "word1") })
	good, bad := b.delegate("Good child", "/stream 5"), b.delegate("Bad child", "/error it broke")
	if good.Provider != "mock" || good.Model == "" || good.ChildThreadID == "" || good.ChildThreadID == chat {
		t.Fatalf("the child does not run on its chat's provider: %+v", good)
	}

	agents := subagentsOf(t, h, chat)
	if len(agents) != 2 || agents[0].ID != good.TaskID && agents[1].ID != good.TaskID || agents[0].Model == "" {
		t.Fatalf("the list has not the children: %+v", agents)
	}
	var list struct {
		Threads []struct{ ID, ParentID, ChildKind, Cwd, ProjectPath string }
	}
	if err := json.Unmarshal(h.must("threads.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	for _, thread := range list.Threads {
		// The chat has no project, so its children, who work in its folder, have none.
		if filepath.Base(thread.Cwd) != chat || thread.ProjectPath != "" {
			t.Errorf("%s works in %q, of the project %q", thread.ID, thread.Cwd, thread.ProjectPath)
		}
		if thread.ID == good.ChildThreadID && (thread.ParentID != chat || thread.ChildKind != "subagent") {
			t.Errorf("the child's chat does not say whose it is: %+v", thread)
		}
	}

	until(t, "the good child's end wakes the chat", func() bool { return strings.Contains(woken(h, chat), good.TaskID) })
	if now := woken(h, chat); strings.Contains(now, bad.TaskID) || !strings.Contains(now, "word20") {
		t.Errorf("the chat was told: %s", now)
	}
	if now := b.status(good.TaskID); now.Status != "completed" || now.WorkState != "result_available" || !strings.HasPrefix(now.Summary, "word1 ") || now.Next != "" {
		t.Errorf("the finished task reads: %+v", now)
	}
	if now := b.status(bad.TaskID); now.Status != "failed" || !strings.Contains(now.Summary, "it broke") {
		t.Errorf("the failed task reads: %+v", now)
	}
	states := map[string]string{}
	for _, one := range subagentsOf(t, h, chat) {
		states[one.ID] = one.State
	}
	if states[good.TaskID] != "done" || states[bad.TaskID] != "failed" {
		t.Errorf("the list says %v", states)
	}
	time.Sleep(300 * time.Millisecond)
	if now := rowsOf(h, chat); strings.Count(now, heard) != 1 {
		t.Errorf("the chat was not woken once: %s", now)
	}
}

// A cancel stops the child, what waits behind it and what it started, and wakes nobody.
func TestACancelledTaskStopsAllItStarted(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/wait")
	b := bossOf(t, h, chat)
	child := b.delegate("Child", "/wait")
	until(t, "the child works", func() bool { return strings.Contains(rowsOf(h, child.ChildThreadID), "Waiting.") })
	if now := b.status(child.TaskID); now.Status != "running" || now.WorkState != "working" || now.Next == "" {
		t.Errorf("a running task reads: %+v", now)
	}
	under := bossOf(t, h, child.ChildThreadID).delegate("Grandchild", "/wait")
	until(t, "the grandchild works", func() bool { return strings.Contains(rowsOf(h, under.ChildThreadID), "Waiting.") })
	toolAnswer(t, b.tool("threads_send", fmt.Sprintf(`{"threadId":%q,"text":"/say too late"}`, child.ChildThreadID)))

	if other := bossOf(t, h, mockChat(t, h, "/wait")); !refusedTool(other.tool("task_cancel", fmt.Sprintf(`{"taskId":%q}`, child.TaskID))) {
		t.Error("another chat cancelled the task")
	}
	said := toolAnswer(t, b.tool("task_cancel", fmt.Sprintf(`{"taskId":%q,"reason":"not needed"}`, child.TaskID)))
	if !strings.Contains(string(said), `"cancel_requested"`) {
		t.Errorf("task_cancel: %s", said)
	}
	until(t, "both stopped", func() bool { return isIdle(t, h, child.ChildThreadID) && isIdle(t, h, under.ChildThreadID) })
	until(t, "the list says so", func() bool {
		now := subagentsOf(t, h, chat)
		return len(now) == 1 && now[0].State == "stopped"
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, chat))
	time.Sleep(300 * time.Millisecond)
	if now := rowsOf(h, child.ChildThreadID); strings.Contains(now, `"text":"too late"`) {
		t.Errorf("a queued message went out after the cancel: %s", now)
	}
	if !isIdle(t, h, chat) {
		t.Error("a cancelled task woke its chat")
	}
}

// A call that waits answers with the child's result, and nothing wakes the chat for it again.
func TestADelegatedTaskIsWaitedFor(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/stream 2")
	b := bossOf(t, h, chat)
	if now := b.read(b.tool("delegate_task", `{"task":"/say blue lamp","mode":"wait"}`)); now.Status != "completed" || now.Summary != "blue lamp" || now.TimedOut || now.Next != "" {
		t.Errorf("the finished child reads: %+v", now)
	}
	followUntilIdle(t, h, chat)
	time.Sleep(300 * time.Millisecond)
	if now := rowsOf(h, chat); strings.Contains(now, heard) {
		t.Errorf("the chat was woken for a result it had: %s", now)
	}
	if said := b.tool("delegate_task", `{"task":"/say hello","mode":"later"}`); !refusedTool(said) {
		t.Errorf("a mode that is none: %s", said)
	}
}

// A wait that ends without the result leaves the child at work, and its result wakes the chat, once.
func TestAWaitThatEndsEarly(t *testing.T) {
	t.Parallel()
	for name, early := range map[string]func(*testing.T, *engineHub, boss) string{
		"it ran out": func(t *testing.T, _ *engineHub, b boss) string {
			now := b.read(b.tool("delegate_task", `{"task":"/stream 2","mode":"wait","timeoutMs":200}`))
			if now.Status == "completed" || !now.TimedOut || now.Next == "" {
				t.Errorf("a wait that ran out reads: %+v", now)
			}
			return now.TaskID
		},
		"the child asked": func(t *testing.T, h *engineHub, b boss) string {
			now := b.read(b.tool("delegate_task", `{"task":"/question","mode":"wait"}`))
			if !now.Asks || now.TimedOut || now.Status == "completed" {
				t.Errorf("a child that asks reads: %+v", now)
			}
			// An end during the chat's own reply would join that reply.
			followUntilIdle(t, h, b.chat)
			h.must("threads.stop-subagent", fmt.Sprintf(`{"threadId":%q,"subagentId":%q}`, b.chat, now.TaskID))
			return now.TaskID
		},
		"the caller left": func(t *testing.T, h *engineHub, b boss) string {
			ctx, leave := context.WithTimeout(context.Background(), 700*time.Millisecond)
			defer leave()
			call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delegate_task","arguments":{"task":"/stream 3","mode":"wait"}}}`
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/mcp", strings.NewReader(call))
			req.Header.Set("Authorization", "Bearer "+b.token)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				resp.Body.Close()
				t.Error("the call was answered before its caller left")
			}
			return subagentsOf(t, h, b.chat)[0].ID
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startEngineHub(t)
			chat := mockChat(t, h, "/stream 1")
			task := early(t, h, bossOf(t, h, chat))
			until(t, "the result wakes the chat", func() bool { return strings.Contains(woken(h, chat), task) })
			followUntilIdle(t, h, chat)
			time.Sleep(300 * time.Millisecond)
			if now := rowsOf(h, chat); strings.Count(now, heard) != 1 {
				t.Errorf("the chat was not woken once: %s", now)
			}
		})
	}
}

// The person stops a child from the list, and the chat that started it hears so.
func TestThePersonStopsADelegatedTask(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/stream 1")
	child := bossOf(t, h, chat).delegate("Child", "/wait")
	followUntilIdle(t, h, chat)
	until(t, "the child works", func() bool { return strings.Contains(rowsOf(h, child.ChildThreadID), "Waiting.") })
	stop := fmt.Sprintf(`{"threadId":%q,"subagentId":%q}`, chat, child.TaskID)
	if out := string(h.must("threads.stop-subagent", stop)); out != `{"stopped":true}` {
		t.Fatalf("threads.stop-subagent: %s", out)
	}
	until(t, "the child is stopped", func() bool { return subagentsOf(t, h, chat)[0].State == "stopped" })
	if out := string(h.must("threads.stop-subagent", stop)); out != `{"stopped":false}` {
		t.Errorf("stopping it again: %s", out)
	}
	until(t, "the chat hears of it", func() bool { return strings.Contains(woken(h, chat), child.TaskID) })
}

// A child the app's restart cut goes on too, and its chat hears of it once, with what it answered in the end.
func TestADelegatedTaskIsToldAfterARestart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	h := startEngineHubAt(t, root, nil)
	chat := mockChat(t, h, "/stream 1")
	child := bossOf(t, h, chat).delegate("Child", "/stream 3")
	followUntilIdle(t, h, chat)
	h.run.Close()

	h = startEngineHubAt(t, root, nil)
	until(t, "the chat hears of the child", func() bool { return strings.Contains(woken(h, chat), child.TaskID) })
	if now := woken(h, chat); !strings.Contains(now, "Continue where you left off") {
		t.Errorf("the chat was told before the child went on: %s", now)
	}
	followUntilIdle(t, h, chat)
	time.Sleep(300 * time.Millisecond)
	if now := rowsOf(h, chat); strings.Count(now, heard+"Delegated task") != 1 {
		t.Errorf("the chat was not woken once: %s", now)
	}
	if now := bossOf(t, h, chat).status(child.TaskID); now.WorkState != "result_available" {
		t.Errorf("the task reads: %+v", now)
	}
}

// Only the agent of a chat that is at work delegates, and never more than its chat may do.
func TestWhoMayDelegate(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	const task = `{"task":"/say hello"}`
	if said := toolAs(t, h, h.run.book.IssueAgent(), "delegate_task", task); !refusedTool(said) {
		t.Errorf("an agent of no chat delegated: %s", said)
	}
	idle := mockChat(t, h, "/say done")
	followUntilIdle(t, h, idle)
	if said := bossOf(t, h, idle).tool("delegate_task", task); !refusedTool(said) {
		t.Errorf("a chat at rest delegated: %s", said)
	}
	asks := startedIn(t, h.must("threads.start", `{"provider":"mock","cwd":null,"title":"Chat","text":"/wait","permission":"ask"}`))
	b := bossOf(t, h, asks)
	until(t, "the chat works", func() bool { return strings.Contains(rowsOf(h, asks), "Waiting.") })
	for name, call := range map[string]string{
		"more than its chat": `{"task":"/say hello","runtimeMode":"full-access"}`,
		"no provider":        `{"task":"/say hello","target":{"providerInstanceId":"nobody"}}`,
		"no model":           `{"task":"/say hello","target":{"model":"nothing"}}`,
		"no option":          `{"task":"/say hello","target":{"options":[{"id":"nothing","value":true}]}}`,
	} {
		if said := b.tool("delegate_task", call); !refusedTool(said) {
			t.Errorf("%s: %s", name, said)
		}
	}
	twice := `{"task":"/say hello","clientRequestId":"one"}`
	if one, two := b.read(b.tool("delegate_task", twice)), b.read(b.tool("delegate_task", twice)); one.TaskID != two.TaskID {
		t.Errorf("a retry started a second child: %s, %s", one.TaskID, two.TaskID)
	}
	var can struct {
		Inherited string `json:"inheritedProviderInstanceId"`
		Mode      string `json:"runtimeMode"`
		Providers []struct {
			ID     string `json:"providerInstanceId"`
			Can    bool   `json:"canRunChildTask"`
			Models []struct{ ID string }
		}
	}
	if err := json.Unmarshal(toolAnswer(t, b.tool("orchestrator_capabilities", `{}`)), &can); err != nil {
		t.Fatal(err)
	}
	if can.Inherited != "mock" || can.Mode != "approval-required" || len(can.Providers) == 0 || !can.Providers[0].Can || len(can.Providers[0].Models) == 0 {
		t.Errorf("orchestrator_capabilities: %+v", can)
	}
}

// A chat on one provider runs children on the other two, and on its own.
func TestAChatDelegatesToEveryProvider(t *testing.T) {
	t.Parallel()
	test, _ := filepath.Abs("../plugins/agents/test")
	folder := t.TempDir()
	h := startEngineHubEnv(t, map[string][]string{"agents": append(openCodeEnv(filepath.Join(folder, "opencode.log")),
		"INTRA_CLAUDE_BINARY="+filepath.Join(test, "claude.py"),
		"CLAUDE_RECORDING="+recordingOf(t, "t3code/multi_turn/claude_transcript"),
		"CLAUDE_HANGS="+filepath.Join(folder, "claude.pid"),
		"INTRA_CODEX_BINARY="+filepath.Join(test, "codex.py"),
		"CODEX_RECORDING="+recordingOf(t, "t3code/simple/codex_transcript"),
		"CODEX_FAKE_LOG="+filepath.Join(folder, "codex.log"),
	)})
	chat := startClaude(t, h, "Ask the others")
	b := bossOf(t, h, chat)
	until(t, "the chat works", func() bool { return !refusedTool(b.tool("orchestrator_capabilities", `{}`)) && !isIdle(t, h, chat) })
	on := func(provider string) childTask {
		t.Helper()
		var said string
		until(t, provider+" is ready", func() bool {
			said = b.tool("delegate_task", fmt.Sprintf(`{"task":"Say hello","title":%q,"target":{"providerInstanceId":%q}}`, provider, provider))
			return !refusedTool(said)
		})
		return b.read(said)
	}
	for _, provider := range []string{"codex", "opencode"} {
		child := on(provider)
		if child.Provider != provider || child.Model == "" {
			t.Errorf("the child asked of %s runs on %+v", provider, child)
		}
		until(t, provider+" answers", func() bool { return b.status(child.TaskID).WorkState == "result_available" })
		if now := b.status(child.TaskID); now.Status != "completed" || now.Summary == "" {
			t.Errorf("%s: %+v", provider, now)
		}
	}
	own := on("claude-code")
	until(t, "Claude works", func() bool { return b.status(own.TaskID).Status == "running" })
	toolAnswer(t, b.tool("task_cancel", fmt.Sprintf(`{"taskId":%q}`, own.TaskID)))
	until(t, "Claude is stopped", func() bool { return isIdle(t, h, own.ChildThreadID) })

	agents := map[string]string{}
	for _, one := range subagentsOf(t, h, chat) {
		agents[one.Agent] = one.State
	}
	if want := map[string]string{"codex": "done", "opencode": "done", "claude-code": "stopped"}; !maps.Equal(agents, want) {
		t.Errorf("the list says %v, want %v", agents, want)
	}
}
