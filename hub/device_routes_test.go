package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// What a paired phone may call: what the person may, but for what happens at the computer itself
// (hub/blood/trust/may.blood). It has the same screens.

// atTheComputer is the hub's answer on what a phone may not call.
const atTheComputer = "do this on the computer itself"

// waitCall sends one call over a phone's socket and answers its own result, skipping the events
// of a stream the test left open on the same socket.
func waitCall(t *testing.T, conn *websocket.Conn, id int, method, params string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	msg := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params)
	if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		var answer map[string]any
		if err := json.Unmarshal(raw, &answer); err != nil {
			t.Fatalf("%s: %v (%s)", method, err, raw)
		}
		if answer["method"] == "event" {
			continue
		}
		return answer
	}
}

// phoneThreads starts a thread as the person and answers its id: the chat the phone then reads
// and continues.
func phoneThreads(t *testing.T, h *phoneHub) string {
	t.Helper()
	started := postDoor(t, h.run.URL+"/rpc", h.run.Person, fmt.Sprintf(
		`{"jsonrpc":"2.0","id":1,"method":"threads.start","params":{"provider":"mock","cwd":%q,"text":"first turn"}}`,
		t.TempDir()))
	if answer := errorOf(started); answer != "" {
		t.Fatalf("threads.start: %s", answer)
	}
	result, _ := started["result"].(map[string]any)
	thread, _ := result["thread"].(map[string]any)
	id, _ := thread["id"].(string)
	if id == "" {
		t.Fatalf("threads.start answered no thread: %v", started)
	}
	return id
}

// readWatch takes one more message from a stream and answers it, as the phone's client reads.
func readWatch(t *testing.T, conn *websocket.Conn, ctx context.Context) (map[string]any, error) {
	t.Helper()
	_, raw, err := conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	var msg map[string]any
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatalf("stream: %v (%s)", err, raw)
	}
	return msg, nil
}

// TestPhoneIsRefusedWhatHappensAtTheComputer names what stays there: its browser, its windows, who is
// paired, a program put on it, and any set nobody judged for a phone.
func TestPhoneIsRefusedWhatHappensAtTheComputer(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	// It is a phone whatever it puts on the wire: the person's own token beside it opens nothing more.
	conn := h.phone(t, "phone-1", http.Header{"Authorization": {"Bearer " + h.run.Person}, "Cookie": {"intra-session=" + h.run.Person}, "X-Intra-Delegate": {"made-up"}})
	for _, refuse := range []struct{ route, params, why string }{
		{"providers.install", `{"provider":"pi"}`, atTheComputer},
		{"code.reveal", `{"path":"/tmp"}`, atTheComputer},
		{"state.get", `{}`, atTheComputer},
		{"data.list", `{"plugin":"browser"}`, atTheComputer},
		{"data.set", `{"plugin":"browser","key":"agent-spaces","value":1}`, atTheComputer},
		{"mcpservers.connect-oauth-start", `{}`, atTheComputer},
		{"phone.unpair", `{"id":"phone-1"}`, "only the person, at this Mac, may"},
		{"browser.tabs", `{}`, "browser control is only from this machine"},
	} {
		if got := errorOf(ask(t, conn, refuse.route, refuse.params)); !strings.Contains(got, refuse.why) {
			t.Fatalf("%s from a phone: %q, want %q", refuse.route, got, refuse.why)
		}
	}
}

