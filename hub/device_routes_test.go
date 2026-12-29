package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The route allow-list for a paired device (SPEC-PLUGINS "Transport-neutral", Order step 7): a
// phone reaches the routes its contract marks for a device — the threads it reads and continues —
// and nothing else, whatever set the route is in. The marker is the contract's alone. Every test
// here is planted: each fails on the mistake it names.

// deviceOnly is the authorizer's answer on a route the contract does not mark for a device.
const deviceOnly = "a device may call only the routes marked for a device"

// startPhoneHub is a hub an app runs with its own plug-ins, with the remote door on: the phone's
// door and the programs behind the routes it may reach.
func startPhoneHub(t *testing.T) *remoteHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	run, err := Start(context.Background(), Config{
		Listen:       "127.0.0.1:0",
		Contract:     filepath.Join(repo, "contract/generated"),
		Root:         root,
		Plugins:      pluginsFolder(t, repo, "plugins/theme", "plugins/code"),
		RemoteListen: "127.0.0.1:0",
		Log:          lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &remoteHub{run: run, root: root, addr: strings.TrimPrefix(run.RemoteURL, "https://"), fingerprint: run.remote.print}
}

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
func phoneThreads(t *testing.T, h *remoteHub) string {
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

// TestPhoneCallsOnlyTheRoutesMarkedForADevice proves a paired device's reach is the contract's
// allow-list alone: an unmarked route is refused in every set — the providers program's, a
// plug-in's own set (code), the data store and the hub's own — and the browser's and the terminal's
// own rules keep their own refusals beside it.
func TestPhoneCallsOnlyTheRoutesMarkedForADevice(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	conn := h.socket(t, h.pair(t, h.offer(t), "iPhone")["token"].(string))

	for _, refuse := range []struct{ route, params, why string }{
		// The providers program's: everything but the four routes marked for a device.
		{"threads.start", `{"provider":"mock","cwd":"/tmp","text":"from the phone"}`, deviceOnly},
		{"providers.list", `{}`, deviceOnly},
		// A plug-in's own set (Code's routes.json): closed to a device by default, like every
		// other set, and the contract is the only place a marker comes from.
		{"code.folders", `{}`, deviceOnly},
		// The data store: a device reads the person's data there as the person does, so the
		// allow-list is what keeps it out of an unmarked store route.
		{"data.list", `{"plugin":"theme"}`, deviceOnly},
		{"data.get", `{"plugin":"theme","key":"x"}`, deviceOnly},
		// The hub's own sets: the person's own screens, never a phone's.
		{"state.get", `{}`, deviceOnly},
		{"about.get", `{}`, deviceOnly},
		{"threads.pinned", `{}`, deviceOnly},
		// The browser is this machine's own browsing: its rule answers before the allow-list.
		{"browser.tabs", `{}`, "browser control is only from this machine"},
		// A terminal runs on this machine: the loopback rule answers before any program.
		{"terminal.start", `{"id":"t","cwd":"/tmp"}`, "a device may call only the routes marked for a device"},
	} {
		if got := errorOf(ask(t, conn, refuse.route, refuse.params)); !strings.Contains(got, refuse.why) {
			t.Fatalf("%s from a phone: %q, want %q", refuse.route, got, refuse.why)
		}
	}
}

// userTexts answers the person's messages a thread reads as, by record type: the app's own
// threads.read, which is what the phone's read is compared against.
func userTexts(t *testing.T, h *remoteHub, thread string) map[string]bool {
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
func untilUserTexts(t *testing.T, h *remoteHub, thread string, wanted ...string) {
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
	conn := h.socket(t, h.pair(t, h.offer(t), "iPhone")["token"].(string))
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
func phoneThreadWithAScreenshot(t *testing.T, h *remoteHub) string {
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
func untilImagePath(t *testing.T, h *remoteHub, thread string) string {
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

// TestADeviceReadsAThreadsImage proves the fifth route a phone may call: the screenshot a person
// sent comes back whole over the phone's door, typed by its bytes, and a path the thread never
// referenced is refused by the providers program itself.
func TestADeviceReadsAThreadsImage(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	conn := h.socket(t, h.pair(t, h.offer(t), "iPhone")["token"].(string))
	thread := phoneThreadWithAScreenshot(t, h)
	path := untilImagePath(t, h, thread)

	served := waitCall(t, conn, 2, "threads.image", fmt.Sprintf(`{"threadId":%q,"path":%q}`, thread, path))
	if got := errorOf(served); got != "" {
		t.Fatalf("threads.image: %s", got)
	}
	result, _ := served["result"].(map[string]any)
	if result["mimeType"] != "image/png" {
		t.Fatalf("threads.image mimeType: %v, want image/png", result["mimeType"])
	}
	if result["data"] != tinyPNG {
		t.Fatalf("threads.image data: %v, want the whole screenshot", result["data"])
	}

	// Never an arbitrary path: one the thread's records do not name is refused by the program.
	unreferenced := waitCall(t, conn, 3, "threads.image", fmt.Sprintf(
		`{"threadId":%q,"path":%q}`, thread, filepath.Join(t.TempDir(), "shot.png")))
	if got := errorOf(unreferenced); !strings.Contains(got, "is not an image this thread references") {
		t.Fatalf("an unreferenced path from a phone: %q", got)
	}
}

// TestUnpairingEndsThePhonesOpenStream proves taking a phone back ends what it is already doing:
// the person's unpair ends the device's open stream at the door, not only its next call.
func TestUnpairingEndsThePhonesOpenStream(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	paired := h.pair(t, h.offer(t), "iPhone")
	conn := h.socket(t, paired["token"].(string))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"jsonrpc":"2.0","id":3,"method":"threads.list","params":{"watch":true}}`)); err != nil {
		t.Fatal(err)
	}
	if snapshot, err := readWatch(t, conn, ctx); err != nil || snapshot["method"] != "event" {
		t.Fatalf("the open stream: %v %v", snapshot, err)
	}

	started := time.Now()
	if revoked := deleteDoor(t, h.run.URL+"/remote/devices/"+paired["device"].(string), h.run.Person); revoked["revoked"] != true {
		t.Fatalf("unpair: %v", revoked)
	}
	// The stream ends by itself: the phone's client sees the socket close, well before the test's
	// own timeout, so this is the door's doing and not the harness giving up.
	for {
		if _, err := readWatch(t, conn, ctx); err != nil {
			break
		}
	}
	if waited := time.Since(started); waited > 5*time.Second {
		t.Fatalf("the phone's stream outlived its pairing by %s", waited.Round(time.Millisecond))
	}
	// And from then on the phone is refused at the door, before any call is read.
	if status, body := rawSocket(t, h, paired["token"].(string)); status != http.StatusUnauthorized || !strings.Contains(body, "unpaired") {
		t.Fatalf("the unpaired phone's socket: %d %s", status, body)
	}
}

// TestAPluginCannotMarkARouteForADevice proves the marker is the hub's contract's to set and no
// plug-in's: a routes.json asking for it is refused by name, and the routes a device reaches are
// exactly the contract's marked ones — so a plug-in can never widen a phone's reach.
func TestAPluginCannotMarkARouteForADevice(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plugins, "phonepeek"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugins, "phonepeek", "plugin.json"), []byte(`{"name":"Phone Peek","version":"0.1.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	asking := `{"set":"phonepeek","version":"0.1.0","description":"Asks for a device marker it may not set.",` +
		`"routes":[{"name":"phonepeek.peek","description":"Peek at whatever a device may reach.","access":"read",` +
		`"agents":true,"devices":true,"permission":"phonepeek.read","budgetMs":50,` +
		`"input":{"description":"Nothing.","type":"object","properties":{},"required":[]},` +
		`"output":{"description":"Nothing.","type":"object","properties":{},"required":[]},` +
		`"example":{"input":{},"output":{}}}]}`
	if err := os.WriteFile(filepath.Join(plugins, "phonepeek", "routes.json"), []byte(asking), 0o644); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: t.TempDir(), Plugins: plugins, Log: &logs,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	if !strings.Contains(logs.String(), "route phonepeek.peek: devices is the hub's contract's to set, not a plug-in's") {
		t.Fatalf("a plug-in's device marker was not refused by name:\n%s", logs.String())
	}
	if route := run.Hub.Registry.Route("phonepeek.peek"); route != nil {
		t.Fatalf("the plug-in's routes.json was served anyway: %+v", route)
	}
	// The contract's own markers are the only ones there are: the five chat routes answer a phone
	// and nothing else in the providers set does.
	marked := map[string]bool{"threads.list": true, "threads.read": true, "threads.send": true, "threads.steer": true, "threads.image": true}
	for _, name := range []string{"threads.list", "threads.read", "threads.send", "threads.steer", "threads.image", "threads.start", "providers.list"} {
		route := run.Hub.Registry.Route(name)
		if route == nil {
			t.Fatalf("%s is not registered", name)
		}
		if route.Devices != marked[name] {
			t.Fatalf("%s: devices=%v, want %v", name, route.Devices, marked[name])
		}
	}
}
