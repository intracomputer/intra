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

type askRow struct {
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	Text    string `json:"text"`
	Request *struct {
		RequestID string `json:"requestId"`
		Kind      string `json:"kind"`
		Command   string `json:"command"`
		Path      string `json:"path"`
		Decision  string `json:"decision"`
		Questions []struct {
			ID string `json:"id"`
		} `json:"questions"`
	} `json:"request"`
}

type threadStands struct {
	Thread struct {
		Status         string `json:"status"`
		PendingRequest string `json:"pendingRequest"`
		Cwd            string `json:"cwd"`
		Model          string `json:"model"`
		Provider       string `json:"provider"`
	} `json:"thread"`
	Rows []askRow `json:"rows"`
}

func standsAt(t *testing.T, h *engineHub, thread string) threadStands {
	t.Helper()
	var now threadStands
	raw := h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))
	if err := json.Unmarshal(raw, &now); err != nil {
		t.Fatalf("threads.follow: %s (%v)", raw, err)
	}
	return now
}

// asked waits for the thread to ask the person something and answers that row.
func asked(t *testing.T, h *engineHub, thread string) askRow {
	t.Helper()
	var row askRow
	var now threadStands
	defer func() {
		if t.Failed() {
			t.Logf("the thread: %+v", now)
		}
	}()
	until(t, "the thread asks", func() bool {
		now = standsAt(t, h, thread)
		for _, r := range now.Rows {
			if r.Request != nil && r.Request.Decision == "" {
				row = r
				return now.Thread.Status == "waiting"
			}
		}
		return false
	})
	return row
}

func answer(t *testing.T, h *engineHub, thread, request, more string) bool {
	t.Helper()
	var res struct {
		Answered bool `json:"answered"`
	}
	raw := h.must("threads.answer", fmt.Sprintf(`{"threadId":%q,"requestId":%q,%s}`, thread, request, more))
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("threads.answer: %s (%v)", raw, err)
	}
	return res.Answered
}

// An agent's question is the person's to answer: no plug-in's program says yes for them.
func TestNoPluginAnswersAnAgent(t *testing.T) {
	t.Parallel()
	h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript", "CLAUDE_ASKS="+filepath.Join(t.TempDir(), "told"))
	thread := startClaude(t, h, "run it", `"permission":"ask"`)
	row := asked(t, h, thread)
	if err := h.run.book.Declare(Manifest{Plugin: "other", Sets: []string{"threads"}, Permissions: []string{"threads.read", "threads.write"}}); err != nil {
		t.Fatal(err)
	}
	if err := h.run.book.Grant("other", "threads.write"); err != nil {
		t.Fatal(err)
	}
	token, err := h.run.book.Issue("other")
	if err != nil {
		t.Fatal(err)
	}
	if _, refused := contractCaller(t, h.run)(token, "threads.answer", fmt.Sprintf(`{"threadId":%q,"requestId":%q,"decision":"accept"}`, thread, row.Request.RequestID)); refused == nil || refused.Code != -32003 || !strings.Contains(refused.Message, "a plug-in may not") {
		t.Fatalf("a plug-in's yes: %+v", refused)
	}
	if still := asked(t, h, thread); still.Request.RequestID != row.Request.RequestID {
		t.Errorf("another question is open: %+v", still)
	}
	if !answer(t, h, thread, row.Request.RequestID, `"decision":"accept"`) {
		t.Error("the person's own yes was not taken")
	}
}

// Claude asks before it runs a command: the turn waits, the card shows the command, and the CLI is
// told exactly what the person decided.
func TestClaudeAsksBeforeItRunsACommand(t *testing.T) {
	t.Parallel()
	for decision, told := range map[string]string{"accept": "allow", "decline": "deny"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "told")
			h := startClaudeHub(t, "t3code/command_output_streaming/claude_transcript", "CLAUDE_ASKS="+file)
			thread := startClaude(t, h, "run it", `"permission":"ask"`)
			row := asked(t, h, thread)
			if row.Request.Kind != "approval" || !strings.HasPrefix(row.Request.Command, "for i in 1 2 3 4") {
				t.Fatalf("the card: %+v", *row.Request)
			}
			if !answer(t, h, thread, row.Request.RequestID, fmt.Sprintf(`"decision":%q`, decision)) {
				t.Fatal("the first answer was not taken")
			}
			followUntilIdle(t, h, thread)
			if got, _ := os.ReadFile(file); strings.TrimSpace(string(got)) != told {
				t.Fatalf("the CLI was told %q, want %s", got, told)
			}
			for _, r := range standsAt(t, h, thread).Rows {
				if r.Request != nil && r.Request.Decision != decision {
					t.Fatalf("the settled card says %q", r.Request.Decision)
				}
			}
			if answer(t, h, thread, row.Request.RequestID, `"decision":"accept"`) {
				t.Fatal("a second answer was taken")
			}
		})
	}
}

