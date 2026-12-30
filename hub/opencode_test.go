package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// openCodeHub serves OpenCode on a stand-in for its CLI, so a turn takes the whole path (hub,
// Agents, T3's adapter, a server process) and no account.
type openCodeHub struct {
	*engineHub
	log string
}

func startOpenCodeHub(t *testing.T, env ...string) openCodeHub {
	t.Helper()
	log := filepath.Join(t.TempDir(), "opencode.log")
	return openCodeHub{startEngineHubEnv(t, map[string][]string{"agents": openCodeEnv(log, env...)}), log}
}

func openCodeEnv(log string, more ...string) []string {
	fake, _ := filepath.Abs("../plugins/agents/test/opencode.py")
	return append([]string{
		"INTRA_AGENTS_MOCK=",
		"INTRA_CLAUDE_BINARY=/nonexistent/claude",
		"INTRA_CLAUDE_MANIFEST_URL=",
		"INTRA_OPENCODE_BINARY=" + fake,
		"OPENCODE_FAKE_LOG=" + log,
	}, more...)
}

type openCodeListed struct {
	ID        string
	Installed bool
	Ready     bool
	SignedIn  *bool
	SignsIn   bool
	Message   string
	Version   string
	Models    []struct {
		ID, Name string
		Levels   []string
		Legacy   bool
	}
}

func (h openCodeHub) listed(t *testing.T) openCodeListed {
	t.Helper()
	var list struct{ Providers []openCodeListed }
	if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	for _, provider := range list.Providers {
		if provider.ID == "opencode" {
			return provider
		}
	}
	t.Fatalf("no OpenCode among %+v", list.Providers)
	return openCodeListed{}
}

func (h openCodeHub) settled(t *testing.T) openCodeListed {
	t.Helper()
	var found openCodeListed
	until(t, "OpenCode is looked at", func() bool {
		found = h.listed(t)
		return found.Ready || found.Message != ""
	})
	return found
}

