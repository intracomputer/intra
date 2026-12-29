package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fork shows the chat up to its last finished reply, goes on alone, and outlives the chat it came from.
func TestAForkGoesOnFromTheLastReply(t *testing.T) {
	t.Parallel()
	claude := t.TempDir()
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_CONFIG_DIR="+claude)
	thread := startClaude(t, h, "The first question", `"title":"The first question"`)
	said := func(id string) string {
		t.Helper()
		followUntilIdle(t, h, id)
		var words []string
		for _, row := range claudeRowsNow(t, h, id) {
			if strings.HasSuffix(row.Kind, "_message") {
				words = append(words, row.Text)
			}
		}
		return strings.Join(words, " | ")
	}
	before := said(thread)
	fork := func() (made struct{ ID, Title, ParentID string }) {
		t.Helper()
		var out struct {
			Thread *struct{ ID, Title, ParentID string }
		}
		raw := h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"fork-1"}`, thread))
		if err := json.Unmarshal(raw, &out); err != nil || out.Thread == nil {
			t.Fatalf("threads.fork: %s (%v)", raw, err)
		}
		return *out.Thread
	}
	made := fork()
	if made.ID != "fork-1" || made.Title != "The first question" || made.ParentID != thread || fork() != made {
		t.Fatalf("the fork is %+v", made)
	}
	if got := said("fork-1"); got != before {
		t.Fatalf("the fork shows %q, the chat %q", got, before)
	}
	// Each reply took as long there as here: the rows are the chat's own (#1897).
	if theirs, ours := rowTimes(t, h, "fork-1"), rowTimes(t, h, thread); theirs != ours || !strings.Contains(ours, "Z") {
		t.Errorf("the fork's rows are of\n%s\nthe chat's of\n%s", theirs, ours)
	}
	h.must("threads.send", `{"threadId":"fork-1","text":"And the second"}`)
	after := said("fork-1")
	if !strings.HasPrefix(after, before+" | And the second | ") || strings.Count(after, " | ") != 3 {
		t.Fatalf("the fork went on as %q", after)
	}
	// Claude goes on in a session of its own that holds what was said before.
	sessions, _ := filepath.Glob(filepath.Join(claude, "projects/work/*.jsonl"))
	holds := 0
	for _, session := range sessions {
		if text, _ := os.ReadFile(session); strings.Contains(string(text), "The first question") && strings.Contains(string(text), "And the second") {
			holds++
		}
	}
	if len(sessions) != 2 || holds != 1 {
		t.Errorf("of %d Claude sessions %d hold the whole fork", len(sessions), holds)
	}
	if got := said(thread); got != before {
		t.Errorf("the chat it came from is now %q", got)
	}
	h.must("threads.delete", fmt.Sprintf(`{"threadId":%q}`, thread))
	if got := said("fork-1"); got != after {
		t.Errorf("without the chat it came from the fork shows %q", got)
	}
}

func TestAChatWithNoFinishedReplyCannotBeForked(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript")
	thread := startClaude(t, h, "")
	if _, said := h.mustErr("threads.fork", fmt.Sprintf(`{"threadId":%q}`, thread)); said != "This chat has no finished reply to fork from yet." {
		t.Errorf("threads.fork: %q", said)
	}
}

// A fork that goes on somewhere its conversation isn't is told it: with another provider, and with
// another account of the same one.
func TestAForkThatMovesIsToldTheConversation(t *testing.T) {
	t.Parallel()
	fork := func(t *testing.T, h *engineHub, provider string) {
		t.Helper()
		thread := startClaude(t, h, "The first question")
		followUntilIdle(t, h, thread)
		h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"fork-1"}`, thread))
		h.must("threads.send", fmt.Sprintf(`{"threadId":"fork-1","text":"And the second","provider":%q}`, provider))
		followUntilIdle(t, h, "fork-1")
		if now := standsAt(t, h, "fork-1").Thread; now.Provider != provider || now.Status == "failed" {
			t.Fatalf("the fork stands at %+v", now)
		}
		rows := claudeRowsNow(t, h, "fork-1")
		if last := rows[len(rows)-1]; last.Kind != "assistant_message" || last.Text == "" {
			t.Fatalf("the fork's last row is %+v", last)
		}
	}
	const answer = "first fixture turn complete"
	t.Run("another provider", func(t *testing.T) {
		t.Parallel()
		test, _ := filepath.Abs("../plugins/agents/test")
		log := filepath.Join(t.TempDir(), "codex.log")
		h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "INTRA_CODEX_BINARY="+filepath.Join(test, "codex.py"), "CODEX_RECORDING="+recordingOf(t, "t3code/simple/codex_transcript"), "CODEX_FAKE_LOG="+log)
		codexHub{h, log}.settled(t)
		fork(t, h, "codex")
		told := strings.Join(codexHub{h, log}.sent("thread/inject_items"), "\n")
		if !strings.Contains(told, "The first question") || !strings.Contains(told, answer) {
			t.Errorf("Codex was told %q", told)
		}
	})
	t.Run("another account", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		writeTree(t, home, map[string]string{
			".claude.json": `{"email":"me@home.test"}`, ".claude-work/.claude.json": `{"email":"me@work.test"}`,
		})
		h := openAccountsHub(t, home, t.TempDir())
		until(t, "both accounts", func() bool {
			all := claudeListed(t, h).Accounts
			return len(all) == 2 && all[1].Email != ""
		})
		fork(t, h, claudeListed(t, h).Accounts[1].ID)
		sessions, _ := filepath.Glob(filepath.Join(home, ".claude-work/projects/work/*.jsonl"))
		if len(sessions) != 1 {
			t.Fatalf("the other account has %d sessions", len(sessions))
		}
		told, _ := os.ReadFile(sessions[0])
		for _, said := range []string{"The first question", answer, "And the second"} {
			if !strings.Contains(string(told), said) {
				t.Errorf("the other account was not told %q", said)
			}
		}
	})
}

