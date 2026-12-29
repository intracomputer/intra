package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `/` and `$` list what Claude has in the folder; a skill sent by its name runs as one.
func TestClaudesCommandsAndSkills(t *testing.T) {
	t.Parallel()
	claude, work, log := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "log")
	for path, text := range map[string]string{
		filepath.Join(claude, "skills/mine/SKILL.md"):         "---\ndescription: The person's own\n---\n",
		filepath.Join(work, ".claude/skills/deploy/SKILL.md"): "---\ndescription: Ships it\n---\n",
		filepath.Join(work, ".claude/skills/quiet/SKILL.md"):  "---\nuser-invocable: false\n---\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_CONFIG_DIR="+claude, "CLAUDE_LOG="+log)
	list := func(route, params string) string {
		t.Helper()
		var out struct {
			Rows []struct{ Kind, Label, Detail string }
		}
		raw := h.must(route, params)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s: %s (%v)", route, raw, err)
		}
		var rows []string
		for _, row := range out.Rows {
			rows = append(rows, row.Kind+" "+row.Label+": "+row.Detail)
		}
		return strings.Join(rows, "\n")
	}
	want := "command /compact: Summarize the conversation and reduce context usage [instructions]\n" +
		"command /review: Review a pull request <number>\n" +
		"skill deploy: Ships it\nskill mine: The person's own"
	// Named here: the program would start Claude once more to name it, at a time of its own.
	thread := startClaude(t, h, "Hello", `"title":"Hello"`, fmt.Sprintf(`"cwd":%q`, work))
	followUntilIdle(t, h, thread)
	inChat := fmt.Sprintf(`{"threadId":%q}`, thread)
	if got := list("threads.invocations", fmt.Sprintf(`{"threadId":%q,"cached":true}`, thread)); got != "" {
		t.Errorf("before any look: %s", got)
	}
	if got := list("providers.invocations", fmt.Sprintf(`{"provider":"claude-code","cwd":%q}`, work)); got != want {
		t.Errorf("a new chat offers:\n%s", got)
	}
	runs := func() int {
		told, _ := os.ReadFile(log)
		return strings.Count(string(told), `"argv"`)
	}
	before := runs()
	for _, params := range []string{inChat, fmt.Sprintf(`{"threadId":%q,"cached":true}`, thread)} {
		if got := list("threads.invocations", params); got != want {
			t.Errorf("the chat offers:\n%s", got)
		}
	}
	if after := runs(); after != before {
		t.Errorf("Claude was started %d more times for a list already had", after-before)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"use $deploy now"}`, thread))
	followUntilIdle(t, h, thread)
	sessions, _ := filepath.Glob(filepath.Join(claude, "projects/work/*.jsonl"))
	said := ""
	for _, session := range sessions {
		text, _ := os.ReadFile(session)
		said += string(text)
	}
	if !strings.Contains(said, `"/deploy now"`) {
		t.Errorf("Claude was not asked to run the skill: %s", said)
	}
}