func (h openCodeHub) start(t *testing.T, said string, more ...string) string {
	t.Helper()
	h.settled(t)
	var started struct {
		Thread struct{ ID string } `json:"thread"`
	}
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"opencode","cwd":%q,"text":%q%s}`, t.TempDir(), said, strings.Join(append([]string{""}, more...), ",")))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return started.Thread.ID
}

func (h openCodeHub) asked(t *testing.T, path string) []string {
	t.Helper()
	data, _ := os.ReadFile(h.log)
	var bodies []string
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct {
			Path string
			Body json.RawMessage
		}
		// The prompt that names a chat runs beside its turn; no test of the turns counts it.
		if json.Unmarshal([]byte(line), &entry) == nil && strings.HasSuffix(entry.Path, path) && !strings.Contains(string(entry.Body), "needsRefinement") {
			bodies = append(bodies, string(entry.Body))
		}
	}
	return bodies
}

func (h openCodeHub) servers() []int {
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

func gone(pid int) bool { return syscall.Kill(pid, 0) != nil }

func TestOpenCodeOffersTheModelsOfItsConnectedProviders(t *testing.T) {
	t.Parallel()
	found := startOpenCodeHub(t).settled(t)
	if !found.Ready || found.Version != "2.6.6" || len(found.Models) != 2 {
		t.Fatalf("OpenCode: %+v", found)
	}
	if first := found.Models[0]; first.ID != "test/test-model" || first.Name != "Test Model · Test Provider" || strings.Join(first.Levels, " ") != "low high" {
		t.Fatalf("the default: %+v", first)
	}
	if !found.Models[1].Legacy {
		t.Fatalf("the deprecated one: %+v", found.Models[1])
	}
}

func TestOpenCodeSaysHowToFixWhatKeepsItFromRunning(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct{ env, says string }{
		"missing":     {"INTRA_OPENCODE_BINARY=/nonexistent/opencode", "Install it"},
		"too old":     {"OPENCODE_FAKE_VERSION=1.14.0", "Get OpenCode 2"},
		"no provider": {"OPENCODE_FAKE_EMPTY=1", "isn't connected yet"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startOpenCodeHub(t, one.env)
			found := h.settled(t)
			if found.Ready || len(found.Models) != 0 || !strings.Contains(found.Message, one.says) {
				t.Fatalf("OpenCode: %+v", found)
			}
			_, why := h.mustErr("threads.start", fmt.Sprintf(`{"provider":"opencode","cwd":%q,"text":"go"}`, t.TempDir()))
			if !strings.Contains(why, one.says) {
				t.Fatalf("threads.start: %s", why)
			}
		})
	}
}

func TestOpenCodeIsConnectedOnItsOwnPage(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t, "OPENCODE_FAKE_EMPTY=1", "OPENCODE_FAKE_SIGN_IN=done")
	if found := h.settled(t); found.Ready || !found.SignsIn {
		t.Fatalf("OpenCode before: %+v", found)
	}
	if page := string(h.must("providers.sign-in", `{"provider":"opencode"}`)); !strings.Contains(page, `"url":"https://opencode.example/device?user_code=ABCD-EFGH"`) {
		t.Fatalf("its page: %s", page)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		found := h.settled(t)
		if found.Ready && len(found.Models) == 2 && !found.SignsIn {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("OpenCode after: %+v", found)
		}
	}
}

func TestOpenCodeStreamsThinkingCommandsEditsAndMCPCalls(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "think command edit mcp", `"model":"test/test-model"`, `"reasoning":"high"`)
	rows := claudeRows(t, h.engineHub, thread)
	if got := kindsOf(rows); got != "user_message reasoning tool tool tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	if command := rows[2]; command.Tool.Kind != "command" || command.Tool.Detail != "echo TOOL_OK" || !strings.Contains(command.Text, "TOOL_OK") {
		t.Fatalf("command: %+v", command)
	}
	if edit := rows[3]; !strings.HasSuffix(edit.Tool.Detail, "hello.txt") {
		t.Fatalf("edit: %+v", edit)
	}
	out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread)))
	if mcp := rows[4]; mcp.Tool.Name != "lookup" || !strings.Contains(out, `"server":"docs"`) {
		t.Fatalf("MCP call: %+v", mcp)
	}
	if rows[5].Text != "Hello from OpenCode. " && rows[5].Text != "Hello from OpenCode." {
		t.Fatalf("answer: %q", rows[5].Text)
	}
	if picked := strings.Join(h.asked(t, "/model"), " ") + strings.Join(h.asked(t, "/api/session"), " "); !strings.Contains(picked, `"variant": "high"`) {
		t.Fatalf("the level never reached OpenCode: %s", picked)
	}
}

// Of what a tool calls pictures, only one the app draws is kept: no SVG, whatever its name.
func TestOnlyAPictureOfATurnIsKept(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	rows := claudeRows(t, h.engineHub, h.start(t, "picture"))
	if got := kindsOf(rows); got != "user_message tool assistant_message" {
		t.Fatalf("rows: %s", got)
	}
	_, after, _ := strings.Cut(rows[1].Text, "](<")
	path, _, found := strings.Cut(after, ">)")
	if !found || strings.Contains(after, "](") {
		t.Fatalf("the row: %.400q", rows[1].Text)
	}
	kept, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(kept) != 1 || kept[0].Name() != filepath.Base(path) || filepath.Ext(path) != ".png" {
		t.Fatalf("%s is not the one file: %v (%v)", path, kept, err)
	}
}

func TestOpenCodeAsksBeforeItRunsACommand(t *testing.T) {
	t.Parallel()
	for decision, told := range map[string]string{"accept": "once", "decline": "reject"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			h := startOpenCodeHub(t)
			thread := h.start(t, "command", `"permission":"ask"`)
			row := asked(t, h.engineHub, thread)
			if row.Request.Kind != "approval" || row.Request.Command != "echo TOOL_OK" {
				t.Fatalf("the card: %+v", *row.Request)
			}
			answer(t, h.engineHub, thread, row.Request.RequestID, fmt.Sprintf(`"decision":%q`, decision))
			followUntilIdle(t, h.engineHub, thread)
			if replies := h.asked(t, "/reply"); len(replies) != 1 || !strings.Contains(replies[0], fmt.Sprintf(`"decision": %q`, told)) {
				t.Fatalf("OpenCode was told %v", replies)
			}
		})
	}
}

func TestAnEditThePersonAllowsChangesTheFile(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "edit", `"permission":"ask"`)
	card := asked(t, h.engineHub, thread)
	if card.Request.Path != "hello.txt" {
		t.Fatalf("the card: %+v", *card.Request)
	}
	folder := standsAt(t, h.engineHub, thread).Thread.Cwd
	if _, err := os.Stat(filepath.Join(folder, "hello.txt")); err == nil {
		t.Fatal("the file was written before the person allowed it")
	}
	answer(t, h.engineHub, thread, card.Request.RequestID, `"decision":"accept"`)
	followUntilIdle(t, h.engineHub, thread)
	if written, err := os.ReadFile(filepath.Join(folder, "hello.txt")); err != nil || string(written) != "hello" {
		t.Fatalf("the file: %q (%v)", written, err)
	}
	if out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))); !strings.Contains(out, `\n+hello`) {
		t.Fatalf("the chat shows no change: %s", out)
	}
}

func TestOpenCodesQuestionGoesOnWithTheAnswer(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "question")
	row := asked(t, h.engineHub, thread)
	if len(row.Request.Questions) != 1 {
		t.Fatalf("the card: %+v", *row.Request)
	}
	answer(t, h.engineHub, thread, row.Request.RequestID, fmt.Sprintf(`"answers":{%q:["Blue"]}`, row.Request.Questions[0].ID))
	followUntilIdle(t, h.engineHub, thread)
	if replies := h.asked(t, "/reply"); len(replies) != 1 || !strings.Contains(replies[0], `"blue"`) {
		t.Fatalf("OpenCode was told %v", replies)
	}
}

func TestThePersonStopsOpenCode(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "wait")
	until(t, "OpenCode answers", func() bool { return len(standsAt(t, h.engineHub, thread).Rows) > 1 })
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	until(t, "the thread stops", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "idle" })
	if rows := claudeRowsNow(t, h.engineHub, thread); rows[len(rows)-1].Kind != "interrupted" {
		t.Fatalf("rows: %+v", rows)
	}
	if len(h.asked(t, "/interrupt")) != 1 {
		t.Fatal("OpenCode was not told to stop")
	}
}

// A command OpenCode moves to the background is one row until it really ends, with what it printed and never the note
// OpenCode gives its model; a Stop ends it too.
func TestOpenCodesCommandGoesOnInTheBackground(t *testing.T) {
	t.Parallel()
	command := func(h openCodeHub, thread string) claudeRow {
		for _, row := range claudeRowsNow(t, h.engineHub, thread) {
			if row.Kind == "tool" {
				return row
			}
		}
		return claudeRow{}
	}
	t.Run("ends after the reply", func(t *testing.T) {
		t.Parallel()
		h := startOpenCodeHub(t)
		thread := h.start(t, "leave")
		until(t, "the reply ends and the command goes on", func() bool {
			return standsAt(t, h.engineHub, thread).Thread.Status == "idle" && command(h, thread).Status == "running"
		})
		if row := command(h, thread); strings.TrimSpace(row.Text) != "one" {
			t.Errorf("the running command shows %q", row.Text)
		}
		until(t, "the command ends", func() bool { return command(h, thread).Status == "completed" })
		if row := command(h, thread); strings.TrimSpace(row.Text) != "one\ntwo" {
			t.Errorf("the ended command shows %q", row.Text)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		h := startOpenCodeHub(t)
		thread := h.start(t, "leave and wait")
		until(t, "the command moved", func() bool {
			now := standsAt(t, h.engineHub, thread)
			return strings.Contains(now.Rows[len(now.Rows)-1].Text, "Waiting.")
		})
		shell := regexp.MustCompile(`"id":"(sh_[^"]+)"`).FindStringSubmatch(rowsOf(h.engineHub, thread))
		if shell == nil {
			t.Fatalf("the command is not listed: %s", rowsOf(h.engineHub, thread))
		}
		contains(t, "background_wait", toolAnswer(t, bossOf(t, h.engineHub, thread).tool("background_wait", fmt.Sprintf(`{"taskIds":[%q]}`, shell[1]))), shell[1])
		until(t, "the chat to show that it waits", func() bool { return strings.Contains(rowsOf(h.engineHub, thread), `"awaited":true`) })
		h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
		until(t, "the command stopped", func() bool { return command(h, thread).Status == "interrupted" })
		if row := command(h, thread); strings.TrimSpace(row.Text) != "one" {
			t.Errorf("the stopped command shows %q", row.Text)
		}
		until(t, "OpenCode is told to end the command", func() bool {
			asked, _ := os.ReadFile(h.log)
			for line := range strings.Lines(string(asked)) {
				if strings.Contains(line, "DELETE") && strings.Contains(line, "/api/shell/sh_") {
					return true
				}
			}
			return false
		})
	})
}