// TestPhoneWorksAsThePerson proves the rest by use: a file written and read, git asked, a shell driven,
// what the app keeps for the person, and how a chat runs, each over the phone's door.
func TestPhoneWorksAsThePerson(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	conn := h.phone(t, "phone-1", nil)
	thread := phoneThreads(t, h)
	dir := t.TempDir()
	id := 10
	must := func(route, params, want string) {
		t.Helper()
		id++
		answer := waitCall(t, conn, id, route, params)
		if got := errorOf(answer); got != "" || !strings.Contains(fmt.Sprint(answer["result"]), want) {
			t.Fatalf("%s from a phone: %q, %v, want %q", route, got, answer["result"], want)
		}
	}
	must("providers.list", `{}`, "mock")
	must("threads.pick", fmt.Sprintf(`{"threadId":%q,"model":"mock-nine","permission":"ask"}`, thread), "mock-nine")
	must("threads.rename", fmt.Sprintf(`{"threadId":%q,"title":"From the phone"}`, thread), "From the phone")
	must("data.set", `{"plugin":"code","key":"defaults/favourites","value":["mock mock-nine"]}`, "")
	must("data.list", `{"plugin":"code","prefix":"defaults/"}`, "mock-nine")
	must("projects.list", `{}`, "")
	must("theme.get", `{}`, "")
	must("files.list", fmt.Sprintf(`{"threadId":%q}`, thread), "")
	must("git.head", fmt.Sprintf(`{"cwd":%q}`, dir), "")
	must("terminal.start", fmt.Sprintf(`{"id":"phone-1","cwd":%q}`, dir), "")
	must("terminal.close", `{"id":"phone-1"}`, "")
}

// userTexts answers the person's messages a thread reads as, by record type: the app's own
// threads.read, which is what the phone's read is compared against.
func userTexts(t *testing.T, h *phoneHub, thread string) map[string]bool {
	t.Helper()
	own := postDoor(t, h.run.URL+"/rpc", h.run.Person, fmt.Sprintf(
		`{"jsonrpc":"2.0","id":9,"method":"threads.read","params":{"thread":%q}}`, thread))
	if got := errorOf(own); got != "" {
		t.Fatalf("the person's threads.read: %s", got)
	}
	result, _ := own["result"].(map[string]any)
	items, _ := result["items"].([]any)
	texts := map[string]bool{}
	for _, item := range items {
		record, _ := item.(map[string]any)
		data, _ := record["data"].(map[string]any)
		if kind, _ := data["type"].(string); kind == "user_message" {
			texts[fmt.Sprint(data["text"])] = true
		}
	}
	return texts
}

