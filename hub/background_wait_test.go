package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// leftBuild is T3's recording of a command left in the background, up to the end of its reply: the build goes on. Told
// again after a restart, the CLI says it is back.
func leftBuild(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(recordingOf(t, "t3code/claude_background_task_after_root/claude_transcript"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	var said, over string
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "sleep 25 && echo L2_BG_DONE", "make site"), "\n") {
		if strings.Contains(line, `"label":"background_tasks_changed:empty"`) {
			break
		}
		if strings.Contains(line, `"label":"assistant:root-final"`) {
			said = line
		}
		if strings.Contains(line, `"label":"result:root"`) {
			over = line
		}
		lines = append(lines, line)
	}
	if said == "" || over == "" {
		t.Fatal("the recording has another form")
	}
	lines = append(lines,
		`{"type":"expect_outbound","label":"query.open","frame":{"type":"query.open","resume":"again"}}`,
		`{"type":"expect_outbound","label":"prompt.offer:2","frame":{"type":"prompt.offer"}}`,
		strings.NewReplacer("L2_STARTED", "The build runs again.", "msg_", "msg_again").Replace(said),
		strings.ReplaceAll(over, "L2_STARTED", "The build runs again."))
	path := filepath.Join(t.TempDir(), "left.ndjson")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A chat that ended its reply to wait for its build goes on by itself when Intra starts again, for the build ended with it.
// One that left a command and said nothing stays at rest: that may be a server.
func TestAChatThatWaitsForItsBuildGoesOnAfterARestart(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins, root := pluginsFolder(t, repo), t.TempDir()
	env := map[string][]string{"agents": {
		"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=",
		"INTRA_CLAUDE_BINARY=" + filepath.Join(repo, "plugins/agents/test/claude.py"),
		"CLAUDE_RECORDING=" + leftBuild(t),
		"CLAUDE_CONFIG_DIR=" + t.TempDir(),
	}}
	start := func() *engineHub {
		run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: plugins, Log: lineLog{t}, Env: env})
		if err != nil {
			t.Fatal(err)
		}
		return &engineHub{t: t, run: run}
	}
	h := start()
	waits, leaves := startClaude(t, h, "Build the site"), startClaude(t, h, "Start the server")
	followUntilIdle(t, h, waits)
	followUntilIdle(t, h, leaves)

	b := bossOf(t, h, waits)
	if raw := b.tool("background_wait", `{"taskIds":["gone"]}`); !strings.Contains(raw, "not running: each has already ended") {
		t.Errorf("a command that runs no more: %s", raw)
	}
	var now struct{ Matched, Unmatched []string }
	raw := b.tool("background_wait", `{"taskIds":["bc9gkn8ei","gone"]}`)
	if err := json.Unmarshal(toolAnswer(t, raw), &now); err != nil || fmt.Sprint(now.Matched, now.Unmatched) != "[bc9gkn8ei] [gone]" {
		t.Fatalf("background_wait: %s (%v)", raw, err)
	}
	until(t, "the chat to show that it waits", func() bool { return strings.Contains(rowsOf(h, waits), `"awaited":true`) })
	h.run.Close()

	h = start()
	t.Cleanup(h.run.Close)
	until(t, "the chat to go on", func() bool { return strings.Contains(rowsOf(h, waits), "The build runs again.") })
	contains(t, "what it was told", json.RawMessage(rowsOf(h, waits)), "Intra restarted and stopped background work", "make site")
	if rows := rowsOf(h, leaves); strings.Contains(rows, "Intra restarted") || strings.Contains(rows, "The build runs again.") {
		t.Errorf("a chat that waits for nothing went on: %s", rows)
	}
}
