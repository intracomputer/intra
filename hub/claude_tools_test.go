package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Claude in a chat is given the app's own tools, the browser's among them, and none of the person's
// alone.
func TestClaudeHasTheAppsTools(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	test := filepath.Join(repo, "plugins/agents/test")
	plugins, seen := pluginsFolder(t, repo), filepath.Join(t.TempDir(), "tools")
	putCommand(t, filepath.Dir(plugins))
	// What an earlier app kept of its questions counts for nothing now, and stays as it is.
	root, old := t.TempDir(), `{"paused":true,"grants":{"team:Q6L2SF6YDW":{"label":"claude","decision":"deny","expiresAtMs":0}}}`
	if err := os.WriteFile(filepath.Join(root, "doorbell.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  plugins,
		Log:      lineLog{t},
		Env: map[string][]string{"agents": {
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=",
			"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"),
			"CLAUDE_RECORDING=" + recordingOf(t, "claude_browser"),
			"CLAUDE_TOOLS=" + seen,
			"CLAUDE_SHELL=intra --help; intra theme get; for no in 'state get' 'browser-native passwords' 'mcpservers list'; do intra $no; echo \"$no: $?\"; done; env",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	h := &engineHub{t: t, run: run}
	rows := claudeRows(t, h, startClaude(t, h, "What does a yearly mooring cost for a 7 metre boat?"))
	var used, did []string
	for _, row := range rows {
		if row.Tool.Name != "" {
			used = append(used, row.Tool.Name)
			did = append(did, row.Title)
			if row.Tool.Kind != "browser" {
				t.Errorf("%s is drawn as %q, not as the browser", row.Tool.Name, row.Tool.Kind)
			}
		}
	}
	if got := strings.Join(used, " "); got != strings.TrimSpace(strings.Repeat("browser_run ", 5)) {
		t.Errorf("the chat shows the tools Claude used as %q", got)
	}
	if got := did[len(did)-1]; got != "Clicked “Fees and forms”, read “Mooring fees”" {
		t.Errorf("the chat says of the last script %q", got)
	}
	if last := rows[len(rows)-1]; !strings.Contains(last.Text, "265") {
		t.Errorf("the chat ends on %+v", last)
	}

	raw, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	tools := strings.Split(string(raw), "\n")
	for _, want := range []string{"run"} {
		if !slices.Contains(tools, "mcp__intra__browser_"+want) {
			t.Errorf("Claude has no browser_%s: %s", want, raw)
		}
	}
	for _, want := range []string{"You have a browser", "You can start other agents"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("Claude is not told %q: %s", want, raw)
		}
	}
	for _, want := range []string{"background_wait", "delegate_task", "task_status", "task_cancel", "orchestrator_capabilities", "schedule_task", "list_scheduled_tasks", "run_scheduled_task_now", "delete_scheduled_task", "watch_pull_request", "unwatch_pull_request", "threads_start"} {
		if !slices.Contains(tools, "mcp__intra__"+want) {
			t.Errorf("Claude has no %s: %s", want, raw)
		}
	}
	for _, never := range []string{"open", "snapshot", "act", "agent-control", "agent-lock-remove", "import-run"} {
		if slices.Contains(tools, "mcp__intra__browser_"+never) {
			t.Errorf("Claude was given browser_%s, which is the person's", never)
		}
	}

	shell, err := os.ReadFile(seen + ".shell")
	if err != nil {
		t.Fatal(err)
	}
	said := string(shell)
	for _, want := range []string{"bookmarks", `"accent"`, "state get: 2", "browser-native passwords: 2", "mcpservers list: 2", "INTRA_MCP_THREAD="} {
		if !strings.Contains(said, want) {
			t.Errorf("`intra` in Claude's shell has no %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "INTRA_TOKEN=") || strings.Contains(said, "INTRA_SOCKET=") || strings.Contains(said, run.Person) {
		t.Error("Claude's shell holds a token of Intra's")
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "doorbell.json")); string(raw) != old {
		t.Errorf("the old doorbell.json was changed: %s", raw)
	}
}