// The person's Stop reaches Claude in the middle of a reply, and the thread takes the next message.
func TestThePersonStopsClaude(t *testing.T) {
	t.Parallel()
	pid := filepath.Join(t.TempDir(), "pid")
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_HANGS="+pid)
	thread := startClaude(t, h, "go")
	// In the chat, not only in the CLI: the program hears that the turn began a moment after the CLI has the message.
	until(t, "Claude's first words", func() bool { return strings.Contains(fmt.Sprint(claudeRowsNow(t, h, thread)), "On it") })
	if raw := string(h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))); raw != `{"stopped":true}` {
		t.Fatalf("threads.stop: %s", raw)
	}
	until(t, "the thread leaves running", func() bool { return standsAt(t, h, thread).Thread.Status != "running" })
	if now := standsAt(t, h, thread); now.Thread.Status != "idle" {
		t.Fatalf("a stopped thread: %+v", now)
	}
	rows := claudeRowsNow(t, h, thread)
	if last := rows[len(rows)-1]; last.Kind != "interrupted" || last.Text != "Stopped by user" {
		t.Fatalf("the chat does not say it was stopped: %+v", rows)
	}
	_ = os.Remove(pid)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"again"}`, thread))
	until(t, "Claude takes the next message", func() bool { _, err := os.Stat(pid); return err == nil })
}

// A question waits for the person and goes on with what they picked.
func TestAQuestionGoesOnWithTheAnswer(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	thread := h.thread(t.TempDir())
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/question"}`, thread))
	row := asked(t, h, thread)
	if row.Request.Kind != "question" || len(row.Request.Questions) != 1 {
		t.Fatalf("the card: %+v", *row.Request)
	}
	answer(t, h, thread, row.Request.RequestID, fmt.Sprintf(`"answers":{%q:["Blue"]}`, row.Request.Questions[0].ID))
	followUntilIdle(t, h, thread)
	rows := standsAt(t, h, thread).Rows
	if last := rows[len(rows)-1]; last.Text != "You chose Blue." {
		t.Fatalf("the reply: %+v", last)
	}
}