// OpenCode copies the chat itself, up to the reply it was forked at, though the chat went on since.
func TestOpenCodeCopiesAFork(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "opencode.log")
	h := openCodeHub{startEngineHubEnv(t, map[string][]string{"agents": openCodeEnv(log)}), log}
	thread := h.start(t, "The first message")
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"fork-1"}`, thread))
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Only in the chat"}`, thread))
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.send", `{"threadId":"fork-1","text":"Only in the fork"}`)
	followUntilIdle(t, h.engineHub, "fork-1")
	if now := standsAt(t, h.engineHub, "fork-1").Thread.Status; now != "idle" {
		t.Fatalf("the fork is %s after its message", now)
	}
	raw, _ := os.ReadFile(log)
	if copied := `"holds": ["The first message"]`; strings.Count(string(raw), `"forked": `) != 1 || !strings.Contains(string(raw), copied) {
		t.Errorf("OpenCode was not asked for one copy that ends at the first reply:\n%s", strings.Join(h.asked(t, "/fork"), "\n"))
	}
	prompts := h.asked(t, "/prompt")
	if last := prompts[len(prompts)-1]; len(prompts) != 3 || !strings.Contains(last, `"Only in the fork"`) {
		t.Errorf("the fork's own prompt is not only its message: %s", last)
	}
}

// replyIDs is the id of each reply of a chat, in order: the runId of the person's messages.
func replyIDs(t *testing.T, h *engineHub, chat string) (ids []string) {
	t.Helper()
	var now struct {
		Rows []struct{ Kind, RunID string }
	}
	if err := json.Unmarshal([]byte(rowsOf(h, chat)), &now); err != nil {
		t.Fatal(err)
	}
	for _, row := range now.Rows {
		if row.Kind == "user_message" {
			ids = append(ids, row.RunID)
		}
	}
	return ids
}

