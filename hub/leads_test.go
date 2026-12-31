package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type leadItem struct {
	Data struct {
		Type, Text, Summary string
		RunID               string `json:"runId"`
		ProviderThreadID    string `json:"providerThreadId"`
	}
}

func itemsOf(t *testing.T, h *engineHub, chat string) []leadItem {
	t.Helper()
	var read struct{ Items []leadItem }
	if err := json.Unmarshal(h.must("threads.read", fmt.Sprintf(`{"thread":%q,"limit":500}`, chat)), &read); err != nil {
		t.Fatal(err)
	}
	return read.Items
}

// wakesOf is what the app woke the lead with, as its provider says it back.
func wakesOf(t *testing.T, h *engineHub, chat string) (told []leadItem) {
	t.Helper()
	for _, item := range itemsOf(t, h, chat) {
		if item.Data.Type == "assistant_message" && strings.HasPrefix(item.Data.Text, heard+"You lead other threads") {
			told = append(told, item)
		}
	}
	return told
}

func countOf(items []leadItem, kind string) (n int) {
	for _, item := range items {
		if item.Data.Type == kind {
			n++
		}
	}
	return n
}

// watchFor looks for so long, and says now and then that it does: a test that waits in silence is taken for stuck.
func watchFor(most time.Duration, is func() bool) bool {
	said := time.Now()
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if is() {
			return true
		}
		if time.Since(said) > 5*time.Second {
			fmt.Println("waiting")
			said = time.Now()
		}
	}
	return false
}

// startLeads is a hub whose leads are told a second and a half after the last change, not 45.
func startLeads(t *testing.T, root string) *engineHub {
	t.Helper()
	return startEngineHubAt(t, root, map[string][]string{"tasks": {"INTRA_LEAD_QUIET_MS=1500"}}, "plugins/code")
}

func newLead(t *testing.T, h *engineHub) string {
	t.Helper()
	lead := mockChat(t, h, "/say Ready")
	until(t, "the lead is ready", func() bool { return isIdle(t, h, lead) && strings.Contains(rowsOf(h, lead), "Ready") })
	h.must("tasks.lead", fmt.Sprintf(`{"thread":%q,"on":true}`, lead))
	return lead
}

func newTask(t *testing.T, h *engineHub, title, lead, thread string) string {
	t.Helper()
	var made struct{ Task struct{ ID string } }
	if err := json.Unmarshal(h.must("tasks.add", fmt.Sprintf(`{"title":%q,"lead":%q,"thread":%q}`, title, lead, thread)), &made); err != nil {
		t.Fatal(err)
	}
	return made.Task.ID
}

// A lead that the person asks for another one makes it in one step: a chat of its own that leads, runs as its maker does and
// waits for its first message. It is nobody's task, and no thread that is there is made a lead or ended.
func TestALeadMakesANewLeadWhenAsked(t *testing.T) {
	t.Parallel()
	h := startLeads(t, t.TempDir())
	plain := mockChat(t, h, "/say Ready")
	lead := newLead(t, h)
	made := `{"on":true,"title":"Vet clinic"}`
	if raw := toolAs(t, h, chatToken(t, h, plain), "tasks_lead", made); !strings.Contains(raw, "Only a lead makes") {
		t.Fatalf("a chat that leads nothing made a lead: %s", raw)
	}
	token := chatToken(t, h, lead)
	for _, params := range []string{fmt.Sprintf(`{"on":true,"thread":%q}`, plain), fmt.Sprintf(`{"on":true,"title":"Vet clinic","thread":%q}`, plain), `{"on":true,"title":"Vet clinic","all":true}`} {
		if raw := toolAs(t, h, token, "tasks_lead", params); !strings.Contains(raw, `"error":`) {
			t.Fatalf("%s was not refused: %s", params, raw)
		}
	}

	var out struct {
		Lead struct {
			Thread, File string
			All          bool
		}
	}
	if err := json.Unmarshal(toolAnswer(t, toolAs(t, h, token, "tasks_lead", made)), &out); err != nil || out.Lead.Thread == "" || out.Lead.Thread == lead || out.Lead.All {
		t.Fatalf("no new lead: %+v (%v)", out, err)
	}
	if words, err := os.ReadFile(out.Lead.File); err != nil || !strings.Contains(string(words), "# How this lead works") {
		t.Fatalf("it has no lead.md: %v", err)
	}
	if rows := rowsOf(h, out.Lead.Thread); strings.Contains(rows, "user_message") {
		t.Fatalf("something was said in it: %s", rows)
	}
	if was, is := permissionOf(t, h, lead), permissionOf(t, h, out.Lead.Thread); was != is {
		t.Fatalf("it may do %q, its maker %q", is, was)
	}

	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/say Hello"}`, out.Lead.Thread))
	until(t, "the new lead answers", func() bool {
		return strings.Contains(rowsOf(h, out.Lead.Thread), "Hello") && isIdle(t, h, out.Lead.Thread)
	})
	if watchFor(3*time.Second, func() bool {
		return strings.Contains(string(h.must("tasks.list", `{}`)), "Vet clinic") || len(wakesOf(t, h, lead)) > 0
	}) {
		t.Fatalf("a lead became its maker's task: %s", h.must("tasks.list", `{}`))
	}
}

