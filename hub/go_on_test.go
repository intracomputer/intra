package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const wentOn = "Intra restarted and went on with this reply"

// A chat that was at work when the app closed goes on by itself at the next start, once, in the same
// conversation. The owner had to write "continue" in every one (2026-12-26). One they stopped, and one
// that waits for their answer, stay as they are.
func TestAChatAtWorkGoesOnAfterARestart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	h := startEngineHubAt(t, root, nil)
	works, stopped, rests := mockChat(t, h, "/wait"), mockChat(t, h, "/wait"), mockChat(t, h, "/say done")
	asks := startedIn(t, h.must("threads.start", `{"provider":"mock","cwd":null,"title":"Chat","text":"/ask make","permission":"ask"}`))
	for _, chat := range []string{works, stopped} {
		until(t, "the chat works", func() bool { return strings.Contains(rowsOf(h, chat), "Waiting.") })
	}
	until(t, "the chat asks", func() bool { return strings.Contains(rowsOf(h, asks), `"kind":"request"`) })
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, stopped))
	followUntilIdle(t, h, stopped)
	followUntilIdle(t, h, rests)

	for range 2 { // The second start finds nothing left to go on with.
		h.run.Close()
		h = startEngineHubAt(t, root, nil)
		until(t, "the chat went on", func() bool { return strings.Contains(woken(h, works), "Continue where you left off") })
		followUntilIdle(t, h, works)
	}
	if now := rowsOf(h, works); strings.Count(now, wentOn) != 1 || strings.Contains(now, "Cancelled because") {
		t.Errorf("the chat does not say once that it went on: %s", now)
	}
	time.Sleep(300 * time.Millisecond)
	for what, chat := range map[string]string{"stopped": stopped, "at rest": rests, "that asks": asks} {
		if now := rowsOf(h, chat); strings.Contains(now, wentOn) {
			t.Errorf("a chat %s went on: %s", what, now)
		}
	}
}

// The same with Claude's own program, which ends with the app: its end is no end of the reply, and the
// next one takes up the same session.
func TestClaudeGoesOnAfterARestart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	test, _ := filepath.Abs("../plugins/agents/test")
	pid := filepath.Join(t.TempDir(), "pid")
	open := func(more ...string) *engineHub {
		return startEngineHubAt(t, root, map[string][]string{"agents": append([]string{
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"), "INTRA_CLAUDE_MANIFEST_URL=",
			"CLAUDE_RECORDING=" + recordingOf(t, "t3code/multi_turn/claude_transcript"),
		}, more...)})
	}
	h := open("CLAUDE_HANGS=" + pid)
	chat := startClaude(t, h, "go")
	until(t, "Claude has the message", func() bool { said, _ := os.ReadFile(pid); return len(said) > 0 })
	until(t, "Claude writes", func() bool { return strings.Contains(rowsOf(h, chat), "On it") })
	h.run.Close()
	if err := os.Remove(pid); err != nil {
		t.Fatal(err)
	}

	h = open("CLAUDE_HANGS=" + pid)
	until(t, "Claude has the next message", func() bool { said, _ := os.ReadFile(pid); return len(said) > 0 })
	now := standsAt(t, h, chat)
	if rows := rowsOf(h, chat); now.Thread.Status != "running" || strings.Count(rows, wentOn) != 1 {
		t.Errorf("the chat after the restart is %s: %s", now.Thread.Status, rows)
	}
}
