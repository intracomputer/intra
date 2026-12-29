package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// question is the request id of what the chat asks now.
func question(t *testing.T, h *engineHub, chat string) string {
	t.Helper()
	return asked(t, h, chat).Request.RequestID
}

func answerCall(chat, request, answer string) string {
	return fmt.Sprintf(`{"threadId":%q,"requestId":%q,"answers":{"q1":[%q]}}`, chat, request, answer)
}

// An agent answers what a child of its own asks, or a child of that one.
func TestAnAgentAnswersItsChildsQuestion(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	b := bossOf(t, h, mockChat(t, h, "/wait"))
	child := b.delegate("Child", "/question")
	b.read(b.tool("task_status", fmt.Sprintf(`{"taskId":%q}`, child.TaskID)))
	toolAnswer(t, b.tool("threads_answer", answerCall(child.ChildThreadID, question(t, h, child.ChildThreadID), "Blue")))
	until(t, "the child has its answer", func() bool { return b.status(child.TaskID).Summary == "You chose Blue." })

	middle := b.delegate("Middle", "/wait")
	under := bossOf(t, h, middle.ChildThreadID).delegate("Under", "/question")
	toolAnswer(t, b.tool("threads_answer", answerCall(under.ChildThreadID, question(t, h, under.ChildThreadID), "Red")))
	until(t, "the grandchild has its answer", func() bool {
		return strings.Contains(rowsOf(h, under.ChildThreadID), "You chose Red.")
	})
}

// Everything else a chat asks stays the person's.
func TestWhatAnAgentMayNotAnswer(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	b := bossOf(t, h, mockChat(t, h, "/wait"))
	other := bossOf(t, h, mockChat(t, h, "/wait"))
	theirs := mockChat(t, h, "/question")
	child, sibling := b.delegate("Child", "/question"), b.delegate("Sibling", "/wait")
	approval, secret := b.delegate("Approval", "/ask rm notes.md"), b.delegate("Secret", "/secret")

	// A child of an ask-first chat, which the person then gives more than that chat has.
	asks := startedIn(t, h.must("threads.start", `{"provider":"mock","cwd":null,"title":"Chat","text":"/wait","permission":"ask"}`))
	until(t, "the ask-first chat works", func() bool { return strings.Contains(rowsOf(h, asks), "Waiting.") })
	low := bossOf(t, h, asks)
	raised := low.delegate("Raised", "/say done")
	followUntilIdle(t, h, raised.ChildThreadID)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/question","permission":"full"}`, raised.ChildThreadID))

	decide := func(chat string) string {
		return fmt.Sprintf(`{"threadId":%q,"requestId":%q,"decision":"accept"}`, chat, question(t, h, chat))
	}
	answers := func(chat string) string { return answerCall(chat, question(t, h, chat), "Blue") }
	for name, try := range map[string]struct {
		by   boss
		chat string
		call string
	}{
		"a chat of the person":             {b, theirs, answers(theirs)},
		"another chat's child":             {other, child.ChildThreadID, answers(child.ChildThreadID)},
		"a sibling":                        {bossOf(t, h, sibling.ChildThreadID), child.ChildThreadID, answers(child.ChildThreadID)},
		"its own question":                 {bossOf(t, h, child.ChildThreadID), child.ChildThreadID, answers(child.ChildThreadID)},
		"an approval":                      {b, approval.ChildThreadID, decide(approval.ChildThreadID)},
		"an approval, as an answer":        {b, approval.ChildThreadID, answers(approval.ChildThreadID)},
		"a secret":                         {b, secret.ChildThreadID, answers(secret.ChildThreadID)},
		"a child with more permission":     {low, raised.ChildThreadID, answers(raised.ChildThreadID)},
		"a question skipped, not answered": {b, child.ChildThreadID, fmt.Sprintf(`{"threadId":%q,"requestId":%q}`, child.ChildThreadID, question(t, h, child.ChildThreadID))},
	} {
		if said := try.by.tool("threads_answer", try.call); !refusedTool(said) {
			t.Errorf("%s: %s", name, said)
		}
		if standsAt(t, h, try.chat).Thread.Status != "waiting" {
			t.Errorf("%s: the chat no longer waits", name)
		}
	}
	// The person still answers all of them.
	if !answer(t, h, secret.ChildThreadID, question(t, h, secret.ChildThreadID), `"answers":{"q1":["Red"]}`) {
		t.Error("the person's answer was not taken")
	}
}

type waited struct {
	RunID     string
	Status    string
	TimedOut  bool
	Questions []string `json:"pendingQuestionRequestIds"`
}

func (b boss) wait(arguments string) (out waited) {
	b.t.Helper()
	began := time.Now()
	raw := b.tool("threads_wait", arguments)
	// A wait that misses what it waits for still answers right, but only once its 30 s are over.
	if took := time.Since(began); took > 20*time.Second {
		b.t.Errorf("threads_wait %s took %s: %s", arguments, took, raw)
	}
	if err := json.Unmarshal(toolAnswer(b.t, raw), &out); err != nil {
		b.t.Fatalf("threads_wait: %s (%v)", raw, err)
	}
	return out
}