func permissionOf(t *testing.T, h *engineHub, thread string) string {
	t.Helper()
	var all struct {
		Threads []struct{ ID, Permission string }
	}
	if err := json.Unmarshal(h.must("threads.list", `{}`), &all); err != nil {
		t.Fatal(err)
	}
	for _, one := range all.Threads {
		if one.ID == thread {
			return one.Permission
		}
	}
	t.Fatalf("no thread %s", thread)
	return ""
}

// startedBy has the lead's agent start a thread, which stands under it; no task anywhere.
func startedBy(t *testing.T, agent boss, title, text string) string {
	t.Helper()
	var out struct{ Thread struct{ ID string } }
	raw := toolAnswer(t, agent.tool("threads_start", fmt.Sprintf(`{"provider":"mock","cwd":null,"title":%q,"text":%q}`, title, text)))
	if err := json.Unmarshal(raw, &out); err != nil || out.Thread.ID == "" {
		t.Fatalf("threads_start: %s (%v)", raw, err)
	}
	return out.Thread.ID
}

// Threads that end together are one turn of their lead's, in a session of its own that is told all of them with their last
// words; then nothing more comes, and a question under it is the person's. There is no task anywhere.
func TestALeadIsWokenOnceForAllThatEnded(t *testing.T) {
	t.Parallel()
	h := startLeads(t, t.TempDir())
	lead := newLead(t, h)

	// The person's message brings lead.md along, and the chat doesn't show it.
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"make it fast"}`, lead))
	until(t, "the lead answers", func() bool { return strings.Contains(rowsOf(h, lead), heard+"make it fast") && isIdle(t, h, lead) })
	before := itemsOf(t, h, lead)
	if said := before[len(before)-1].Data.Text; !strings.Contains(said, "# How this lead works") || !strings.Contains(said, "# Your open tasks now") {
		t.Fatalf("the lead was not told how it works: %s", said)
	}

	agent := bossOf(t, h, lead)
	titles := []string{"Sign-in is slow", "Sign-out is slow", "The list jumps"}
	for _, title := range titles {
		startedBy(t, agent, title, "/say Fixed: "+title)
	}
	if !watchFor(20*time.Second, func() bool { return len(wakesOf(t, h, lead)) > 0 }) {
		t.Fatal("the lead was not woken")
	}
	until(t, "the lead is done", func() bool { return isIdle(t, h, lead) })
	after := itemsOf(t, h, lead)
	woken := wakesOf(t, h, lead)[0].Data
	told := strings.TrimPrefix(woken.Text, heard)
	for _, title := range titles {
		if !strings.Contains(told, "- "+title+" [thread ") || !strings.Contains(told, "Fixed: "+title) {
			t.Errorf("the wake does not tell of %q: %s", title, told)
		}
	}
	for _, want := range []string{"# How this lead works", "The person:\n> make it fast", "finished. It ended with:\n> "} {
		if !strings.Contains(told, want) {
			t.Errorf("the wake lacks %q: %s", want, told)
		}
	}
	if n := len([]rune(told)); n > 12_000 {
		t.Errorf("the wake has %d characters", n)
	}
	if woken.ProviderThreadID == "" || woken.ProviderThreadID == before[len(before)-1].Data.ProviderThreadID {
		t.Error("the wake did not begin a session of its own")
	}
	if countOf(after, "notification") != 1 || countOf(after, "user_message") != countOf(before, "user_message") || countOf(after, "handoff") != 0 {
		t.Errorf("the chat shows more than one quiet line: %+v", after)
	}
	if !strings.Contains(rowsOf(h, lead), "3 threads changed") {
		t.Error("the line does not say what it is")
	}
	if list := string(h.must("tasks.list", `{}`)); !strings.Contains(list, `"tasks":[]`) {
		t.Errorf("a thread got a task by itself: %s", list)
	}

	// One that asks waits for the person alone.
	asks := startedBy(t, agent, "Which colour", "/question")
	asked(t, h, asks)
	count := len(itemsOf(t, h, lead))
	if watchFor(5*time.Second, func() bool { return len(wakesOf(t, h, lead)) != 1 }) {
		t.Errorf("the lead was woken again: %+v", itemsOf(t, h, lead)[count:])
	}
}

func TestALeadHearsOfAThreadThatStopped(t *testing.T) {
	t.Parallel()
	h := startLeads(t, t.TempDir())
	lead := newLead(t, h)
	startedBy(t, bossOf(t, h, lead), "Read the logs", "/error Out of credit.")
	if !watchFor(20*time.Second, func() bool { return len(wakesOf(t, h, lead)) > 0 }) {
		t.Fatal("the lead was not woken")
	}
	if told := wakesOf(t, h, lead)[0].Data.Text; !strings.Contains(told, "stopped. Out of credit.") {
		t.Errorf("told: %s", told)
	}
	if watchFor(3*time.Second, func() bool { return len(wakesOf(t, h, lead)) != 1 }) {
		t.Error("told twice")
	}
}

// Claude, Codex and OpenCode each begin a session of their own for a wake, and the chat goes on in that one.
func TestALeadOfEachProviderIsWokenInAFreshSession(t *testing.T) {
	t.Parallel()
	test, _ := filepath.Abs("../plugins/agents/test")
	folder := t.TempDir()
	h := startEngineHubEnv(t, map[string][]string{
		"tasks": {"INTRA_LEAD_QUIET_MS=300"},
		"agents": append(openCodeEnv(filepath.Join(folder, "opencode.log")),
			"INTRA_CLAUDE_BINARY="+filepath.Join(test, "claude.py"),
			"CLAUDE_RECORDING="+recordingOf(t, "t3code/multi_turn/claude_transcript"),
			"INTRA_CODEX_BINARY="+filepath.Join(test, "codex.py"),
			"CODEX_RECORDING="+recordingOf(t, "t3code/simple/codex_transcript"),
			"CODEX_FAKE_LOG="+filepath.Join(folder, "codex.log")),
	}, "plugins/code")
	for _, provider := range []string{"claude-code", "opencode", "codex"} {
		var raw json.RawMessage
		until(t, provider+" is ready", func() bool {
			out, refused := h.raw("threads.start", fmt.Sprintf(`{"provider":%q,"cwd":%q,"text":"one"}`, provider, t.TempDir()))
			raw = out
			return refused == nil
		})
		lead := startedIn(t, raw)
		until(t, provider+" answers", func() bool { return isIdle(t, h, lead) && countOf(itemsOf(t, h, lead), "assistant_message") > 0 })
		first := itemsOf(t, h, lead)
		h.must("tasks.lead", fmt.Sprintf(`{"thread":%q,"on":true}`, lead))
		task := newTask(t, h, "Sign-in is slow", lead, "")
		until(t, "OpenCode takes the task", func() bool {
			_, refused := h.raw("tasks.start", fmt.Sprintf(`{"task":%q,"provider":"opencode"}`, task))
			return refused == nil
		})
		if provider == "codex" {
			// The recording holds one conversation, so its stand-in never answers the second: that it is asked for is what is seen.
			until(t, "Codex is asked for another conversation", func() bool {
				said, _ := os.ReadFile(filepath.Join(folder, "codex.log"))
				return strings.Count(string(said), `"method":"thread/start"`) == 2 && !strings.Contains(string(said), `"method":"thread/resume"`)
			})
			continue
		}
		if provider == "opencode" {
			// Its stand-in answers by words, and those of a wake have it ask something: that it is another session is what is seen.
			until(t, "OpenCode works in another session", func() bool {
				now := itemsOf(t, h, lead)
				last := now[len(now)-1].Data
				return countOf(now, "notification") == 1 && last.Type != "notification" && last.ProviderThreadID != first[len(first)-1].Data.ProviderThreadID
			})
			continue
		}
		until(t, provider+" is woken", func() bool {
			now := itemsOf(t, h, lead)
			return countOf(now, "notification") == 1 && isIdle(t, h, lead) && countOf(now, "assistant_message") > countOf(first, "assistant_message")
		})
		woken := itemsOf(t, h, lead)
		was, is := first[len(first)-1].Data.ProviderThreadID, woken[len(woken)-1].Data.ProviderThreadID
		if countOf(woken, "error") > 0 || was == "" || is == was {
			t.Errorf("%s was woken in %q after %q: %+v", provider, is, was, woken)
		}
		h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"two"}`, lead))
		until(t, provider+" goes on", func() bool {
			now := itemsOf(t, h, lead)
			return isIdle(t, h, lead) && countOf(now, "assistant_message") > countOf(woken, "assistant_message")
		})
		if last := itemsOf(t, h, lead); last[len(last)-1].Data.ProviderThreadID != is || countOf(last, "error") > 0 {
			t.Errorf("%s did not go on in that session: %+v", provider, last)
		}
	}
}

