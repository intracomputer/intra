package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// An agent runs agents of the two other providers: it starts both, steers one while it works, stops the other, ends
// its turn, is woken by the first one's result, talks to it again and waits for its answer.
//
// It replays the chat of a real one (recorded_test.go), whose agents were real too. A replay has no agents: it shows
// how the chat tells it. To record it again, all three CLIs signed in:
//
//	INTRA_RECORD=<claude|codex|opencode> scripts/hub-tests.sh Recorded<Claude|Codex|OpenCode>Delegates
func TestARecordedClaudeDelegates(t *testing.T) { delegates(t, "claude", "codex", "opencode") }

func TestARecordedCodexDelegates(t *testing.T) { delegates(t, "codex", "opencode", "claude") }

func TestARecordedOpenCodeDelegates(t *testing.T) { delegates(t, "opencode", "claude", "codex") }

var smallest = map[string]string{"claude": "haiku", "codex": "gpt-6-luna", "opencode": "opencode/big-pickle"}

func delegates(t *testing.T, boss, steered, stopped string) {
	t.Helper()
	t.Parallel()
	c := recordedChat(t, boss, "delegates")
	repo, _ := filepath.Abs("..")
	plugins := pluginsFolder(t, repo)
	putCommand(t, filepath.Dir(plugins))
	env := c.env
	if c.real {
		for _, one := range []string{steered, stopped} {
			// The person's settings, memory and servers stay out of an agent on Claude too.
			real, err := exec.LookPath(one)
			if err != nil {
				t.Fatal(err)
			}
			if one != "claude" {
				env = append(env, "INTRA_"+strings.ToUpper(one)+"_BINARY="+real)
				continue
			}
			alone := filepath.Join(t.TempDir(), "claude")
			script := fmt.Sprintf("#!/bin/sh\nRECORD_PROVIDER=claude RECORD_REAL='%s' RECORD_RAW='%s' exec '%s' \"$@\"\n", real, filepath.Join(t.TempDir(), "raw"), filepath.Join(repo, "plugins/agents/test/record.py"))
			if err := os.WriteFile(alone, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			env = append(env, "INTRA_CLAUDE_BINARY="+alone)
		}
	}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
		Env: map[string][]string{"agents": env},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	h := &engineHub{t: t, run: run}
	id, listed := c.ready(t, h, boss)
	model := listed.Models[0].ID
	// As a recording has them.
	target := map[string][2]string{"claude": {"claude-code", "claude-haiku-5-5"}, "codex": {"codex", smallest["codex"]}, "opencode": {"opencode", smallest["opencode"]}}
	if c.real {
		model = modelNamed(t, listed, smallest[boss])
		for _, one := range []string{steered, stopped} {
			child, models := c.ready(t, h, one)
			target[one] = [2]string{child, modelNamed(t, models, smallest[one])}
		}
	}
	said := fmt.Sprintf(`Use only your intra tools, never your own subagents or the shell. Do these steps in order, each once:
1. delegate_task with title "Pear", target {"providerInstanceId":%q,"model":%q}, and exactly this task: Run exactly this in the shell, in the foreground: sleep 25. Then reply with the word pear and every other word you were told meanwhile, and nothing else.
2. delegate_task with title "Counter", target {"providerInstanceId":%q,"model":%q}, and exactly this task: Run exactly this in the shell, in the foreground: sleep 170. Then reply done.
3. threads_steer with Pear's childThreadId and the text: The other word is plum7391.
4. task_cancel for Counter.
5. End your turn now, without waiting.
Later Pear's result reaches you. Then, in that turn: threads_send to Pear's childThreadId with the text: Reply with the word fig and nothing else. Then threads_wait for that thread, then threads_read it, and reply with exactly one line: RESULT <Pear's words> <the last word it said>`,
		target[steered][0], target[steered][1], target[stopped][0], target[stopped][1])
	more := ""
	if boss == "codex" {
		// An agent's result may join the turn that still runs. Its smallest model needs that said, and some thought.
		said = strings.Replace(said, "Later Pear's result reaches you. Then, in that turn:", "Pear's result reaches you later, or before this turn ends. Once you have it and did the steps above:", 1)
		more = `,"reasoning":"medium"`
	}
	start, _ := json.Marshal(map[string]any{"provider": id, "model": model, "cwd": c.folder, "title": "Recorded", "permission": "full", "text": said})
	thread := startedIn(t, h.must("threads.start", strings.TrimSuffix(string(start), "}")+more+"}"))
	t.Cleanup(func() {
		if t.Failed() || c.real {
			logWork(t, h, thread)
			for _, one := range workAgents(t, h, thread) {
				if one.ThreadID != nil {
					t.Logf("--- the chat of %s", one.Title)
					logWork(t, h, *one.ThreadID)
				}
			}
		}
	})
	// Whether the chat shows each step, in order. The later ones follow an agent's result, which a replay has not, and
	// OpenCode may put several of them in one script.
	steps := func() {
		t.Helper()
		left := []string{"delegate_task", "delegate_task", "threads_steer", "task_cancel"}
		if c.real && boss != "opencode" {
			left = append(left, "threads_send", "threads_wait", "threads_read")
		}
		var used []string
		for _, row := range claudeRowsNow(t, h, thread) {
			if row.Kind == "tool" {
				used = append(used, row.Tool.Name+" "+row.Status)
			}
			if len(left) > 0 && row.Status == "completed" && row.Tool.Name == left[0] {
				left = left[1:]
			}
		}
		if len(left) > 0 {
			t.Errorf("the chat does not show %v: %v", left, used)
		}
	}
	if !c.real {
		until(t, "the reply ends", func() bool { return isIdle(t, h, thread) && len(claudeRowsNow(t, h, thread)) > 1 })
		steps()
		return
	}
	c.until(t, "the agent answers with what its agent said", func() bool {
		rows := claudeRowsNow(t, h, thread)
		last := rows[len(rows)-1]
		return isIdle(t, h, thread) && last.Kind == "assistant_message" && strings.Contains(last.Text, "RESULT")
	})
	rows := claudeRowsNow(t, h, thread)
	for _, word := range []string{"pear", "plum7391", "fig"} {
		if last := strings.ToLower(rows[len(rows)-1].Text); !strings.Contains(last, word) {
			t.Errorf("no %s in %q", word, last)
		}
	}
	steps()
	states := map[string]string{}
	for _, one := range workAgents(t, h, thread) {
		states[one.Title] = one.State
	}
	if states["Pear"] != "done" || states["Counter"] != "stopped" {
		t.Errorf("its agents: %v", states)
	}
}