func TestAMessageSteersAndAnotherQueuesBehindOpenCode(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "wait")
	until(t, "OpenCode answers", func() bool { return len(standsAt(t, h.engineHub, thread).Rows) > 1 })
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"command","queue":true}`, thread))
	h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"also this"}`, thread))
	defer func() {
		if t.Failed() {
			t.Logf("asked: %v\nthread: %+v", h.asked(t, "/prompt"), standsAt(t, h.engineHub, thread))
		}
	}()
	until(t, "the steer and then the queued message are answered", func() bool {
		now := standsAt(t, h.engineHub, thread)
		return now.Thread.Status == "idle" && len(h.asked(t, "/prompt")) == 3
	})
	if prompts := strings.Join(h.asked(t, "/prompt"), "\n"); !strings.Contains(prompts, `"delivery": "steer"`) {
		t.Fatalf("prompts: %s", prompts)
	}
}

// The app's own tools are registered with OpenCode, and their calls read as Claude's do.
func TestOpenCodeHasTheAppsTools(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins, log := pluginsFolder(t, repo), filepath.Join(t.TempDir(), "opencode.log")
	// The hub offers its tools only where its command is beside the plug-ins; the fake never runs it.
	if err := os.WriteFile(filepath.Join(filepath.Dir(plugins), "intra"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      lineLog{t},
		Env:      map[string][]string{"agents": openCodeEnv(log)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	h := openCodeHub{&engineHub{t: t, run: run}, log}
	rows := claudeRows(t, h.engineHub, h.start(t, "browser"))
	if len(rows) != 3 || rows[1].Tool.Name != "browser_run" {
		t.Fatalf("the call: %+v", rows)
	}
}

func TestOpenCodeOffersItsCommandsAndSkills(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	h.settled(t)
	out := string(h.must("providers.invocations", fmt.Sprintf(`{"provider":"opencode","cwd":%q}`, t.TempDir())))
	for _, row := range []string{`"/compact"`, `"/review"`, `"Review the changes"`, `"deploy"`, `"/skills/deploy/SKILL.md"`} {
		if !strings.Contains(out, row) {
			t.Errorf("no %s among %s", row, out)
		}
	}
}

// A command runs as OpenCode's own, and a skill the message mentions goes with it.
func TestOpenCodeRunsACommandAndTakesASkill(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "/review the diff")
	rows := claudeRows(t, h.engineHub, thread)
	if last := rows[len(rows)-1]; strings.TrimSpace(last.Text) != "Reviewed the diff." {
		t.Fatalf("the command: %+v", rows)
	}
	if ran := strings.Join(h.asked(t, "/command"), " "); !strings.Contains(ran, `"name": "review"`) {
		t.Fatalf("OpenCode was asked: %s", ran)
	}
	claudeRows(t, h.engineHub, h.start(t, "$deploy it, not $nothing"))
	if said := strings.Join(h.asked(t, "/prompt"), " "); !strings.Contains(said, `"skills": [{"id": "deploy"}]`) {
		t.Fatalf("the skill: %s", said)
	}
}

func TestOpenCodeNamesAChatWhenItIsTheOnlyOneSignedIn(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "hello")
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.retitle", fmt.Sprintf(`{"threadId":%q}`, thread))
	if out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))); !strings.Contains(out, "Named by OpenCode") {
		t.Fatalf("the chat: %s", out)
	}
}

