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

func (h antigravityHub) words(t *testing.T, thread string) string {
	t.Helper()
	var said []string
	for _, row := range claudeRowsNow(t, h.engineHub, thread) {
		if row.Kind == "user_message" || row.Kind == "assistant_message" {
			said = append(said, row.Text)
		}
	}
	return strings.Join(said, "|")
}

func (h antigravityHub) titleOf(t *testing.T, id string) string {
	t.Helper()
	var list struct{ Threads []struct{ ID, Title string } }
	if err := json.Unmarshal(h.must("threads.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	for _, thread := range list.Threads {
		if thread.ID == id {
			return thread.Title
		}
	}
	return ""
}

// The turn stays open while a command it left running goes on, and has what Antigravity says once it ends.
func TestAntigravitysTurnLastsAsLongAsItsCommand(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "leaves")
	until(t, "it answers", func() bool { return h.words(t, thread) == "leaves|Hello from Antigravity." })
	if isIdle(t, h.engineHub, thread) {
		t.Fatal("the turn ended before its command")
	}
	until(t, "the turn ends", func() bool { return isIdle(t, h.engineHub, thread) })
	rows := claudeRowsNow(t, h.engineHub, thread)
	if got := kindsOf(rows); got != "user_message tool assistant_message assistant_message" || rows[1].Status != "completed" || rows[3].Text != "The command ended." {
		t.Fatalf("rows: %+v", rows)
	}
}

// Not for a server it left running on purpose.
func TestAntigravitysTurnDoesNotWaitForADaemon(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "daemon")
	begun := time.Now()
	followUntilIdle(t, h.engineHub, thread)
	if took := time.Since(begun); took > 2*time.Second {
		t.Fatalf("the turn took %s", took)
	}
}

func TestAMessageOrAStopReachesAntigravityWhileOnlyItsCommandRuns(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "stays")
	until(t, "it answers", func() bool { return h.words(t, thread) == "stays|Hello from Antigravity." })
	h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"also this"}`, thread))
	until(t, "it answers that too", func() bool {
		return h.words(t, thread) == "stays|Hello from Antigravity.|also this|Hello from Antigravity."
	})
	if isIdle(t, h.engineHub, thread) {
		t.Fatal("the turn ended before its command")
	}
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	until(t, "the thread stops", func() bool { return isIdle(t, h.engineHub, thread) })
	until(t, "Antigravity is told to stop", func() bool { return len(h.heard(t, "session/cancel")) == 1 })
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"go on"}`, thread))
	until(t, "it goes on", func() bool { return strings.HasSuffix(h.words(t, thread), "|go on|Hello from Antigravity.") })
	if resumed := h.heard(t, "session/resume"); len(resumed) != 0 {
		t.Fatal("its process was ended for a stop it had nothing to answer to")
	}
}

// What it says long after its turn is a turn of its own, which nobody's message began.
func TestAntigravityGoesOnByItself(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "alarm")
	followUntilIdle(t, h.engineHub, thread)
	until(t, "it speaks", func() bool { return strings.HasSuffix(h.words(t, thread), "Hello from Antigravity.|The alarm rang.") })
	until(t, "that turn ends", func() bool { return isIdle(t, h.engineHub, thread) })
	if prompts := h.heard(t, "session/prompt"); len(prompts) != 1 {
		t.Fatalf("it was sent %v", prompts)
	}
}

// Then it asks for leave as in any other turn.
func TestAntigravityAsksForLeaveWhenItGoesOnByItself(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "watch", `"permission":"ask"`)
	followUntilIdle(t, h.engineHub, thread)
	row := asked(t, h.engineHub, thread)
	if row.Request.Kind != "approval" || row.Request.Command != "echo TOOL_OK" {
		t.Fatalf("the card: %+v", *row.Request)
	}
	answer(t, h.engineHub, thread, row.Request.RequestID, `"decision":"decline"`)
	until(t, "it goes on", func() bool { return strings.HasSuffix(h.words(t, thread), "|The watch is over.") })
	if replies := h.replies(t); !strings.Contains(replies, `"optionId":"no"`) {
		t.Fatalf("Antigravity was told %s", replies)
	}
}

