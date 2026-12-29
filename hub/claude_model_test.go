package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Picking another model in a chat goes with the next message: Claude answers it on that model in
// the same session, so it still has what was said before.
func TestAnotherModelGoesOnWithTheSameClaudeSession(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	test := filepath.Join(repo, "plugins/agents/test")
	home, log := t.TempDir(), filepath.Join(t.TempDir(), "claude.log")
	writeTree(t, home, map[string]string{".claude.json": `{"email":"me@work.test"}`})
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  pluginsFolder(t, repo),
		Log:      lineLog{t},
		Env: map[string][]string{"agents": {
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", "HOME=" + home, "CLAUDE_CONFIG_DIR=",
			"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"), "CLAUDE_ACCOUNTS=1",
			"CLAUDE_RECORDING=" + recordingOf(t, "claude_chat"), "CLAUDE_LOG=" + log,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	h := &engineHub{t: t, run: run}
	first := haikuOf(t, h)
	at := slices.IndexFunc(claudeListed(t, h).Models, func(model string) bool { return strings.Contains(model, "sonnet") })
	other := claudeListed(t, h).Models[at]

	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	start := fmt.Sprintf(`{"provider":"claude-code","model":%q,"cwd":%q,"text":"Reply with exactly these words: the blue lamp"}`, first, t.TempDir())
	if err := json.Unmarshal(h.must("threads.start", start), &started); err != nil {
		t.Fatal(err)
	}
	thread := started.Thread.ID
	followUntilIdle(t, h, thread)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"And now?","model":%q}`, thread, other))
	followUntilIdle(t, h, thread)
	if now := standsAt(t, h, thread).Thread.Model; now != other {
		t.Fatalf("the thread runs on %q, picked %q", now, other)
	}

	var session, model string
	var answeredOn []string
	file, err := os.Open(log)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		var entry struct {
			Argv  []string `json:"argv"`
			Model string   `json:"model"`
			User  bool     `json:"user"`
		}
		if err := json.Unmarshal(lines.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		flag := func(name string) string {
			for i, word := range entry.Argv {
				if word == name {
					return entry.Argv[i+1]
				}
				if rest, found := strings.CutPrefix(word, name+"="); found {
					return rest
				}
			}
			return ""
		}
		// A run that names the chat asks for a title's shape and belongs to no session.
		if flag("--json-schema") != "" {
			continue
		}
		switch {
		case entry.Argv != nil:
			model = flag("--model")
			switch {
			case session == "":
				session = flag("--session-id")
			case flag("--resume") != session:
				t.Fatalf("Claude was started again without the chat's session %s: %v", session, entry.Argv)
			}
		case entry.Model != "":
			model = entry.Model
		case entry.User:
			answeredOn = append(answeredOn, model)
		}
	}
	if len(answeredOn) != 2 || !strings.Contains(answeredOn[0], "haiku") || !strings.Contains(answeredOn[1], "sonnet") {
		t.Fatalf("the two messages were answered on %v", answeredOn)
	}
}

// A queued message keeps the model it was sent with, whatever is picked after it, and the reply
// that is running stays on its own.
func TestAQueuedMessageCarriesItsOwnModel(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	start := fmt.Sprintf(`{"provider":"mock","model":"mock-1","cwd":%q,"text":"/stream 2"}`, t.TempDir())
	if err := json.Unmarshal(h.must("threads.start", start), &started); err != nil {
		t.Fatal(err)
	}
	thread := started.Thread.ID
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/wait","model":"mock-nine","queue":true}`, thread))
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/say last","model":"mock-1","queue":true}`, thread))
	if now := standsAt(t, h, thread).Thread; now.Status != "running" || now.Model != "mock-1" {
		t.Fatalf("the running reply: %+v", now)
	}
	until(t, "the first queued message runs on its own model", func() bool {
		rows := standsAt(t, h, thread).Rows
		return rows[len(rows)-1].Text == "Waiting." && standsAt(t, h, thread).Thread.Model == "mock-nine"
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	until(t, "the thread stops", func() bool { return standsAt(t, h, thread).Thread.Status == "idle" })
	h.must("threads.resume", fmt.Sprintf(`{"threadId":%q}`, thread))
	until(t, "the second queued message runs on its own model", func() bool {
		now := standsAt(t, h, thread)
		return now.Thread.Status == "idle" && now.Rows[len(now.Rows)-1].Text == "last" && now.Thread.Model == "mock-1"
	})
}
