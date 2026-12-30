package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// codexHub serves Codex on a stand-in for its CLI that replays what T3 Code recorded, so a turn takes
// the whole path (hub, Agents, T3's adapter, an app-server process) and no account.
type codexHub struct {
	*engineHub
	log string
}

func startCodexHub(t *testing.T, recording string, env ...string) codexHub {
	t.Helper()
	test, _ := filepath.Abs("../plugins/agents/test")
	log := filepath.Join(t.TempDir(), "codex.log")
	return codexHub{startEngineHubEnv(t, map[string][]string{"agents": append([]string{
		"INTRA_AGENTS_MOCK=",
		"INTRA_CLAUDE_BINARY=/nonexistent/claude",
		"INTRA_CLAUDE_MANIFEST_URL=",
		"INTRA_CODEX_BINARY=" + filepath.Join(test, "codex.py"),
		"CODEX_RECORDING=" + recordingOf(t, recording),
		"CODEX_FAKE_LOG=" + log,
		"CODEX_HOME=" + t.TempDir(),
	}, env...)}), log}
}

type codexListed struct {
	ID        string
	Installed bool
	Ready     bool
	Message   string
	Version   string
	Email     string
	Plan      string
	Models    []struct {
		ID, Name string
		Levels   []string
		Fast     bool
	}
}

func (h codexHub) settled(t *testing.T) codexListed {
	t.Helper()
	var found codexListed
	until(t, "Codex is looked at", func() bool {
		var list struct{ Providers []codexListed }
		if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
			t.Fatal(err)
		}
		for _, provider := range list.Providers {
			if provider.ID == "codex" {
				found = provider
			}
		}
		return found.Ready || found.Message != ""
	})
	return found
}

