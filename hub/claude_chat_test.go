package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// One real chat, start to end, on an account that is not in Claude's own folder: Claude answers,
// runs a command, is stopped, answers again, and goes on with the same chat after the hub was
// closed and opened.
//
// It replays the recording of a real Claude, on Haiku (recorded_test.go).
func TestARecordedClaudeChat(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	c := recordedChat(t, "claude", "chat")
	config := Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  pluginsFolder(t, repo),
		Log:      lineLog{t},
	}
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".claude/settings.json": "{}", ".claude.json": "{}", ".claude-old/.claude.json": "{}", ".claude-work/.claude.json": `{"email":"me@work.test"}`,
	})
	env := c.env
	if c.real {
		config.Path = loginPath()
	} else {
		env = append(env, "HOME="+home, "CLAUDE_CONFIG_DIR=", "CLAUDE_ACCOUNTS=1")
	}
	config.Env = map[string][]string{"agents": env}
	open := func() *engineHub {
		run, err := Start(context.Background(), config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.Close)
		return &engineHub{t: t, run: run}
	}

	h := open()
	c.until(t, "Claude's account", func() bool { return claudeListed(t, h).SignedIn == "true" })
	first := fmt.Sprintf(`{"provider":%q,"model":%q,"cwd":%q,"title":"The blue lamp","text":"Reply with exactly these words: the blue lamp"}`, claudeListed(t, h).ID, haikuOf(t, h), c.folder)

	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(h.must("threads.start", first), &started); err != nil {
		t.Fatal(err)
	}
	thread := started.Thread.ID
	send := func(text string) {
		t.Helper()
		h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":%q}`, thread, text))
	}
	last := func() string {
		t.Helper()
		rows := claudeRows(t, h, thread)
		return rows[len(rows)-1].Text
	}
	if said := last(); !strings.Contains(said, "the blue lamp") {
		t.Fatalf("the first answer: %q", said)
	}
	send("Use Bash to run exactly this command: echo tool-ran > ran.txt && cat ran.txt")
	ran := false
	for _, row := range claudeRows(t, h, thread) {
		ran = ran || row.Kind == "tool" && row.Tool.Kind == "command"
	}
	if !ran {
		t.Fatalf("no command row: %+v", claudeRows(t, h, thread))
	}

	// T3 shows an answer paragraph by paragraph.
	send("Without any tool, write the numbers from 1 to 400, each as its own paragraph.")
	c.until(t, "the long answer streams", func() bool {
		rows := standsAt(t, h, thread).Rows
		return strings.HasPrefix(rows[len(rows)-1].Text, "1\n\n2\n\n3\n")
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	c.until(t, "the thread stops", func() bool { return standsAt(t, h, thread).Thread.Status == "idle" })
	if rows := standsAt(t, h, thread).Rows; strings.Contains(rows[len(rows)-1].Text, "399") {
		t.Fatal("Claude wrote it all: nothing was stopped")
	}
	send("Reply with exactly these words: after the stop")
	c.until(t, "the answer after the stop", func() bool {
		now := standsAt(t, h, thread)
		return now.Thread.Status == "idle" && strings.Contains(now.Rows[len(now.Rows)-1].Text, "after the stop")
	})

	before := len(standsAt(t, h, thread).Rows)
	h.run.Close()
	h = open()
	if now := standsAt(t, h, thread); len(now.Rows) != before {
		t.Fatalf("the chat after a restart: %d rows, had %d", len(now.Rows), before)
	}
	send("Which words did I ask you for in my first message? Reply with those words only.")
	c.until(t, "the answer after the restart", func() bool {
		now := standsAt(t, h, thread)
		return now.Thread.Status == "idle" && strings.Contains(strings.ToLower(now.Rows[len(now.Rows)-1].Text), "the blue lamp")
	})
}

// What providers.list says of the default Claude account, and every Claude account in its order.
type claudeListing struct {
	ID       string
	SignedIn string
	Folder   string
	Ready    bool
	Models   []string
	Accounts []claudeAccount
}

type claudeAccount struct{ ID, Name, Folder, Email, Plan, Message string }

func claudeListed(t *testing.T, h *engineHub) claudeListing {
	t.Helper()
	var list struct {
		Providers []struct {
			claudeAccount
			SignedIn *bool
			Ready    bool
			Models   []struct{ ID string }
		}
	}
	if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Providers) == 0 {
		t.Fatal("no Claude in providers.list")
	}
	first := list.Providers[0]
	found := claudeListing{ID: first.ID, Ready: first.Ready, Folder: first.Folder}
	if first.SignedIn != nil {
		found.SignedIn = fmt.Sprint(*first.SignedIn)
	}
	for _, model := range first.Models {
		found.Models = append(found.Models, model.ID)
	}
	for _, provider := range list.Providers {
		if strings.HasPrefix(provider.ID, "claude-code") {
			found.Accounts = append(found.Accounts, provider.claudeAccount)
		}
	}
	return found
}

func haikuOf(t *testing.T, h *engineHub) string {
	t.Helper()
	models := claudeListed(t, h).Models
	for _, model := range models {
		if strings.Contains(model, "haiku") {
			return model
		}
	}
	t.Fatalf("no Haiku among %v", models)
	return ""
}

// Claude cleans up its old chats: one it no longer has goes on in a new one, which is told what was said.
func TestAChatClaudeNoLongerHasGoesOn(t *testing.T) {
	t.Parallel()
	claude := t.TempDir()
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_CONFIG_DIR="+claude, "INTRA_SESSION_IDLE_MS=100")
	thread := startClaude(t, h, "The first question")
	claudeRows(t, h, thread)
	kept := func() []string {
		all, _ := filepath.Glob(filepath.Join(claude, "projects/work/*.jsonl"))
		return all
	}
	first := kept()
	if len(first) != 1 {
		t.Fatalf("Claude keeps %v", first)
	}
	// Let go of, it is taken up again from what Claude keeps.
	time.Sleep(2 * time.Second)
	if err := os.Remove(first[0]); err != nil {
		t.Fatal(err)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"And the second"}`, thread))
	claudeRows(t, h, thread)
	next := kept()
	if len(next) != 1 || next[0] == first[0] {
		t.Fatalf("Claude goes on in %v, after %v", next, first)
	}
	if text, _ := os.ReadFile(next[0]); !strings.Contains(string(text), "The first question") || !strings.Contains(string(text), "And the second") {
		t.Errorf("the new one was told %s", text)
	}
}
