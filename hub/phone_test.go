package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Phone access (SPEC-PLUGINS, the person's phone): Settings' one switch, the pairing offer and
// the paired phones. Every test here is a planted proof: each one fails on the mistake it names.

// phoneHub is a hub whose phone access is off and whose door, when turned on, listens on a
// loopback port: nothing here binds anything but this machine.
func phoneHub(t *testing.T, root string) *Running {
	t.Helper()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen:        "127.0.0.1:0",
		Contract:      filepath.Join(repo, "contract/generated"),
		Root:          root,
		Plugins:       pluginsFolder(t, repo, "plugins/theme"),
		RemoteDefault: "127.0.0.1:0",
		Log:           lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return run
}

// phoneCall is one call as the person, over the hub's own wire, answering the result or the
// error message.
func phoneCall(t *testing.T, run *Running, token, method, params string) (map[string]any, string) {
	t.Helper()
	body, rerr := browserCallHeaders(t, run, token, method, params, nil)
	if rerr != "" {
		return nil, rerr
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%s: %s (%v)", method, body, err)
	}
	return out, ""
}

// doorURL is the address a phone opens, without the scheme the answer carries.
func doorURL(t *testing.T, state map[string]any) string {
	t.Helper()
	address, _ := state["address"].(string)
	if !strings.HasPrefix(address, "https://") {
		t.Fatalf("a phone access state with no https address: %v", state)
	}
	return strings.TrimPrefix(address, "https://")
}

// pinPair pairs a phone with the offer phone.pair answered, as a phone does: over TLS, pinned to
// the fingerprint the offer named.
func pinPair(t *testing.T, state map[string]any, name string) map[string]any {
	t.Helper()
	offer, _ := state["offer"].(map[string]any)
	if offer == nil {
		t.Fatalf("no offer: %v", state)
	}
	body, _ := json.Marshal(map[string]string{"code": offer["code"].(string), "name": name})
	resp, err := pinned(state["fingerprint"].(string)).Post("https://"+doorURL(t, state)+"/remote/pair", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("pair: %v", err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("pair: %v", err)
	}
	if answer["token"] == "" || answer["device"] == "" {
		t.Fatalf("pair: %v", answer)
	}
	return answer
}

// phoneSocket opens a paired phone's channel: its token over the pinned certificate.
func phoneSocket(t *testing.T, state map[string]any, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "https://"+doorURL(t, state)+"/remote", &websocket.DialOptions{
		HTTPClient: pinned(state["fingerprint"].(string)),
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
	return conn
}

// TestPhoneStaysOffUntilThePersonTurnsItOn proves the whole switch through the hub's own wire:
// a hub is not on the network by being started, turning it on opens the door now, and turning it
// off closes it now — the port stops answering and a paired phone's open socket dies with it.
func TestPhoneStaysOffUntilThePersonTurnsItOn(t *testing.T) {
	t.Parallel()
	run := phoneHub(t, t.TempDir())

	// Off is the default: nothing listens, and both the switch and the offer door say so.
	state, rerr := phoneCall(t, run, run.Person, "phone.get", `{}`)
	if rerr != "" || state["enabled"] != false || state["address"] != "" {
		t.Fatalf("phone access starts off: %v %s", state, rerr)
	}
	if devices, _ := state["devices"].([]any); len(devices) != 0 {
		t.Fatalf("a fresh hub has phones paired: %v", state)
	}
	if got := errorOf(postDoor(t, run.URL+"/rpc", run.Person, `{"jsonrpc":"2.0","id":1,"method":"phone.pair","params":{}}`)); !strings.Contains(got, "answers no phone") {
		t.Fatalf("a code while off: %q", got)
	}

	// On opens the door at once, at the machine's own address, with the certificate to pin.
	state, rerr = phoneCall(t, run, run.Person, "phone.set", `{"enabled":true}`)
	if rerr != "" || state["enabled"] != true {
		t.Fatalf("phone.set on: %v %s", state, rerr)
	}
	if got, _ := run.Hub.Remote.listening(); got == "" {
		t.Fatal("phone.set on left the door closed")
	}
	if fingerprint, _ := state["fingerprint"].(string); len(fingerprint) != 64 {
		t.Fatalf("the certificate's fingerprint: %q", fingerprint)
	}
	if !strings.HasPrefix(doorURL(t, state), "127.0.0.1:") {
		t.Fatalf("the door answers outside this machine: %v", state)
	}

	// A phone pairs and holds a socket; turning phone access off ends that socket at once.
	state, rerr = phoneCall(t, run, run.Person, "phone.pair", `{}`)
	if rerr != "" {
		t.Fatalf("phone.pair: %s", rerr)
	}
	offer, _ := state["offer"].(map[string]any)
	if offer == nil || len(offer["code"].(string)) != pairCodeLength {
		t.Fatalf("the offer: %v", state)
	}
	if left, _ := offer["expiresInMs"].(float64); left <= 0 || left > float64(pairCodeLife.Milliseconds()) {
		t.Fatalf("the offer's time left: %v", offer)
	}
	paired := pinPair(t, state, "iPhone")
	conn := phoneSocket(t, state, paired["token"].(string))
	if answer := ask(t, conn, "threads.list", `{}`); errorOf(answer) != "" {
		t.Fatalf("a paired phone's call: %v", answer)
	}
	closed := doorURL(t, state)
	if _, rerr := phoneCall(t, run, run.Person, "phone.set", `{"enabled":false}`); rerr != "" {
		t.Fatalf("phone.set off: %s", rerr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err == nil {
		t.Fatal("a phone's open socket survived phone access off")
	}
	if _, err := net.DialTimeout("tcp", closed, 2*time.Second); err == nil {
		t.Fatalf("%s answered after phone access was turned off", closed)
	}
	if state, _ := phoneCall(t, run, run.Person, "phone.get", `{}`); state["enabled"] != false || state["address"] != "" {
		t.Fatalf("phone.get after off: %v", state)
	}
}

// TestPhoneChoiceIsTheAppsNextStart proves the saved choice: the app's next hub opens the same
// door without a flag, with the same certificate, and the phone paired before the restart is
// still paired.
func TestPhoneChoiceIsTheAppsNextStart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	run := phoneHub(t, root)
	state, rerr := phoneCall(t, run, run.Person, "phone.set", `{"enabled":true}`)
	if rerr != "" || state["enabled"] != true {
		t.Fatalf("phone.set on: %v %s", state, rerr)
	}
	state, _ = phoneCall(t, run, run.Person, "phone.pair", `{}`)
	paired := pinPair(t, state, "iPhone")
	if paired["device"] == "" {
		t.Fatalf("pairing: %v", paired)
	}
	digest := deviceDigest(t, root)
	fingerprint := state["fingerprint"].(string)
	run.Close()

	next := phoneHub(t, root)
	if next.RemoteURL == "" || listeningURL(next) == "" {
		t.Fatalf("the saved choice left the door closed: %q", next.RemoteURL)
	}
	again, rerr := phoneCall(t, next, next.Person, "phone.get", `{}`)
	if rerr != "" || again["enabled"] != true || again["fingerprint"] != fingerprint {
		t.Fatalf("the next hub's phone state: %v %s", again, rerr)
	}
	if devices, _ := again["devices"].([]any); len(devices) != 1 {
		t.Fatalf("the restart lost the paired phone: %v", again)
	}
	if holder, err := next.book.Holder(digest); err != nil || !holder.Device {
		t.Fatalf("the paired phone's token after the restart: %+v %v", holder, err)
	}
}

// TestPhoneUnpairsOnePhone proves unpairing: the phone's connection ends and its token stops
// opening the door at once, the list forgets only that phone, and the other one stays.
func TestPhoneUnpairsOnePhone(t *testing.T) {
	t.Parallel()
	run := phoneHub(t, t.TempDir())
	if _, rerr := phoneCall(t, run, run.Person, "phone.set", `{"enabled":true}`); rerr != "" {
		t.Fatalf("phone.set on: %s", rerr)
	}
	state, _ := phoneCall(t, run, run.Person, "phone.pair", `{}`)
	first := pinPair(t, state, "iPhone")
	state, _ = phoneCall(t, run, run.Person, "phone.pair", `{}`)
	second := pinPair(t, state, "iPad")
	if devices, _ := state["devices"].([]any); len(devices) != 1 {
		t.Fatalf("before the second pair: %v", state)
	}
	gone := phoneSocket(t, state, first["token"].(string))
	state, rerr := phoneCall(t, run, run.Person, "phone.unpair", fmt.Sprintf(`{"id":%q}`, first["device"]))
	if rerr != "" {
		t.Fatalf("phone.unpair: %s", rerr)
	}
	devices, _ := state["devices"].([]any)
	if len(devices) != 1 || devices[0].(map[string]any)["id"] != second["device"] {
		t.Fatalf("after unpairing one: %v", state)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, answer, err := gone.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("a revoked phone's connection is still open: %s %v", answer, err)
	}
	if _, _, err := websocket.Dial(ctx, "https://"+doorURL(t, state)+"/remote", &websocket.DialOptions{
		HTTPClient: pinned(state["fingerprint"].(string)),
		HTTPHeader: http.Header{"Authorization": {"Bearer " + first["token"].(string)}},
	}); err == nil {
		t.Fatal("a revoked phone's token still opened the door")
	}
	if answer := ask(t, phoneSocket(t, state, second["token"].(string)), "threads.list", `{}`); errorOf(answer) != "" {
		t.Fatalf("the phone still paired: %v", answer)
	}
	// Unpairing an id that was never paired answers nothing and takes nothing.
	if _, rerr := phoneCall(t, run, run.Person, "phone.unpair", `{"id":"device-nobody"}`); rerr != "" {
		t.Fatalf("phone.unpair a stranger: %s", rerr)
	}
}