// A chat with OpenCode's own free model.
func startRecordedOpenCode(t *testing.T, scenario, said string) (chat, openCodeHub, string) {
	t.Helper()
	c := recordedChat(t, "opencode", scenario)
	model := "test/test-model"
	if c.real {
		model = "opencode/big-pickle"
	}
	h := startOpenCodeHub(t, c.env...)
	c.until(t, "OpenCode is looked at", func() bool { return h.listed(t).Ready })
	var started struct{ Thread struct{ ID string } }
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"opencode","title":"Recorded","permission":"ask","model":%q,"cwd":%q,"text":%q}`, model, c.folder, said))
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	return c, h, started.Thread.ID
}

// answered gives each card the person's word until the chat rests, and the cards it gave it to.
func (c chat) answered(t *testing.T, h *engineHub, thread string, word func(askRow) string) []askRow {
	t.Helper()
	var cards []askRow
	c.until(t, "the chat rests", func() bool {
		now := standsAt(t, h, thread)
		for _, row := range now.Rows {
			if now.Thread.Status == "waiting" && row.Request != nil && row.Request.Decision == "" {
				cards = append(cards, row)
				answer(t, h, thread, row.Request.RequestID, fmt.Sprintf(`"decision":%q`, word(row)))
				return false
			}
		}
		return now.Thread.Status == "idle"
	})
	return cards
}

// The person allows a command, declines an edit, and stops the next reply.
func TestARecordedOpenCodeChat(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedOpenCode(t, "chat", "Run `echo intra-ok` in the shell, then create hello.txt in this folder containing the word hello. Then answer in one short sentence.")
	cards := c.answered(t, h.engineHub, thread, func(card askRow) string {
		if card.Request.Command == "echo intra-ok" {
			return "accept"
		}
		return "decline"
	})
	if len(cards) != 2 || cards[0].Request.Command != "echo intra-ok" || cards[1].Request.Path != "hello.txt" {
		t.Fatalf("the cards: %+v", cards)
	}
	if _, err := os.Stat(filepath.Join(c.folder, "hello.txt")); err == nil {
		t.Fatal("the file the person declined is there")
	}
	rows := claudeRowsNow(t, h.engineHub, thread)
	if last := rows[len(rows)-1]; last.Kind != "assistant_message" || !strings.Contains(fmt.Sprint(rows), "intra-ok") {
		t.Fatalf("the first turn: %+v", rows)
	}

	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Count from 1 to 500, one number per line."}`, thread))
	c.until(t, "the count shows", func() bool {
		now := standsAt(t, h.engineHub, thread).Rows
		return len(now) > len(rows)+1 && strings.HasPrefix(now[len(now)-1].Text, "1\n2")
	})
	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	c.until(t, "the count stops", func() bool { return standsAt(t, h.engineHub, thread).Thread.Status == "idle" })
	rows = claudeRowsNow(t, h.engineHub, thread)
	if rows[len(rows)-1].Kind != "interrupted" || strings.Contains(fmt.Sprint(rows), "\n499\n") {
		t.Fatalf("the stopped turn: %+v", rows)
	}
}