// A helper has a chat of its own, read from Antigravity's files, and the turn lasts until it is done.
func TestAntigravitysHelperHasAChatOfItsOwn(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "helper")
	var helper listedAgent
	until(t, "the helper works", func() bool {
		all := subagentsOf(t, h.engineHub, thread)
		if len(all) == 1 {
			helper = all[0]
		}
		return helper.State == "working" && helper.Title == "Researcher"
	})
	rows := func() []claudeRow { return claudeRowsNow(t, h.engineHub, helper.ThreadID) }
	until(t, "its command shows", func() bool { return kindsOf(rows()) == "user_message reasoning tool" })
	if got := rows(); got[0].Text != "Look around the folder." || got[2].Tool.Detail != "ls -la" || got[2].Status == "completed" {
		t.Fatalf("its chat: %+v", got)
	}
	if isIdle(t, h.engineHub, thread) {
		t.Fatal("the turn ended before its helper")
	}
	until(t, "the turn ends", func() bool { return isIdle(t, h.engineHub, thread) })
	if got := subagentsOf(t, h.engineHub, thread); len(got) != 1 || got[0].State != "done" {
		t.Fatalf("the helpers: %+v", got)
	}
	got := rows()
	if kindsOf(got) != "user_message reasoning tool assistant_message" || got[2].Status != "completed" || !strings.Contains(got[2].Text, "notes.txt") || got[3].Text != "One file." {
		t.Fatalf("its chat: %+v", got)
	}
	if words := h.words(t, thread); words != "helper|Hello from Antigravity.|The helper found one file." {
		t.Fatalf("the chat: %s", words)
	}
	if title := h.titleOf(t, helper.ThreadID); title != "Researcher" {
		t.Fatalf("its chat is called %q", title)
	}
}

func TestStoppingAntigravityStopsItsHelper(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "helper wait")
	until(t, "the helper works", func() bool {
		all := subagentsOf(t, h.engineHub, thread)
		return len(all) == 1 && all[0].State == "working"
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	until(t, "both stop", func() bool {
		return isIdle(t, h.engineHub, thread) && subagentsOf(t, h.engineHub, thread)[0].State == "stopped"
	})
}

// Antigravity copies no chat, so its fork is told what was said.
func TestAForkInAntigravityIsToldTheConversation(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.start(t, "The first ask")
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"fork-1"}`, thread))
	h.must("threads.send", `{"threadId":"fork-1","text":"And the second"}`)
	followUntilIdle(t, h.engineHub, "fork-1")
	// The fork is named too, in a chat apart.
	var prompts, chats []string
	for _, prompt := range h.heard(t, "session/prompt") {
		if strings.Contains(prompt, "Use only the input below.") {
			continue
		}
		var to struct{ SessionID string }
		if err := json.Unmarshal([]byte(prompt), &to); err != nil {
			t.Fatal(err)
		}
		prompts, chats = append(prompts, prompt), append(chats, to.SessionID)
	}
	if len(prompts) != 2 {
		t.Fatalf("it was sent %v", prompts)
	}
	for _, said := range []string{"The first ask", "Hello from Antigravity.", "And the second"} {
		if !strings.Contains(prompts[1], said) {
			t.Errorf("the fork was not told %q: %s", said, prompts[1])
		}
	}
	if chats[0] == chats[1] {
		t.Error("the fork has no chat of its own")
	}
}

// The chat is named in a chat apart, of which nothing stays.
func TestAntigravityNamesAChat(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.startUnnamed(t, "hello there")
	until(t, "the chat is named", func() bool { return h.titleOf(t, thread) == "Named by Antigravity" })
	followUntilIdle(t, h.engineHub, thread)
	var started []struct {
		Started int
		Args    []string
	}
	data, _ := os.ReadFile(h.log)
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct {
			Started int
			Args    []string
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Started > 0 {
			started = append(started, entry)
		}
	}
	state := filepath.Join(started[0].Args[2], started[0].Args[4])
	left, _ := filepath.Glob(filepath.Join(state, "conversations", "*"))
	chats, _ := filepath.Glob(filepath.Join(state, "brain", "*"))
	if len(left)+len(chats) != 0 {
		t.Fatalf("it left %v %v", left, chats)
	}
}

func TestAntigravityOnlyAnswersWhenItNamesAChat(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t)
	thread := h.startUnnamed(t, "stray")
	until(t, "it is stopped", func() bool { return len(h.heard(t, "session/cancel")) > 0 })
	followUntilIdle(t, h.engineHub, thread)
	if title := h.titleOf(t, thread); title == "Named by Antigravity" {
		t.Fatal("it was let do more than answer")
	}
}