// untilUserTexts waits, bounded, for a thread to read as having every text: a provider records a
// turn as its run starts, so the person's own read is asked until the messages land.
func untilUserTexts(t *testing.T, h *phoneHub, thread string, wanted ...string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var texts map[string]bool
	for time.Now().Before(deadline) {
		texts = userTexts(t, h, thread)
		missing := false
		for _, want := range wanted {
			missing = missing || !texts[want]
		}
		if !missing {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the person's thread never had %v: %v", wanted, texts)
}

// TestPhoneReadsAndContinuesAChat proves the routes a device is for: the thread list and its live
// stream, one thread read whole, and a message sent (and steered) into it land in the person's
// thread as the person's own turn.
func TestPhoneReadsAndContinuesAChat(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	conn := h.phone(t, "phone-1", nil)
	thread := phoneThreads(t, h)

	// The list: the person's thread, answered over the phone's door.
	listed := waitCall(t, conn, 2, "threads.list", `{}`)
	if got := errorOf(listed); got != "" {
		t.Fatalf("threads.list: %s", got)
	}
	if !strings.Contains(fmt.Sprint(listed["result"]), thread) {
		t.Fatalf("threads.list has no %s: %v", thread, listed)
	}
	// Its live stream: the snapshot first, then changes, over the same socket.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"jsonrpc":"2.0","id":3,"method":"threads.list","params":{"watch":true}}`)); err != nil {
		t.Fatal(err)
	}
	snapshot, err := readWatch(t, conn, ctx)
	if err != nil {
		t.Fatalf("threads.list watch: %v", err)
	}
	params, _ := snapshot["params"].(map[string]any)
	if snapshot["method"] != "event" || params["event"] != "snapshot" {
		t.Fatalf("threads.list watch: %v", snapshot)
	}

	// One thread read whole: the person's message is in it.
	untilUserTexts(t, h, thread, "first turn")
	read := waitCall(t, conn, 4, "threads.read", fmt.Sprintf(`{"thread":%q}`, thread))
	if got := errorOf(read); got != "" {
		t.Fatalf("threads.read: %s", got)
	}
	if !strings.Contains(fmt.Sprint(read["result"]), "first turn") {
		t.Fatalf("threads.read: %v", read)
	}

	// A message sent into the existing thread, and a steer: both answer with their run.
	sent := waitCall(t, conn, 5, "threads.send", fmt.Sprintf(`{"threadId":%q,"text":"from the phone"}`, thread))
	if got := errorOf(sent); got != "" {
		t.Fatalf("threads.send: %s", got)
	}
	steered := waitCall(t, conn, 6, "threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"and this one"}`, thread))
	if got := errorOf(steered); got != "" {
		t.Fatalf("threads.steer: %s", got)
	}

	// They are the person's turns: the app's own read finds both as user messages in the same
	// thread, not in a phone-only copy.
	untilUserTexts(t, h, thread, "from the phone", "and this one")
}

// tinyPNG is a 1x1 png: the bytes a screenshot's record points at.
const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

// phoneThreadWithAScreenshot starts a thread from the person's door with a screenshot sent with its
// first message, so the provider saves the file beside the message and its own record names it.
func phoneThreadWithAScreenshot(t *testing.T, h *phoneHub) string {
	t.Helper()
	started := postDoor(t, h.run.URL+"/rpc", h.run.Person, fmt.Sprintf(
		`{"jsonrpc":"2.0","id":1,"method":"threads.start","params":{"provider":"mock","cwd":%q,`+
			`"text":"what is this","attachments":[{"name":"shot.png","type":"image/png","data":%q}]}}`,
		t.TempDir(), tinyPNG))
	if answer := errorOf(started); answer != "" {
		t.Fatalf("threads.start with a screenshot: %s", answer)
	}
	result, _ := started["result"].(map[string]any)
	thread, _ := result["thread"].(map[string]any)
	id, _ := thread["id"].(string)
	if id == "" {
		t.Fatalf("threads.start answered no thread: %v", started)
	}
	return id
}

// untilImagePath waits, bounded, for the person's own read to name the image the thread kept: a
// provider records a turn as its run starts, so the message and its file land after the start.
func untilImagePath(t *testing.T, h *phoneHub, thread string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		own := postDoor(t, h.run.URL+"/rpc", h.run.Person, fmt.Sprintf(
			`{"jsonrpc":"2.0","id":9,"method":"threads.read","params":{"thread":%q}}`, thread))
		if got := errorOf(own); got != "" {
			t.Fatalf("the person's threads.read: %s", got)
		}
		result, _ := own["result"].(map[string]any)
		items, _ := result["items"].([]any)
		for _, item := range items {
			record, _ := item.(map[string]any)
			data, _ := record["data"].(map[string]any)
			if kind, _ := data["type"].(string); kind != "user_message" {
				continue
			}
			files, _ := data["attachments"].([]any)
			if len(files) == 0 {
				continue
			}
			image, _ := files[0].(map[string]any)
			if path, _ := image["path"].(string); path != "" {
				return path
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the thread never named the image its message carried")
	return ""
}

// TestADeviceReadsAThreadsImage proves a route a phone may call: the screenshot a person
// sent comes back whole over the phone's door, typed by its bytes, and a path the thread never
// referenced is refused by the providers program itself.
func TestADeviceReadsAThreadsImage(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	conn := h.phone(t, "phone-1", nil)
	thread := phoneThreadWithAScreenshot(t, h)
	path := untilImagePath(t, h, thread)

	served := waitCall(t, conn, 2, "threads.media", fmt.Sprintf(`{"threadId":%q,"path":%q}`, thread, path))
	if got := errorOf(served); got != "" {
		t.Fatalf("threads.media: %s", got)
	}
	result, _ := served["result"].(map[string]any)
	if result["mimeType"] != "image/png" {
		t.Fatalf("threads.media mimeType: %v, want image/png", result["mimeType"])
	}
	if result["data"] != tinyPNG {
		t.Fatalf("threads.media data: %v, want the whole screenshot", result["data"])
	}

	// Never an arbitrary path: one the thread's records do not name is refused by the program.
	unreferenced := waitCall(t, conn, 3, "threads.media", fmt.Sprintf(
		`{"threadId":%q,"path":%q}`, thread, filepath.Join(t.TempDir(), "shot.png")))
	if got := errorOf(unreferenced); !strings.Contains(got, "is not a picture or a film this chat shows") {
		t.Fatalf("an unreferenced path from a phone: %q", got)
	}
}