// The person allows an edit, the engine dies, and the same chat still knows what it did.
func TestARecordedOpenCodeEdit(t *testing.T) {
	t.Parallel()
	c, h, thread := startRecordedOpenCode(t, "edit", "Create hello.txt in this folder containing exactly the word hello. Then answer in one short sentence.")
	cards := c.answered(t, h.engineHub, thread, func(card askRow) string {
		if card.Request.Path == "hello.txt" {
			return "accept"
		}
		return "decline"
	})
	if len(cards) != 1 || cards[0].Request.Path != "hello.txt" {
		t.Fatalf("the cards: %+v", cards)
	}
	if written, err := os.ReadFile(filepath.Join(c.folder, "hello.txt")); err != nil || strings.TrimSpace(string(written)) != "hello" {
		t.Fatalf("the file: %q (%v)", written, err)
	}
	if out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))); !strings.Contains(out, `\n+hello`) {
		t.Fatalf("the chat shows no change: %s", out)
	}

	before := len(claudeRowsNow(t, h.engineHub, thread))
	if err := syscall.Kill(h.run.Programs.Program("agents", "routes").PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Which file did you just create? Reply with its name only, using no tool."}`, thread))
	c.until(t, "the chat goes on", func() bool {
		now := standsAt(t, h.engineHub, thread)
		return now.Thread.Status == "idle" && len(now.Rows) > before+1 && strings.Contains(now.Rows[len(now.Rows)-1].Text, "hello.txt")
	})
}

// As with Claude: the message says where each file is saved, and an image also rides as a file.
func TestAnAttachedImageReachesOpenCode(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	image := `"attachments":[{"name":"dot.png","type":"image/png","data":"iVBORw0KGgo="}]`
	followUntilIdle(t, h.engineHub, h.start(t, "look", image))
	prompts := strings.Join(h.asked(t, "/prompt"), "\n")
	if !strings.Contains(prompts, `\"dot.png\" is saved at: `) || !strings.Contains(prompts, `"uri": "file://`) {
		t.Fatalf("the prompt: %s", prompts)
	}
}

