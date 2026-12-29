package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type scheduled struct {
	ScheduledTaskID string
	ThreadID        string
	NextRunAt       *string
	LastRunStatus   string
}

func (b boss) schedule(prompt string, here bool) (out scheduled) {
	b.t.Helper()
	raw := b.tool("schedule_task", fmt.Sprintf(`{"prompt":%q,"schedule":{"type":"interval","everyMs":3600000},"bindToCurrentThread":%t}`, prompt, here))
	if err := json.Unmarshal(toolAnswer(b.t, raw), &out); err != nil {
		b.t.Fatalf("schedule_task: %s (%v)", raw, err)
	}
	return out
}

func (b boss) listed() (out struct{ Tasks []scheduled }) {
	b.t.Helper()
	raw := b.tool("list_scheduled_tasks", `{}`)
	if err := json.Unmarshal(toolAnswer(b.t, raw), &out); err != nil {
		b.t.Fatalf("list_scheduled_tasks: %s (%v)", raw, err)
	}
	return out
}

// An agent schedules work, sees it, runs it at once and deletes it. A chat deleted takes its own along.
func TestAnAgentSchedulesWork(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/say ready")
	followUntilIdle(t, h, chat)
	b := bossOf(t, h, chat)
	here, apart := b.schedule("Look at the build", true), b.schedule("Look elsewhere", false)
	if here.ThreadID != chat || here.NextRunAt == nil || here.LastRunStatus != "never" {
		t.Errorf("the schedule made is %+v", here)
	}
	if got := b.listed().Tasks; len(got) != 2 {
		t.Errorf("listed: %+v", got)
	}

	// Watching a pull request needs Code, which is not here. The rest does not.
	if raw := b.tool("watch_pull_request", `{"number":7}`); !strings.Contains(raw, "The pull request could not be read") {
		t.Errorf("watching without Code: %s", raw)
	}

	// The person sees them in the chat.
	if seen := h.must("list.scheduled.tasks", fmt.Sprintf(`{"threadId":%q}`, chat)); !strings.Contains(string(seen), here.ScheduledTaskID) || !strings.Contains(string(seen), apart.ScheduledTaskID) {
		t.Errorf("the person sees %s", seen)
	}

	named := func(s scheduled) string { return fmt.Sprintf(`{"scheduledTaskId":%q}`, s.ScheduledTaskID) }
	toolAnswer(t, b.tool("run_scheduled_task_now", named(here)))
	until(t, "the run in the chat is answered", func() bool { return strings.Contains(rowsOf(h, chat), heard+"Look at the build") })
	var sent scheduled
	if err := json.Unmarshal(toolAnswer(t, b.tool("run_scheduled_task_now", named(apart))), &sent); err != nil || sent.ThreadID == chat {
		t.Fatalf("the run in a new chat went to %+v (%v)", sent, err)
	}
	until(t, "the run in a new chat is answered", func() bool { return strings.Contains(rowsOf(h, sent.ThreadID), heard+"Look elsewhere") })

	// The chat a schedule started has none start more.
	other := bossOf(t, h, sent.ThreadID)
	if raw := string(other.tool("schedule_task", `{"prompt":"More","schedule":{"type":"interval","everyMs":3600000},"bindToCurrentThread":false}`)); !strings.Contains(raw, "A schedule started this chat") {
		t.Errorf("a scheduled chat made a schedule that starts chats: %s", raw)
	}

	h.must("delete.scheduled.task", named(here))
	if got := b.listed().Tasks; len(got) != 1 || got[0].ScheduledTaskID != apart.ScheduledTaskID {
		t.Errorf("after deleting one: %+v", got)
	}
	h.must("threads.delete", fmt.Sprintf(`{"threadId":%q}`, chat))
	until(t, "the deleted chat's schedule is gone", func() bool { return len(other.listed().Tasks) == 0 })
}