func (h codexHub) start(t *testing.T, said string, more ...string) string {
	t.Helper()
	h.settled(t)
	var started struct {
		Thread struct{ ID string } `json:"thread"`
	}
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"codex","cwd":%q,"text":%q%s}`, t.TempDir(), said, strings.Join(append([]string{""}, more...), ",")))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return started.Thread.ID
}

// What the app sent the CLI of one method, or in answer to it when `method` is empty.
func (h codexHub) sent(method string) []string {
	data, _ := os.ReadFile(h.log)
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct {
			Method string
			Result json.RawMessage
		}
		if json.Unmarshal([]byte(line), &entry) != nil {
			continue
		}
		if (method != "" && entry.Method == method) || (method == "" && entry.Result != nil) {
			lines = append(lines, line)
		}
	}
	return lines
}

func (h codexHub) processes() []int {
	data, _ := os.ReadFile(h.log)
	var pids []int
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct{ Started int }
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Started > 0 {
			pids = append(pids, entry.Started)
		}
	}
	return pids
}

func TestCodexOffersItsModelsAndPlan(t *testing.T) {
	t.Parallel()
	found := startCodexHub(t, "t3code/simple/codex_transcript").settled(t)
	if !found.Ready || found.Email != "person@example.com" || found.Plan != "ChatGPT Plus" || len(found.Models) != 2 {
		t.Fatalf("Codex: %+v", found)
	}
	if first := found.Models[0]; first.ID != "gpt-6-sol" || first.Name != "GPT-6 Sol" || strings.Join(first.Levels, " ") != "low medium high" || !first.Fast {
		t.Fatalf("the default: %+v", first)
	}
}

// Codex lists models from before, or of a catalogue of the person's own, that their plan has not: none of those is
// the default, which would fail at its first message.
func TestCodexsDefaultIsAModelThePlanHas(t *testing.T) {
	t.Parallel()
	for catalog, want := range map[string]string{"asked": "gpt-6-luna", "own": "gpt-6-luna gpt-6.3-astra"} {
		t.Run(catalog, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			writeTree(t, home, map[string]string{"models_cache.json": `{"fetched_at":"2026-12-01T10:00:00.5Z","models":[{"slug":"gpt-6-luna"}]}`})
			var listed []string
			for _, model := range startCodexHub(t, "t3code/simple/codex_transcript", "CODEX_FAKE_CATALOG="+catalog, "CODEX_HOME="+home).settled(t).Models {
				listed = append(listed, model.ID)
			}
			if got := strings.Join(listed, " "); got != want {
				t.Errorf("Codex offers %q, want %q", got, want)
			}
		})
	}
}

func TestCodexSaysHowToFixWhatKeepsItFromRunning(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct{ env, says string }{
		"missing":    {"INTRA_CODEX_BINARY=/nonexistent/codex", "isn't installed"},
		"signed out": {"CODEX_FAKE_SIGNED_OUT=1", "isn't signed in"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startCodexHub(t, "t3code/simple/codex_transcript", one.env)
			found := h.settled(t)
			if found.Ready || len(found.Models) != 0 || !strings.Contains(found.Message, one.says) {
				t.Fatalf("Codex: %+v", found)
			}
			_, why := h.mustErr("threads.start", fmt.Sprintf(`{"provider":"codex","cwd":%q,"text":"go"}`, t.TempDir()))
			if !strings.Contains(why, one.says) && !strings.Contains(why, "lists no model") {
				t.Fatalf("threads.start: %s", why)
			}
		})
	}
}

func TestCodexAnswersWithTheModelAndLevelPicked(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/simple/codex_transcript")
	rows := claudeRows(t, h.engineHub, h.start(t, "say it", `"model":"gpt-5.5"`, `"reasoning":"high"`, `"fast":true`))
	if got := kindsOf(rows); got != "user_message assistant_message" || rows[1].Text != "fixture simple ok" {
		t.Fatalf("rows: %+v", rows)
	}
	turn := strings.Join(h.sent("turn/start"), "\n")
	for _, want := range []string{`"model":"gpt-5.5"`, `"effort":"high"`, `"serviceTier":"fast"`} {
		if !strings.Contains(turn, want) {
			t.Fatalf("turn/start lacks %s: %s", want, turn)
		}
	}
}

func TestCodexThinksRunsACommandAndAnswers(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/command_output_streaming/codex_transcript")
	rows := claudeRows(t, h.engineHub, h.start(t, "run it"))
	if got := kindsOf(rows); got != "user_message assistant_message tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if tool := rows[2]; tool.Tool.Kind != "command" || !strings.Contains(tool.Tool.Detail, "for i in 1 2 3 4") || !strings.Contains(tool.Text, "stream line 4") {
		t.Fatalf("command: %+v", tool)
	}
	if rows[3].Text != "command output fixture complete" {
		t.Fatalf("answer: %+v", rows[3])
	}
}

// codex_edit is T3's recording of one new file with every other kind of change written in.
func TestCodexChangesFiles(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "codex_edit")
	rows := claudeRows(t, h.engineHub, h.start(t, "keep a margin"))
	var told []string
	for _, row := range rows {
		for _, file := range row.Tool.Diff {
			_, hunk, _ := strings.Cut(file.Patch, "\n")
			told = append(told, strings.TrimPrefix(file.Path, "/work/harbour/")+"|"+strings.TrimPrefix(file.OldPath, "/work/harbour/")+"|"+hunk)
		}
	}
	want := []string{
		"src/tides.ts|| export function wait(depth: number, draught: number) {\n-  if (depth > draught) return 0\n-  return knots(draught - depth) * 60\n+  const short = draught - depth + MARGIN\n+  if (short <= 0) return 0\n+  return knots(short) * 60\n }",
		"src/margin.ts||+/** Water kept under the keel, in metres. */\n+export const MARGIN = 0.5\n\\ No newline at end of file",
		"src/old-tides.ts||-export const tides = [4, 10, 16, 22]",
		"src/units.ts|src/knots.ts|-export const knots = (n: number) => n * 1.8\n+export const knots = (n: number) => n * 1.852",
		"docs/notes.md|notes.md|",
	}
	if !slices.Equal(told, want) {
		t.Fatalf("the files: %q", told)
	}
}

// Only Intra's own tools say in the chat what they did; this server's answer tries to.
// No recording of T3's calls an MCP tool: codex_mcp is the simple turn with one written in.
func TestCodexCallsAnMCPTool(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "codex_mcp")
	rows := claudeRows(t, h.engineHub, h.start(t, "look it up"))
	if got := kindsOf(rows); got != "user_message tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if call := rows[1]; call.Tool.Name != "lookup" || strings.Contains(call.Title, "Read") {
		t.Fatalf("a tool of another server names its own row: %+v", call)
	}
}

// A picture Codex makes is a row that shows its file, and the answer has it too. Its bytes reach nobody.
func TestCodexMakesAPicture(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "codex_pictures")
	thread := h.start(t, "draw a tree")
	followUntilIdle(t, h.engineHub, thread)
	rows := claudeRowsNow(t, h.engineHub, thread)
	var made []string
	for _, row := range rows {
		if row.Kind == "tool" {
			made = append(made, row.Title+" "+row.Status+" "+row.Text)
		}
	}
	picture, _ := filepath.Abs("../plugins/agents/test/recordings/pictures/a.png")
	shown := "![](<" + picture + ">)"
	want := []string{"Generate image completed " + shown, "Generate image completed " + shown}
	if len(made) != 5 || made[0] != want[0] || made[1] != want[1] || !strings.HasPrefix(made[2], "Generate image failed") || !strings.HasPrefix(made[3], "Generate image failed") {
		t.Fatalf("rows: %q", made)
	}
	answers := 0
	for _, row := range rows {
		if row.Kind == "assistant_message" {
			answers++
			if row.Text != "fixture simple ok\n\n"+shown {
				t.Fatalf("the answer: %q", row.Text)
			}
		}
	}
	if whole := string(h.must("threads.read", fmt.Sprintf(`{"thread":%q}`, thread))); answers != 1 || strings.Contains(whole, "aW1hZ2UtYnl0ZXM") {
		t.Fatalf("%d answers, or the picture's own bytes in %s", answers, whole)
	}
}

// A file Codex names that is an SVG, no picture, or not there is not shown: its row says so, and the answer is without it.
func TestCodexsPictureThatCannotBeShown(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile(recordingOf(t, "codex_pictures"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	page := `<svg xmlns="http://www.w3.org/2000/svg"/>`
	writeTree(t, dir, map[string]string{"page.svg": page, "named.png": page})
	text := string(recorded)
	for _, swap := range [][2]string{{`"<pictures>/a.png"`, "page.svg"}, {`"<pictures>/a.png"`, "named.png"}, {`"savedPath":null`, "gone.png"}} {
		to := fmt.Sprintf("%q", filepath.Join(dir, swap[1]))
		if strings.HasSuffix(swap[0], "null") {
			to = `"savedPath":` + to
		}
		if !strings.Contains(text, swap[0]) {
			t.Fatalf("the recording has no %s", swap[0])
		}
		text = strings.Replace(text, swap[0], to, 1)
	}
	recording := filepath.Join(dir, "unshown.ndjson")
	if err := os.WriteFile(recording, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	h := startCodexHub(t, "codex_pictures", "CODEX_RECORDING="+recording)
	thread := h.start(t, "draw a tree")
	followUntilIdle(t, h.engineHub, thread)
	unshown := 0
	for _, row := range claudeRowsNow(t, h.engineHub, thread) {
		if row.Kind == "tool" && row.Status == "completed" && row.Text == "The picture could not be shown." {
			unshown++
		}
		if strings.Contains(row.Text, "![") || row.Kind == "assistant_message" && row.Text != "fixture simple ok" {
			t.Errorf("a row shows it: %+v", row)
		}
	}
	if whole := string(h.must("threads.read", fmt.Sprintf(`{"thread":%q}`, thread))); unshown != 3 || strings.Contains(whole, dir+"/") {
		t.Fatalf("%d rows say so, in %s", unshown, whole)
	}
}

func TestCodexAsksBeforeItRunsACommand(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct{ recording, decision string }{
		"command": {"t3code/tool_call_read_only_on_request/codex_transcript", "accept"},
		"denied":  {"t3code/tool_call_read_only_on_request/codex_transcript", "decline"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startCodexHub(t, one.recording)
			thread := h.start(t, "write it", `"permission":"ask"`)
			row := asked(t, h.engineHub, thread)
			if row.Request.Kind != "approval" {
				t.Fatalf("the card: %+v", *row.Request)
			}
			answer(t, h.engineHub, thread, row.Request.RequestID, fmt.Sprintf(`"decision":%q`, one.decision))
			followUntilIdle(t, h.engineHub, thread)
			if told := strings.Join(h.sent(""), "\n"); !strings.Contains(told, fmt.Sprintf(`"decision":%q`, one.decision)) {
				t.Fatalf("Codex was told %s", told)
			}
			rows := claudeRowsNow(t, h.engineHub, thread)
			if kinds := kindsOf(rows); !strings.Contains(kinds, "reasoning") || !strings.Contains(kinds, "tool") {
				t.Fatalf("rows: %+v", rows)
			}
		})
	}
}

func TestCodexsQuestionGoesOnWithTheAnswer(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/plan_questions/codex_transcript")
	thread := h.start(t, "ask me", `"permission":"plan"`)
	row := asked(t, h.engineHub, thread)
	if len(row.Request.Questions) != 1 {
		t.Fatalf("the card: %+v", *row.Request)
	}
	answer(t, h.engineHub, thread, row.Request.RequestID, fmt.Sprintf(`"answers":{%q:["Strict schemas (Recommended)"]}`, row.Request.Questions[0].ID))
	followUntilIdle(t, h.engineHub, thread)
	if told := strings.Join(h.sent(""), "\n"); !strings.Contains(told, `"schema_preference"`) || !strings.Contains(told, "Strict schemas (Recommended)") {
		t.Fatalf("Codex was told %s", told)
	}
}

func TestARecordedCodexStop(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedCodex(t, "interrupt", "Write a 2000-word essay on the history of lighthouses. Use no tools.")
	c.until(t, "Codex answers", func() bool {
		now := standsAt(t, h.engineHub, thread)
		return now.Thread.Status == "running" && (len(now.Rows) > 1 || len(h.sent("turn/start")) == 1)
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	c.until(t, "the thread stops", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "idle" })
	if !c.real {
		until(t, "Codex is told to stop", func() bool { return len(h.sent("turn/interrupt")) == 1 })
	}
}

// A file goes along with it.
func TestAMessageSteersCodex(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/message_steering/codex_transcript")
	thread := h.start(t, "start")
	until(t, "Codex answers", func() bool {
		return len(h.sent("turn/start")) == 1 && standsAt(t, h.engineHub, thread).Thread.Status == "running"
	})
	answer := h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"Actually, the other one","attachments":[{"name":"dot.png","type":"image/png","data":"iVBORw0KGgo="}]}`, thread))
	followUntilIdle(t, h.engineHub, thread)
	rows := claudeRowsNow(t, h.engineHub, thread)
	if len(h.sent("turn/steer")) != 1 || !strings.Contains(fmt.Sprint(h.sent("turn/steer")), "dot.png") || rows[len(rows)-1].Text != "steering fixture observed" {
		t.Fatalf("steers: %v rows: %+v", h.sent("turn/steer"), rows)
	}
	// A screen that shows the message at once knows its row by this id.
	var steer struct{ MessageID string }
	if err := json.Unmarshal(answer, &steer); err != nil || !slices.ContainsFunc(rows, func(r claudeRow) bool { return r.ID == steer.MessageID && r.Text == "Actually, the other one" }) {
		t.Errorf("the answer %s names no row of %+v", answer, rows)
	}
}

