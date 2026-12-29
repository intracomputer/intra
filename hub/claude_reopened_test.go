package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

// A chat keeps every reply when Claude is started again between two messages.
func TestAReopenedClaudeKeepsTheEarlierReplies(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	test := filepath.Join(repo, "plugins/agents/test")
	config := Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  pluginsFolder(t, repo),
		Log:      lineLog{t},
		Env: map[string][]string{"agents": {
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=",
			"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"),
			"CLAUDE_RECORDING=" + recordingOf(t, "t3code/multi_turn/claude_transcript"),
		}},
	}
	var h *engineHub
	open := func() {
		run, err := Start(context.Background(), config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.Close)
		h = &engineHub{t: t, run: run}
	}
	open()
	thread := startClaude(t, h, "one")
	before := claudeRows(t, h, thread)
	h.run.Close()
	open()
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"two"}`, thread))
	after := claudeRows(t, h, thread)
	if kindsOf(after) != "user_message assistant_message user_message assistant_message" {
		t.Fatalf("the chat was %+v and is %+v", before, after)
	}
}