// A new engine goes on with the chat in the same OpenCode session, and no server outlives its own.
func TestOpenCodeResumesAfterARestartAndItsServerEndsWithTheEngine(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "command")
	followUntilIdle(t, h.engineHub, thread)
	first := h.servers()
	if len(first) != 1 {
		t.Fatalf("servers: %v", first)
	}
	// Killed outright, as with the app: nothing of the engine gets to stop it.
	if err := syscall.Kill(h.run.Programs.Program("agents", "routes").PID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	until(t, "the server ends with the engine", func() bool { return gone(first[0]) })
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"again"}`, thread))
	followUntilIdle(t, h.engineHub, thread)
	var prompts []string
	data, _ := os.ReadFile(h.log)
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct {
			Path string
			Body struct{ Text string }
		}
		if json.Unmarshal([]byte(line), &entry) == nil && strings.HasSuffix(entry.Path, "/prompt") && !strings.Contains(entry.Body.Text, "needsRefinement") {
			prompts = append(prompts, entry.Path)
		}
	}
	if len(prompts) != 2 || prompts[0] != prompts[1] {
		t.Fatalf("the sessions prompted: %v", prompts)
	}
}

// `/compact` is not among OpenCode's commands: the adapter asks for the compaction itself.
func TestOpenCodeCompactsAChat(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	thread := h.start(t, "hello", `"title":"Long"`)
	followUntilIdle(t, h.engineHub, thread)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/compact"}`, thread))
	followUntilIdle(t, h.engineHub, thread)
	if asked := h.asked(t, "/compact"); len(asked) != 1 {
		t.Fatalf("OpenCode was asked to compact %d times", len(asked))
	}
	if said := h.asked(t, "/prompt"); len(said) != 1 {
		t.Fatalf("the command went to the model: %v", said)
	}
	out := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread)))
	if !strings.Contains(out, "Context compacted") {
		t.Fatalf("the chat does not say it: %s", out)
	}
}

// As T3 does it: a chat nobody named is named from its first message, and a given name stays.
func TestAChatIsNamedFromItsFirstMessage(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	named := h.start(t, "hello there", `"title":"Mine"`)
	untitled := h.start(t, "hello there")
	titles := func() map[string]string {
		var list struct {
			Threads []struct{ ID, Title string }
		}
		if err := json.Unmarshal(h.must("threads.list", `{}`), &list); err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, thread := range list.Threads {
			found[thread.ID] = thread.Title
		}
		return found
	}
	until(t, "the chat is named", func() bool { return titles()[untitled] == "Named by OpenCode" })
	followUntilIdle(t, h.engineHub, named)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"again"}`, untitled))
	followUntilIdle(t, h.engineHub, untitled)
	if got := titles(); got[named] != "Mine" || got[untitled] != "Named by OpenCode" {
		t.Fatalf("titles: %v", got)
	}
}

// A project's own opencode.json may allow other models than the person has in general.
func TestOpenCodeOffersTheModelsOfTheFolder(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t)
	h.settled(t)
	models := func(settings string) string {
		folder := t.TempDir()
		if settings != "" {
			if err := os.WriteFile(filepath.Join(folder, "opencode.json"), []byte(settings), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var out struct{ Providers []openCodeListed }
		if err := json.Unmarshal(h.must("providers.models", fmt.Sprintf(`{"cwd":%q}`, folder)), &out); err != nil {
			t.Fatal(err)
		}
		told := []string{}
		for _, provider := range out.Providers {
			told = append(told, provider.ID)
			for _, model := range provider.Models {
				told = append(told, model.ID)
			}
		}
		return strings.Join(told, " ")
	}
	if got := models(""); got != "" {
		t.Errorf("a folder with no settings: %q", got)
	}
	if got := models(`{"model":"test/old-model"}`); got != "opencode test/old-model test/test-model" {
		t.Errorf("a folder with a model of its own: %q", got)
	}
	if got := models(`{"disabled_providers":["test"]}`); got != "opencode" {
		t.Errorf("a folder that allows none: %q", got)
	}
}

// A server that has just started lists a model a moment later, and refuses a message for it until then.
func TestOpenCodeWaitsForAModelThatIsNotListedYet(t *testing.T) {
	t.Parallel()
	h := startOpenCodeHub(t, "OPENCODE_FAKE_LATE_LIST=1")
	thread := h.start(t, "hello", `"model":"test/new-model"`)
	rows := claudeRows(t, h.engineHub, thread)
	if last := rows[len(rows)-1]; last.Status == "failed" || len(h.asked(t, "/prompt")) != 1 {
		t.Fatalf("the reply: %+v", rows)
	}
}