// An agent's message joins the reply that runs, as the person's own does, and waits behind it only when it says so.
func TestAnAgentsMessageSteersCodex(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/message_steering/codex_transcript")
	thread := h.start(t, "start")
	until(t, "Codex answers", func() bool {
		return len(h.sent("turn/start")) == 1 && standsAt(t, h.engineHub, thread).Thread.Status == "running"
	})
	agent := chatToken(t, h.engineHub, thread)
	toolAnswer(t, toolAs(t, h.engineHub, agent, "threads_send", fmt.Sprintf(`{"threadId":%q,"text":"Later","queue":true}`, thread)))
	toolAnswer(t, toolAs(t, h.engineHub, agent, "threads_send", fmt.Sprintf(`{"threadId":%q,"text":"Actually, the other one"}`, thread)))
	until(t, "Codex has it in the turn that runs", func() bool { return len(h.sent("turn/steer")) == 1 })
	if steers := fmt.Sprint(h.sent("turn/steer")); !strings.Contains(steers, "Actually, the other one") || strings.Contains(steers, "Later") {
		t.Errorf("steers: %s", steers)
	}
}

// Codex may have a message whose answer never comes: it is not sent again, and the person is told.
func TestASteerCodexNeverAnswersIsSentOnce(t *testing.T) {
	t.Parallel()
	for name, silent := range map[string]string{"while it works on": "lost:turn/steer", "after its turn ended": "held:turn/steer"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startCodexHub(t, "t3code/message_steering/codex_transcript", "CODEX_FAKE_SILENT="+silent, "INTRA_CODEX_STEER_MS=1500")
			thread := h.start(t, "start")
			until(t, "Codex answers", func() bool {
				return len(h.sent("turn/start")) == 1 && standsAt(t, h.engineHub, thread).Thread.Status == "running"
			})
			h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"Actually, the other one"}`, thread))
			given := func() int {
				return strings.Count(strings.Join(append(h.sent("turn/start"), h.sent("turn/steer")...), "\n"), `"Actually, the other one"`)
			}
			told := func() bool {
				for _, row := range claudeRowsNow(t, h.engineHub, thread) {
					if strings.Contains(row.Text, "did not confirm getting your steer") {
						return true
					}
				}
				return false
			}
			until(t, "the person is told, or it is sent again", func() bool { return told() || given() > 1 })
			if times := given(); times != 1 {
				t.Fatalf("Codex was given the message %d times", times)
			}
			// Whatever waits goes out before this one, so a message sent again would be there by then.
			h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"And now this"}`, thread))
			until(t, "the next message went out", func() bool {
				return strings.Contains(strings.Join(h.sent("turn/start"), "\n"), "And now this")
			})
			if times := given(); times != 1 || !told() {
				t.Errorf("Codex was given the message %d times; the person was told: %v", times, told())
			}
		})
	}
}