// A wait ends with the reply, with a question, or with its time.
func TestAnAgentWaitsForAChat(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	b := bossOf(t, h, mockChat(t, h, "/wait"))

	quick := mockChat(t, h, "/stream 1")
	if now := b.wait(fmt.Sprintf(`{"threadId":%q}`, quick)); now.Status != "completed" || now.TimedOut || now.RunID == "" {
		t.Errorf("a reply that ended: %+v", now)
	}
	began := time.Now()
	if now := b.wait(fmt.Sprintf(`{"threadId":%q}`, quick)); now.Status != "completed" || time.Since(began) > 5*time.Second {
		t.Errorf("a chat at rest: %+v after %s", now, time.Since(began))
	}
	if now := b.wait(fmt.Sprintf(`{"threadId":%q,"timeoutMs":200}`, mockChat(t, h, "/wait"))); !now.TimedOut || now.Status != "running" {
		t.Errorf("a reply that goes on: %+v", now)
	}
	asks := mockChat(t, h, "/question")
	if now := b.wait(fmt.Sprintf(`{"threadId":%q}`, asks)); now.TimedOut || len(now.Questions) != 1 || now.Questions[0] != question(t, h, asks) {
		t.Errorf("a reply that asks: %+v", now)
	}
	child := b.delegate("Child", "/say done")
	if now := b.wait(fmt.Sprintf(`{"threadId":%q,"runId":%q}`, child.ChildThreadID, child.ChildRunID)); now.Status != "completed" {
		t.Errorf("a task's own reply: %+v", now)
	}
	never := startedIn(t, h.must("threads.start", `{"provider":"mock","cwd":null,"title":"Chat"}`))
	if now := b.wait(fmt.Sprintf(`{"threadId":%q}`, never)); now.Status != "idle" || now.RunID != "" {
		t.Errorf("a chat without a reply: %+v", now)
	}
	if said := b.tool("threads_wait", fmt.Sprintf(`{"threadId":%q,"runId":"nothing"}`, quick)); !refusedTool(said) {
		t.Errorf("a reply that is none: %s", said)
	}
}

// A child asked for a checkout of its own gets one from its parent's commit, and a call made again gets
// the same child.
func TestAChildGetsACheckoutOfItsOwn(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, project, "init", "-q", "-b", "main")
	gitRun(t, project, "config", "user.name", "Engine Test")
	gitRun(t, project, "config", "user.email", "engine@test.local")
	commit := func(name string) string {
		writeTree(t, project, map[string]string{name + ".txt": name + "\n"})
		gitRun(t, project, "add", "-A")
		gitRun(t, project, "commit", "-qm", name)
		return gitRun(t, project, "rev-parse", "HEAD")
	}
	first := commit("one")
	chat := startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"title":"Chat","text":"/wait"}`, project)))
	until(t, "the chat works", func() bool { return strings.Contains(rowsOf(h, chat), "Waiting.") })
	writeTree(t, project, map[string]string{"draft.txt": "not committed\n"})
	b := bossOf(t, h, chat)
	folder := func(id string) string {
		var now struct{ Thread struct{ Cwd string } }
		if err := json.Unmarshal(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, id)), &now); err != nil {
			t.Fatal(err)
		}
		return now.Thread.Cwd
	}
	apart := `{"task":"/say done","isolation":"worktree","clientRequestId":"k1"}`
	child := b.read(b.tool("delegate_task", apart))
	at := folder(child.ChildThreadID)
	if at == project || gitRun(t, at, "rev-parse", "HEAD") != first {
		t.Fatalf("the child works in %s", at)
	}
	if _, err := os.Stat(filepath.Join(at, "draft.txt")); err == nil {
		t.Error("the child has what its parent did not commit")
	}
	commit("two")
	if again := b.read(b.tool("delegate_task", apart)); again.TaskID != child.TaskID {
		t.Errorf("the same call gave another task: %+v", again)
	}
	if trees := strings.Count(gitRun(t, project, "worktree", "list"), "\n") + 1; trees != 2 {
		t.Errorf("%d checkouts, want the project's and one child's", trees)
	}
	if shared := b.delegate("Shared", "/say done"); folder(shared.ChildThreadID) != project {
		t.Errorf("a child nobody set apart works in %s", folder(shared.ChildThreadID))
	}
}

// A message says which chat its agent wrote it from, and the person's own says nothing.
func TestAMessageSaysWhichAgentSentIt(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/wait")
	until(t, "the chat works", func() bool { return strings.Contains(rowsOf(h, chat), "Waiting.") })
	b := bossOf(t, h, chat)
	child := b.delegate("Child", "/say first").ChildThreadID
	followUntilIdle(t, h, child)
	send := fmt.Sprintf(`{"threadId":%q,"text":`, child)
	toolAnswer(t, b.tool("threads_send", send+`"/say second"}`))
	followUntilIdle(t, h, child)
	stray := startedIn(t, toolAnswer(t, toolAs(t, h, h.run.book.IssueAgent(), "threads_start", `{"provider":"mock","cwd":null,"text":"/say third"}`)))
	h.must("threads.send", send+`"/say fourth"}`)
	followUntilIdle(t, h, child)

	senders := map[string]string{}
	for _, id := range []string{chat, child, stray} {
		var now struct {
			Rows []struct {
				Kind, Text string
				Sender     *struct{ ThreadID string }
			}
		}
		if err := json.Unmarshal([]byte(rowsOf(h, id)), &now); err != nil {
			t.Fatal(err)
		}
		for _, row := range now.Rows {
			if row.Kind != "user_message" {
				continue
			}
			senders[row.Text] = "the person"
			if row.Sender != nil {
				senders[row.Text] = "agent " + row.Sender.ThreadID
			}
		}
	}
	for text, want := range map[string]string{"/wait": "the person", "/say first": "agent " + chat, "/say second": "agent " + chat, "/say third": "agent ", "/say fourth": "the person"} {
		if senders[text] != want {
			t.Errorf("%q was sent by %q, not %q", text, senders[text], want)
		}
	}
}