// What a lead was not told yet when the app went away, it is told after, once.
func TestALeadIsToldAfterARestart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// The first app does not get to tell it.
	h := startEngineHubAt(t, root, map[string][]string{"tasks": {"INTRA_LEAD_QUIET_MS=600000"}}, "plugins/code")
	lead := newLead(t, h)
	done := startedBy(t, bossOf(t, h, lead), "Sign-in is slow", "/say Fixed it")
	until(t, "it waits to be told", func() bool {
		raw, rerr := contractCaller(t, h.run)(realHubTrade(t, h.run, "tasks"), "data.get", fmt.Sprintf(`{"key":"wake/%s"}`, lead))
		return rerr == nil && strings.Contains(string(raw), done)
	})
	file := fmt.Sprintf("%s", h.must("tasks.lead", fmt.Sprintf(`{"thread":%q}`, lead)))
	h.run.Close()

	h = startLeads(t, root)
	if again := string(h.must("tasks.lead", fmt.Sprintf(`{"thread":%q}`, lead))); again != file {
		t.Errorf("the lead was %s and is %s", file, again)
	}
	var kept struct{ Lead struct{ File string } }
	if err := json.Unmarshal([]byte(file), &kept); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kept.Lead.File); err != nil {
		t.Error(err)
	}
	if !watchFor(15*time.Second, func() bool { return len(wakesOf(t, h, lead)) > 0 }) {
		t.Fatal("the lead was not woken")
	}
	if watchFor(3*time.Second, func() bool { return len(wakesOf(t, h, lead)) != 1 }) {
		t.Error("the lead was told twice")
	}
}

// Only a plug-in begins a fresh session or shows a notice: not the person's window, and no agent.
func TestAnAgentSendsNoNotice(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	chat := mockChat(t, h, "/say Ready")
	for _, more := range []string{`"fresh":true`, `"notice":"All is well"`} {
		input := fmt.Sprintf(`{"threadId":%q,"text":"/say hi",%s}`, chat, more)
		if raw := toolAs(t, h, chatToken(t, h, chat), "threads_send", input); !refusedTool(raw) {
			t.Errorf("an agent sent %s: %s", more, raw)
		}
		h.mustErr("threads.send", input)
	}
}