// A chat with the smallest model Codex lists.
func startRecordedCodex(t *testing.T, scenario, said string) (chat, codexHub, string) {
	t.Helper()
	c := recordedChat(t, "codex", scenario)
	h := startCodexHub(t, scenario, c.env...)
	h.settled(t)
	model := map[bool]string{true: "gpt-6-luna", false: "gpt-6-sol"}[c.real]
	var started struct{ Thread struct{ ID string } }
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"codex","title":"Recorded","permission":"ask","reasoning":"low","model":%q,"cwd":%q,"text":%q}`, model, c.folder, said))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return c, h, started.Thread.ID
}

// The person allows a command and an edit, a message sent meanwhile waits for that turn's end, and
// after the engine dies the chat goes on in the same Codex thread, with no app-server left over.
func TestARecordedCodexChat(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedCodex(t, "chat", "Say 'ready' in one short sentence. Then run exactly `printf intra > made.txt`. Then use apply_patch to add a file notes.txt containing the line hello. Do nothing else.")
	c.until(t, "Codex asks", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "waiting" })
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Run exactly `+"`sleep 60`"+`, then say done.","queue":true}`, thread))
	queued := false
	cards := c.answered(t, h.engineHub, thread, func(card askRow) string {
		queued = queued || len(h.sent("turn/start")) > 1
		return "accept"
	})
	if queued || len(cards) < 2 || !strings.Contains(cards[0].Request.Command, "printf intra") || !strings.HasSuffix(cards[len(cards)-1].Request.Path, "notes.txt") {
		t.Fatalf("the queued message went early: %v; the cards: %+v", queued, cards)
	}
	c.until(t, "the queued message is answered", func() bool {
		return standsAt(t, h.engineHub, thread).Thread.Status == "idle" && len(h.sent("turn/start")) == 2
	})
	rows := claudeRowsNow(t, h.engineHub, thread)
	if last := rows[len(rows)-1]; last.Kind != "assistant_message" || !strings.Contains(last.Text, "sleep 60") {
		t.Fatalf("rows: %+v", rows)
	}

	first := h.processes()
	if err := syscall.Kill(h.run.Programs.Program("agents", "routes").PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for _, pid := range first {
		until(t, "every app-server ends with the engine", func() bool { return gone(pid) })
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Which two files did you create? Answer in one line."}`, thread))
	c.until(t, "the chat goes on", func() bool {
		now := standsAt(t, h.engineHub, thread)
		return now.Thread.Status == "idle" && strings.Contains(now.Rows[len(now.Rows)-1].Text, "`made.txt` and `notes.txt`")
	})
	if !c.real && (len(h.sent("thread/start")) != 1 || len(h.sent("thread/resume")) != 1) {
		t.Fatalf("started %v, resumed %v", h.sent("thread/start"), h.sent("thread/resume"))
	}
}

func TestARecordedCodexDecline(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedCodex(t, "decline", "Use apply_patch once to change the line 'one' to 'two' in notes.txt. The file holds only that line, so don't read it first. If it is refused, stop and say so.")
	cards := c.answered(t, h.engineHub, thread, func(askRow) string { return "decline" })
	rows := claudeRowsNow(t, h.engineHub, thread)
	if len(cards) != 1 || !strings.HasSuffix(cards[0].Request.Path, "notes.txt") || !strings.Contains(rows[len(rows)-1].Text, "refused") {
		t.Fatalf("the cards: %+v rows: %+v", cards, rows)
	}
}

func TestCodexOffersItsCommandsAndSkills(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/simple/codex_transcript")
	h.settled(t)
	out := string(h.must("providers.invocations", fmt.Sprintf(`{"provider":"codex","cwd":%q}`, t.TempDir())))
	for _, row := range []string{`"/compact"`, `"deploy"`, `"Ship it"`, `"/skills/deploy/SKILL.md"`} {
		if !strings.Contains(out, row) {
			t.Errorf("no %s among %s", row, out)
		}
	}
	if strings.Contains(out, "retired") {
		t.Errorf("a skill that is off is offered: %s", out)
	}
}

func TestCodexCompactsAChatAndTakesASkill(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/simple/codex_transcript")
	thread := h.start(t, "$deploy it")
	followUntilIdle(t, h.engineHub, thread)
	if said := strings.Join(h.sent("turn/start"), ""); !strings.Contains(said, "$deploy it") {
		t.Fatalf("the skill: %s", said)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/compact"}`, thread))
	until(t, "Codex is told to compact", func() bool { return len(h.sent("thread/compact/start")) == 1 })
}

func TestCodexNamesAChatWhenItIsTheOnlyOneSignedIn(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/simple/codex_transcript")
	thread := h.start(t, "one")
	until(t, "the chat is named", func() bool {
		return strings.Contains(string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))), `"title":"Named by Codex"`)
	})
	followUntilIdle(t, h.engineHub, thread)
	ran, _ := os.ReadFile(h.log)
	for _, want := range []string{`"--ephemeral"`, `"read-only"`, `"mcp_servers.docs.enabled=false"`, "one"} {
		if !strings.Contains(string(ran), want) {
			t.Errorf("Codex was not run with %s", want)
		}
	}
	if strings.Contains(string(ran), "mcp_servers.off") {
		t.Error("a server that was off already is named")
	}
}

func TestCodexTellsWhatIsLeftOfThePlan(t *testing.T) {
	t.Parallel()
	h := startCodexHub(t, "t3code/simple/codex_transcript")
	h.settled(t)
	out := string(h.must("providers.usage", `{}`))
	for _, want := range []string{`"Session"`, `"Weekly"`, `"usedFraction":0.25`, `"ChatGPT Plus"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("usage lacks %s: %s", want, out)
		}
	}
}