// Any reply that ended can be forked from, a failed one and a stopped one too: the fork holds the chat
// up to it, nothing said later, and its first message is told it.
func TestAForkFromAReplyThatFailedOrWasStopped(t *testing.T) {
	t.Parallel()
	for name, ends := range map[string]string{"failed": "/error it broke", "stopped": "/wait"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startEngineHub(t)
			chat := mockChat(t, h, "/say first")
			followUntilIdle(t, h, chat)
			say := func(id, text string) {
				t.Helper()
				h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":%q}`, id, text))
			}
			say(chat, ends)
			second := fmt.Sprintf(`{"threadId":%q,"id":"fork-1","runId":%%q}`, chat)
			if name == "stopped" {
				until(t, "the reply works", func() bool { return strings.Contains(rowsOf(h, chat), "Waiting.") })
				if _, said := h.mustErr("threads.fork", fmt.Sprintf(second, replyIDs(t, h, chat)[1])); !strings.Contains(said, "not finished") {
					t.Errorf("a running reply: %q", said)
				}
				h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, chat))
			}
			until(t, "the reply ended", func() bool { return standsAt(t, h, chat).Thread.Status != "running" })
			say(chat, "/say last")
			until(t, "the chat goes on", func() bool { return strings.Contains(rowsOf(h, chat), `"last"`) })
			followUntilIdle(t, h, chat)
			ids := replyIDs(t, h, chat)
			if len(ids) != 3 {
				t.Fatalf("the chat has the replies %q", ids)
			}
			if _, said := h.mustErr("threads.fork", fmt.Sprintf(second, "nothing")); !strings.Contains(said, "no reply nothing") {
				t.Errorf("an unknown reply: %q", said)
			}
			h.must("threads.fork", fmt.Sprintf(second, ids[1]))
			shown := rowsOf(h, "fork-1")
			if got := replyIDs(t, h, "fork-1"); strings.Join(got, " ") != strings.Join(ids[:2], " ") || strings.Contains(shown, `"last"`) {
				t.Fatalf("the fork shows the replies %q of %q: %s", got, ids, shown)
			}
			say("fork-1", "Go on")
			until(t, "the fork answers", func() bool { return strings.Contains(rowsOf(h, "fork-1"), heard) })
			followUntilIdle(t, h, "fork-1")
			if told := woken(h, "fork-1"); !strings.Contains(told, "first") || !strings.Contains(told, "Go on") || strings.Contains(told, "last") {
				t.Errorf("the fork's agent was told %q", told)
			}
		})
	}
}

// A fork from a reply is an ordinary chat, and one of the whole chat stands beside it. The hub still knows after a restart.
func TestAForkSaysWhatKindItIs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	h := startEngineHubAt(t, root, nil)
	chat := mockChat(t, h, "/say first")
	followUntilIdle(t, h, chat)
	h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"reply","runId":%q}`, chat, replyIDs(t, h, chat)[0]))
	h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"beside"}`, chat))
	kinds := func() map[string][2]string {
		var out struct {
			Threads []struct{ ID, ParentID, ChildKind string }
		}
		if err := json.Unmarshal(h.must("threads.list", `{}`), &out); err != nil {
			t.Fatal(err)
		}
		all := map[string][2]string{}
		for _, one := range out.Threads {
			all[one.ID] = [2]string{one.ParentID, one.ChildKind}
		}
		return all
	}
	for _, when := range []string{"at first", "after a restart"} {
		if got := kinds(); got["reply"] != [2]string{chat, "fork"} || got["beside"] != [2]string{chat, ""} {
			t.Fatalf("%s the forks are %v", when, got)
		}
		if when == "at first" {
			h.run.Close()
			h = startEngineHubAt(t, root, nil)
		}
	}
}

// A command of OpenCode's own has no message id we are told; a fork that ends before one is still copied.
func TestOpenCodeCopiesAForkThatEndsBeforeACommand(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "The first message")
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"fork-1"}`, thread))
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/review the diff"}`, thread))
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.send", `{"threadId":"fork-1","text":"Only in the fork"}`)
	followUntilIdle(t, h.engineHub, "fork-1")
	raw, _ := os.ReadFile(h.log)
	if copied := `"holds": ["The first message"]`; strings.Count(string(raw), copied) != 1 {
		t.Errorf("OpenCode was not asked for a copy that ends before the command: %s", strings.Join(h.asked(t, "/fork"), "\n"))
	}
	if prompts := h.asked(t, "/prompt"); !strings.Contains(prompts[len(prompts)-1], `"text": "Only in the fork"`) {
		t.Errorf("the fork was told more than its message: %s", prompts[len(prompts)-1])
	}
}

// rowTimes is when each row of a chat began and last changed, which is what its duration is drawn from.
func rowTimes(t *testing.T, h *engineHub, thread string) string {
	t.Helper()
	var follow struct {
		Rows []struct{ Kind, CreatedAt, UpdatedAt string }
	}
	out := h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))
	if err := json.Unmarshal(out, &follow); err != nil {
		t.Fatalf("threads.follow: %s (%v)", out, err)
	}
	var times []string
	for _, row := range follow.Rows {
		times = append(times, row.Kind+" "+row.CreatedAt+" "+row.UpdatedAt)
	}
	return strings.Join(times, "\n")
}
