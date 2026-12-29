package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func retitled(t *testing.T, h *engineHub, thread string) (title string, changed bool) {
	t.Helper()
	var out struct {
		Thread  struct{ Title string }
		Changed bool
	}
	raw := h.must("threads.retitle", fmt.Sprintf(`{"threadId":%q}`, thread))
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("threads.retitle: %s (%v)", raw, err)
	}
	return out.Thread.Title, out.Changed
}

// Claude names the chat from what was said in it; asked again, it keeps a title that fits.
func TestClaudeNamesAChatAgain(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log")
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_TITLE=Login on Safari", "CLAUDE_LOG="+log)
	// Named by the person, so nothing names it before they ask.
	thread := startClaude(t, h, "please fix it", `"title":"please fix it"`)
	followUntilIdle(t, h, thread)
	if title, changed := retitled(t, h, thread); title != "Login on Safari" || !changed {
		t.Fatalf("named %q, changed %v", title, changed)
	}
	if title, changed := retitled(t, h, thread); title != "Login on Safari" || changed {
		t.Errorf("named again %q, changed %v", title, changed)
	}
	told, _ := os.ReadFile(log)
	for _, want := range []string{"please fix it", `The previous title was \"please fix it\"`, "claude-haiku", "--no-session-persistence"} {
		if !strings.Contains(string(told), want) {
			t.Errorf("Claude was not told %q", want)
		}
	}
	h.must("threads.rename", fmt.Sprintf(`{"threadId":%q,"title":"Mine"}`, thread))
	if title, changed := retitled(t, h, thread); title != "Login on Safari" || !changed {
		t.Errorf("after a rename: %q, changed %v", title, changed)
	}
}

func TestAChatClaudeCannotNameKeepsItsTitle(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_TITLE=")
	thread := startClaude(t, h, "please fix it")
	followUntilIdle(t, h, thread)
	if _, said := h.mustErr("threads.retitle", fmt.Sprintf(`{"threadId":%q}`, thread)); said != "Claude CLI command failed: You've hit your usage limit" {
		t.Errorf("threads.retitle: %q", said)
	}
	if out := string(h.must("threads.list", `{}`)); !strings.Contains(out, `"title":"please fix it"`) {
		t.Errorf("the title went: %s", out)
	}
}