// What only the person can do is asked at once and holds nothing: the turn ends, the card stays, also over a restart, and
// the answer wakes the chat. No other agent answers it.
func TestAnAgentAsksThePersonAndGoesOn(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins, root := pluginsFolder(t, repo), t.TempDir()
	start := func() *engineHub {
		run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: plugins, Log: lineLog{t}})
		if err != nil {
			t.Fatal(err)
		}
		return &engineHub{t: t, run: run}
	}
	h := start()
	chat, skips, films := mockChat(t, h, "hello"), mockChat(t, h, "hello"), mockChat(t, h, "hello")
	followUntilIdle(t, h, chat)
	followUntilIdle(t, h, skips)
	followUntilIdle(t, h, films)
	const signIn = `{"question":"Sign in to Harbour with your passkey","context":"The release waits on it.","tab":"7"}`
	var ask struct{ RequestID, Next string }
	b := bossOf(t, h, chat)
	if raw := b.tool("ask_person", signIn); json.Unmarshal(toolAnswer(t, raw), &ask) != nil || ask.RequestID == "" || !strings.Contains(ask.Next, "Go on") {
		t.Fatalf("ask_person: %s", raw)
	}
	const unseen = `{"question":"Which one?","context":"It is how the window looks.","options":[{"label":"A"},{"label":"B"}]}`
	if raw := b.tool("ask_person", unseen); !strings.Contains(raw, "Not asked") {
		t.Errorf("a question with nothing to look at was asked: %s", raw)
	}
	// A card plays a film, and would show only the first frame of a GIF that moves.
	gif := filepath.Join(t.TempDir(), "two.gif")
	frame := "\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02\x44\x01\x00"
	film := filepath.Join(t.TempDir(), "film.mp4")
	for path, bytes := range map[string]string{gif: "GIF89a\x01\x00\x01\x00\x00\x00\x00" + frame + frame + "\x3b", film: "\x00\x00\x00\x18ftypisom"} {
		if err := os.WriteFile(path, []byte(bytes), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if raw := b.tool("ask_person", fmt.Sprintf(`{"question":"Good to post?","context":"It goes out today.","pictures":[{"path":%q}]}`, gif)); !strings.Contains(raw, ".mp4") {
		t.Errorf("a GIF that moves was not led to an .mp4: %s", raw)
	}
	toolAnswer(t, bossOf(t, h, films).tool("ask_person", fmt.Sprintf(`{"question":"Good to post?","context":"It goes out today.","pictures":[{"path":%q}]}`, film)))
	// What is wrong is told: some answers have a picture, one does not.
	some := fmt.Sprintf(`{"question":"Which one?","context":"It is how the window moves.","options":[{"label":"A","picture":%q},{"label":"B","picture":%q},{"label":"Neither"}]}`, film, film)
	if raw := b.tool("ask_person", some); !strings.Contains(raw, "1 of 3 answers has no") {
		t.Errorf("the answer without a picture was not told: %s", raw)
	}
	contains(t, "the same ask again", toolAnswer(t, b.tool("ask_person", signIn)), ask.RequestID)
	if raw := b.tool("threads_answer", fmt.Sprintf(`{"threadId":%q,"requestId":%q,"answers":{"answer":["Done"]}}`, chat, ask.RequestID)); !strings.Contains(raw, "Only the person") {
		t.Errorf("an agent answered for the person: %s", raw)
	}
	bossOf(t, h, skips).tool("ask_person", `{"question":"Delete the old build?","context":"It can't be brought back.","options":[{"label":"Yes"},{"label":"No"}],"nothingToSee":true}`)
	h.run.Close()

	h = start()
	t.Cleanup(h.run.Close)
	open := func(chat string) string {
		t.Helper()
		now := standsAt(t, h, chat)
		last := now.Rows[len(now.Rows)-1]
		if now.Thread.PendingRequest != "input" || last.Request == nil || last.Status != "waiting" {
			t.Fatalf("no card after a restart: %+v", now)
		}
		return last.Request.RequestID
	}
	if id := open(chat); id != ask.RequestID {
		t.Fatalf("another card after a restart: %s and %s", ask.RequestID, id)
	}
	contains(t, "the card's tab", json.RawMessage(rowsOf(h, chat)), `"tab":"7"`)
	// Asked before another reply, it stands above the page: the chat still brings it, and the list still says so.
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"go on"}`, chat))
	until(t, "the question above the page", func() bool {
		page := h.must("threads.follow", fmt.Sprintf(`{"threadId":%q,"limit":1}`, chat))
		var now struct {
			Thread struct {
				Status, PendingRequest string
				Asks                   []struct{ Request struct{ RequestID string } }
			}
			Rows []struct{ Kind string }
		}
		if err := json.Unmarshal(page, &now); err != nil {
			t.Fatal(err)
		}
		return now.Thread.Status == "idle" && now.Thread.PendingRequest == "input" && len(now.Rows) == 1 && now.Rows[0].Kind != "request" &&
			len(now.Thread.Asks) == 1 && now.Thread.Asks[0].Request.RequestID == ask.RequestID
	})
	answer(t, h, chat, ask.RequestID, `"answers":{"answer":["Done"]}`)
	until(t, "the chat to go on", func() bool { return strings.Contains(woken(h, chat), "Sign in to Harbour with your passkey") })
	contains(t, "what it was told", json.RawMessage(rowsOf(h, chat)), "Done")
	h.must("threads.answer", fmt.Sprintf(`{"threadId":%q,"requestId":%q}`, skips, open(skips)))
	until(t, "the chat to hear of the skip", func() bool { return strings.Contains(woken(h, skips), "Skipped") })
}
