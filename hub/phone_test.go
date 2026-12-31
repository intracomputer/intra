package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A phone as the hub's door has it: a connection the line hands over as that phone's. How one is let in, and what goes over the line,
// is proved by its own client: ui/webline/test/road.test.js and web/test/road.test.js.

type phoneHub struct {
	run  *Running
	root string
}

// pairPhones writes them where the hub keeps who is paired, before it starts.
func pairPhones(t *testing.T, root string, ids ...string) {
	t.Helper()
	type device struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		CreatedMs int64  `json:"createdMs"`
		Key       string `json:"key"`
	}
	var all struct {
		Devices []device `json:"devices"`
	}
	for i, id := range ids {
		all.Devices = append(all.Devices, device{id, "Chrome on Android", 1766000000000, strings.Repeat(string(rune('A'+i)), 42) + "A"})
	}
	raw, _ := json.Marshal(all)
	if err := os.MkdirAll(filepath.Join(root, "remote"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "remote", "devices.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// startPhoneHub is a hub an app runs with its own plug-ins, and two phones paired: phone-1 and phone-2.
func startPhoneHub(t *testing.T) *phoneHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	pairPhones(t, root, "phone-1", "phone-2")
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  pluginsFolder(t, repo, "plugins/theme", "plugins/code", "plugins/files", "plugins/git", "plugins/terminal"),
		Log:      lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &phoneHub{run: run, root: root}
}

// phone opens this phone's channel, with what else it may put on the wire.
func (h *phoneHub) phone(t *testing.T, id string, headers http.Header) *websocket.Conn {
	t.Helper()
	at, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer at.Close()
	if err := h.run.line.tell(hubAsk{"op": "phone", "id": id, "port": at.Addr().(*net.TCPAddr).Port}, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "http://127.0.0.1/remote", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return at.Accept() }}},
		HTTPHeader: headers,
	})
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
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

func postDoor(t *testing.T, url, token, body string) map[string]any {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	return answer
}

func getDoor(t *testing.T, url, token string) map[string]any {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	return answer
}

func deleteDoor(t *testing.T, url, token string) map[string]any {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	return answer
}

// ask sends one call over the socket and answers its first message.
func ask(t *testing.T, conn *websocket.Conn, method, params string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	msg := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)
	if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var answer map[string]any
	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatalf("%s: %v (%s)", method, err, raw)
	}
	return answer
}

func errorOf(answer map[string]any) string {
	if err, ok := answer["error"].(map[string]any); ok {
		return fmt.Sprint(err["message"])
	}
	return ""
}

// TestAHubStartsWithoutPhones proves a hub answers no phone until the person turns that on, and says so.
func TestAHubStartsWithoutPhones(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: t.TempDir(), Plugins: pluginsFolder(t, repo, "plugins/theme"), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	state, refused := phoneCall(t, run, run.Person, "phone.get", `{}`)
	if refused != "" || fmt.Sprint(state["devices"], state["line"]) != "[] <nil>" {
		t.Fatalf("a fresh hub: %v %s", state, refused)
	}
	if devices := getDoor(t, run.URL+"/remote/devices", run.Person); devices["remote"] != false {
		t.Fatalf("the devices door: %v", devices)
	}
}

// TestUnpairingEndsOnePhone proves a phone taken back may call nothing more, on a connection it has too, and that the other one stays: at
// the door the intra command uses, and by the button in Settings. That its line ends with it is ui/webline/test/road.test.js's.
func TestUnpairingEndsOnePhone(t *testing.T) {
	t.Parallel()
	h := startPhoneHub(t)
	gone, stays := h.phone(t, "phone-1", nil), h.phone(t, "phone-2", nil)
	if got := errorOf(ask(t, gone, "threads.list", `{}`)); got != "" {
		t.Fatalf("a paired phone: %s", got)
	}
	if revoked := deleteDoor(t, h.run.URL+"/remote/devices/phone-1", h.run.Person); revoked["revoked"] != true {
		t.Fatalf("unpair: %v", revoked)
	}
	if got := errorOf(ask(t, gone, "threads.list", `{}`)); got == "" {
		t.Fatal("an unpaired phone still lists the chats")
	}
	if got := errorOf(ask(t, stays, "threads.list", `{}`)); got != "" {
		t.Fatalf("the phone still paired: %s", got)
	}
	state, refused := phoneCall(t, h.run, h.run.Person, "phone.unpair", `{"id":"phone-2"}`)
	if devices, _ := state["devices"].([]any); refused != "" || len(devices) != 0 {
		t.Fatalf("after both are unpaired: %v %s", state, refused)
	}
	// One that was never paired answers as it is, and takes nothing.
	if _, refused := phoneCall(t, h.run, h.run.Person, "phone.unpair", `{"id":"device-nobody"}`); refused != "" {
		t.Fatalf("unpairing a stranger: %s", refused)
	}
}
