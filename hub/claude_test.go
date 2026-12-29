package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// startClaudeHub serves Claude on a stand-in for its CLI that replays one of T3 Code's recorded
// sessions, so a turn takes the whole path (hub, Agents, T3's adapter, a child process) and no
// account.
func startClaudeHub(t *testing.T, recording string, env ...string) *engineHub {
	t.Helper()
	test, _ := filepath.Abs("../plugins/agents/test")
	return startEngineHubEnv(t, map[string][]string{"agents": append([]string{
		"INTRA_AGENTS_MOCK=",
		"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"),
		"INTRA_CLAUDE_MANIFEST_URL=",
		"CLAUDE_RECORDING=" + recordingOf(t, recording),
	}, env...)})
}

type claudeRow struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Tool   struct {
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		Detail string `json:"detail"`
		Diff   []struct{ Path, OldPath, Patch string }
		Read   struct {
			Path       string
			Start, End int
			Lines      []string
		}
	} `json:"tool"`
}

func claudeRows(t *testing.T, h *engineHub, thread string) []claudeRow {
	t.Helper()
	followUntilIdle(t, h, thread)
	rows := claudeRowsNow(t, h, thread)
	for _, row := range rows {
		if row.Status != "completed" {
			t.Fatalf("a finished reply left a row %s: %+v", row.Status, row)
		}
	}
	return rows
}

func claudeRowsNow(t *testing.T, h *engineHub, thread string) []claudeRow {
	t.Helper()
	var follow struct {
		Rows []claudeRow `json:"rows"`
	}
	out := h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))
	if err := json.Unmarshal(out, &follow); err != nil {
		t.Fatalf("threads.follow: %s (%v)", out, err)
	}
	return follow.Rows
}

// As T3 lists them: the current ones, then the legacy ones.
func TestClaudeOffersItsModels(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript")
	want := "claude-opus-5-6 claude-sonnet-5-6 claude-opus-5-5 claude-sonnet-5-5 claude-fable-5-2 claude-haiku-5-5 " +
		"claude-fable-5-1 claude-fable-5 claude-opus-5 claude-opus-4-8 claude-opus-4-7 claude-opus-4-6 claude-opus-4-5 " +
		"claude-sonnet-5 claude-sonnet-4-6 claude-haiku-4-5"
	until(t, "Claude's models", func() bool { return strings.Join(claudeListed(t, h).Models, " ") == want })
}

func startClaude(t *testing.T, h *engineHub, said string, more ...string) string {
	t.Helper()
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"claude-code","cwd":%q,"text":%q%s}`, t.TempDir(), said, strings.Join(append([]string{""}, more...), ",")))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return started.Thread.ID
}

func kindsOf(rows []claudeRow) string {
	kinds := make([]string, len(rows))
	for i, row := range rows {
		kinds[i] = row.Kind
	}
	return strings.Join(kinds, " ")
}

func TestClaudeAnswersTurnAfterTurn(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript")
	thread := startClaude(t, h, "one")
	claudeRows(t, h, thread)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"two"}`, thread))
	rows := claudeRows(t, h, thread)
	if got := kindsOf(rows); got != "user_message assistant_message user_message assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if rows[1].Text != "first fixture turn complete" || rows[2].Text != "two" || rows[3].Text != "second fixture turn complete" {
		t.Fatalf("texts: %+v", rows)
	}
}

func TestClaudeThinksRunsACommandAndAnswers(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript")
	rows := claudeRows(t, h, startClaude(t, h, "run it"))
	if got := kindsOf(rows); got != "user_message reasoning assistant_message tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if tool := rows[3]; tool.Tool.Kind != "command" || !strings.HasPrefix(tool.Tool.Detail, "for i in 1 2 3 4") || !strings.Contains(tool.Text, "stream line 4") {
		t.Fatalf("command: %+v", tool)
	}
	if rows[4].Text != "command output fixture complete" {
		t.Fatalf("answer: %+v", rows[4])
	}
}

func TestClaudeReadsFiles(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/tool_call_read_only/claude_transcript")
	rows := claudeRows(t, h, startClaude(t, h, "read them"))
	if got := kindsOf(rows); got != "user_message reasoning assistant_message tool tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if rows[3].Tool.Name != "Read" || !strings.HasSuffix(rows[3].Tool.Detail, "package.json") {
		t.Fatalf("read: %+v", rows[3])
	}
	if read := rows[3].Tool.Read; read.Start != 1 || read.End != 7 || len(read.Lines) != 7 || read.Lines[1] != `  "name": "claude-read-only-fixture",` || rows[3].Text != "" {
		t.Fatalf("what it read: %+v", rows[3])
	}
}

// No recording of T3's edits a file: claude_edit is its read one with the second read made an edit.
func TestClaudeEditsAFile(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "claude_edit")
	rows := claudeRows(t, h, startClaude(t, h, "keep a margin"))
	if got := kindsOf(rows); got != "user_message reasoning assistant_message tool tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	diff := rows[4].Tool.Diff
	if len(diff) != 1 || diff[0].Path != "/work/harbour/src/tides.ts" || !strings.HasPrefix(diff[0].Patch, "@@ -2,6 +2,7 @@\n \n") || !strings.HasSuffix(diff[0].Patch, "\n }\n\\ No newline at end of file") {
		t.Fatalf("the change: %+v", rows[4])
	}
}
