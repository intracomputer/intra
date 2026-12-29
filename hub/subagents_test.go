package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

// A chat lists the agents Claude started, and stops the one the person names; the other's end stands.
func TestTheAgentsClaudeStartedAreListedAndStopped(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "subagents")
	thread := startClaude(t, h, "Start two agents")
	type agent struct{ ID, Title, State, Detail string }
	stands := func() (lines []agent) {
		t.Helper()
		var now struct{ Subagents []agent }
		if err := json.Unmarshal(h.must("threads.subagents", fmt.Sprintf(`{"threadId":%q}`, thread)), &now); err != nil {
			t.Fatal(err)
		}
		return now.Subagents
	}
	until(t, "one agent works and one is done", func() bool {
		now := stands()
		return len(now) == 2 && now[0].Title == "Scan the repo" && now[0].State == "working" &&
			now[1].Title == "Read the docs" && now[1].State == "done" && now[1].Detail == "The docs are short."
	})
	stop := fmt.Sprintf(`{"threadId":%q,"subagentId":%q}`, thread, stands()[0].ID)
	if out := string(h.must("threads.stop-subagent", stop)); out != `{"stopped":true}` {
		t.Fatalf("threads.stop-subagent: %s", out)
	}
	until(t, "the agent is stopped", func() bool {
		for _, one := range stands() {
			if one.Title == "Scan the repo" {
				return one.State == "stopped"
			}
		}
		return false
	})
	if out := string(h.must("threads.stop-subagent", stop)); out != `{"stopped":false}` {
		t.Errorf("stopping it again: %s", out)
	}
	followUntilIdle(t, h, thread)
	if rows := claudeRowsNow(t, h, thread); rows[len(rows)-1].Text != "One agent finished, one was stopped." {
		t.Errorf("the reply did not go on after the stop: %+v", rows)
	}
}
