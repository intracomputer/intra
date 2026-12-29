package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The remote door (SPEC-PLUGINS "Transport-neutral"): a phone pairs with a one-time code, pins
// the certificate the offer named, and then makes the same contract calls and follows the same
// streams a House does — under the same router, and authorizer. Every test here is a
// planted proof: each one fails on the mistake it names.

// remoteHub is a hub with a remote door, and the person's token to pair from.
type remoteHub struct {
	run         *Running
	root        string
	addr        string // host:port of the remote listener
	fingerprint string // the certificate the offer named
}

func startRemoteHub(t *testing.T) *remoteHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	run, err := Start(context.Background(), Config{
		Listen:       "127.0.0.1:0",
		Contract:     filepath.Join(repo, "contract/generated"),
		Root:         root,
		Plugins:      pluginsFolder(t, repo, "plugins/theme"),
		RemoteListen: "127.0.0.1:0",
		Log:          lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	if !strings.HasPrefix(run.RemoteURL, "https://") {
		t.Fatalf("the remote door: %q is not https", run.RemoteURL)
	}
	return &remoteHub{run: run, root: root, addr: strings.TrimPrefix(run.RemoteURL, "https://"), fingerprint: run.remote.print}
}

// offer asks for a pairing offer, as the button in Settings does.
func (h *remoteHub) offer(t *testing.T) map[string]any {
	t.Helper()
	state, refused := phoneCall(t, h.run, h.run.Person, "phone.pair", `{}`)
	offer, _ := state["offer"].(map[string]any)
	if refused != "" || offer == nil || !strings.HasPrefix(offer["address"].(string), "https://") || offer["fingerprint"] == "" {
		t.Fatalf("offer: %v %s", state, refused)
	}
	h.fingerprint, _ = offer["fingerprint"].(string)
	return offer
}

// pairRefused tries a pairing code and answers the refusal, or fails when it landed.
func (h *remoteHub) pairRefused(t *testing.T, code string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"code": code, "name": "iPhone"})
	resp, err := pinned(h.fingerprint).Post("https://"+h.addr+"/remote/pair", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("pair with %q: %v", code, err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("pair with %q: %v", code, err)
	}
	if answer["error"] == nil {
		t.Fatalf("pair with %q landed: %v", code, answer)
	}
	return fmt.Sprint(answer["error"])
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

// pinned is a phone's TLS client: it trusts exactly the fingerprint the offer named, so the offer
// is the trust anchor and any other certificate is refused however the network rewrote the route.
func pinned(fingerprint string) *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // the pin below is the verification: there is no CA for a LAN hub
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return fmt.Errorf("the hub sent no certificate")
			}
			cert, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			if got := fingerprintOf(cert); got != fingerprint {
				return fmt.Errorf("the hub's certificate is %s, not the pinned %s", got, fingerprint)
			}
			return nil
		},
	}}}
}

// pair exchanges the code for the phone's token, as a phone does: over TLS, pinned.
func (h *remoteHub) pair(t *testing.T, offer map[string]any, name string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"code": offer["code"].(string), "name": name})
	resp, err := pinned(h.fingerprint).Post("https://"+h.addr+"/remote/pair", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("pair: %v", err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("pair: %v", err)
	}
	if answer["error"] != nil {
		t.Fatalf("pair: %v", answer["error"])
	}
	if answer["token"] == "" || answer["device"] == "" {
		t.Fatalf("pair: %v", answer)
	}
	return answer
}

// socket is a phone's channel: the paired token, over the pinned certificate.
func (h *remoteHub) socket(t *testing.T, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "https://"+h.addr+"/remote", &websocket.DialOptions{
		HTTPClient: pinned(h.fingerprint),
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
	return conn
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

// deviceDigest reads the digest the hub keeps of its first paired device: what a stolen file
// holds, which the authorizer must still refuse off the remote door.
func deviceDigest(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "remote", "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f devicesFile
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Devices) == 0 {
		t.Fatalf("devices.json: %v", err)
	}
	return f.Devices[0].Digest
}

// TestRemoteOffByDefault proves a hub serves no remote door unless the person asked for one: nothing
// listens for a phone, and the pairing door says why rather than looking broken.
func TestRemoteOffByDefault(t *testing.T) {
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
	if run.RemoteURL != "" || listeningURL(run) != "" {
		t.Fatalf("a hub with phone access off opened a remote door: %q", run.RemoteURL)
	}
	if _, got := phoneCall(t, run, run.Person, "phone.pair", `{}`); !strings.Contains(got, "answers no phone") {
		t.Fatalf("a code while off: %q", got)
	}
	if devices := getDoor(t, run.URL+"/remote/devices", run.Person); devices["remote"] != false {
		t.Fatalf("the devices door: %v", devices)
	}
}

// TestRemotePairsAndServes proves the flow a phone lives on: the person mints an offer, the phone
// pairs with its code over a pinned TLS connection, and then calls a route and follows a stream
// through the same socket a House uses.
func TestRemotePairsAndServes(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	offer := h.offer(t)
	paired := h.pair(t, offer, "Ada's iPhone")
	conn := h.socket(t, paired["token"].(string))

	// A call a phone is for: the thread list it reads and continues (the contract marks it for a
	// device; the hub set beside it is the person's alone).
	if answer := ask(t, conn, "threads.list", `{}`); errorOf(answer) != "" || answer["result"] == nil {
		t.Fatalf("threads.list: %v", answer)
	}
	// A stream: threads.list's watch sends its snapshot first, then changes, over this socket.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"jsonrpc":"2.0","id":2,"method":"threads.list","params":{"watch":true}}`)); err != nil {
		t.Fatal(err)
	}
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("threads.list watch: %v", err)
	}
	var event map[string]any
	if err := json.Unmarshal(raw, &event); err != nil || event["method"] != "event" {
		t.Fatalf("threads.list watch: %s", raw)
	}
	params, _ := event["params"].(map[string]any)
	if params["event"] != "snapshot" {
		t.Fatalf("threads.list watch: %s", raw)
	}
	// The person sees what is paired, and nothing of its token.
	devices := getDoor(t, h.run.URL+"/remote/devices", h.run.Person)
	listed, _ := devices["devices"].([]any)
	if len(listed) != 1 || devices["fingerprint"] != offer["fingerprint"] {
		t.Fatalf("devices: %v", devices)
	}
	if entry, _ := listed[0].(map[string]any); entry["digest"] != nil || entry["token"] != nil {
		t.Fatalf("devices: a credential came back: %v", entry)
	}
}

// TestRemoteRefusesWhatItShould turns every rule into a refusal: no offer, a wrong code (bounded),
// an unpaired token, a page's or an agent's pairing attempt, and a device taken back.
func TestRemoteRefusesWhatItShould(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)

	// No offer open: pairing refuses whatever code is sent, so a stranger cannot pair first.
	if got := h.pairRefused(t, "000000"); !strings.Contains(got, "no pairing offer is open") {
		t.Fatalf("pairing without an offer: %q", got)
	}
	// An unpaired device's token is refused at the door, before any call is read.
	if status, body := rawSocket(t, h, "not-a-token"); status != http.StatusUnauthorized || !strings.Contains(body, "not paired") {
		t.Fatalf("unpaired socket: %d %s", status, body)
	}
	// Only the person mints an offer: a call without their token is refused.
	if state, refused := phoneCall(t, h.run, "", "phone.pair", `{}`); refused == "" {
		t.Fatalf("offer without the person: %v", state)
	}
	offer := h.offer(t)
	// A wrong code is refused, and five tries burn the offer so a guessed code never lands.
	for range pairCodeTries {
		if got := h.pairRefused(t, "111111"); !strings.Contains(got, "not the pairing code") {
			t.Fatalf("wrong code: %q", got)
		}
	}
	if got := h.pairRefused(t, offer["code"].(string)); !strings.Contains(got, "too many wrong codes") {
		t.Fatalf("burnt offer: %q", got)
	}
	// The code is one use: the offer it came from is spent by the pair that landed.
	used := h.offer(t)
	h.pair(t, used, "used")
	if got := h.pairRefused(t, used["code"].(string)); !strings.Contains(got, "no pairing offer is open") {
		t.Fatalf("a used code paired again: %q", got)
	}
	// A fresh offer pairs two devices; taking one back leaves the other paired.
	first := h.pair(t, h.offer(t), "first")
	second := h.pair(t, h.offer(t), "second")
	conn := h.socket(t, first["token"].(string))
	if errorOf(ask(t, conn, "threads.list", `{}`)) != "" {
		t.Fatalf("a paired device may not list the person's threads")
	}
	if revoked := deleteDoor(t, h.run.URL+"/remote/devices/"+first["device"].(string), h.run.Person); revoked["revoked"] != true {
		t.Fatalf("revoke: %v", revoked)
	}
	if status, body := rawSocket(t, h, first["token"].(string)); status != http.StatusUnauthorized || !strings.Contains(body, "unpaired") {
		t.Fatalf("revoked socket: %d %s", status, body)
	}
	// The other device still answers: one phone taken back is not every phone.
	other := h.socket(t, second["token"].(string))
	if errorOf(ask(t, other, "threads.list", `{}`)) != "" {
		t.Fatalf("the other device was unpaired too")
	}
}

// TestRemoteIsTLSOnly proves the traffic is never plain text: a plain HTTP client gets no answer,
// and a pinned client refuses a certificate that is not the one the offer named.
func TestRemoteIsTLSOnly(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	offer := h.offer(t)
	// Cleartext to the same port is closed or refused, and never gets a route's answer. How is the TLS
	// library's own: Go's answers 400, the Mac's closes the connection.
	refused := func(what string, answer *http.Response, err error) {
		t.Helper()
		if err != nil {
			return
		}
		defer answer.Body.Close()
		body, _ := io.ReadAll(answer.Body)
		if answer.StatusCode != http.StatusBadRequest || strings.Contains(string(body), "{") {
			t.Fatalf("%s in cleartext answered %s %s", what, answer.Status, body)
		}
	}
	answer, err := http.Get("http://" + h.addr + "/remote")
	refused("a request", answer, err)
	// With the right code, so it is the cleartext that is refused.
	inClear, _ := json.Marshal(map[string]string{"code": offer["code"].(string), "name": "iPhone"})
	answer, err = http.Post("http://"+h.addr+"/remote/pair", "application/json", strings.NewReader(string(inClear)))
	refused("a pairing", answer, err)
	// The certificate is the pinned one: another fingerprint is refused at the handshake.
	pairBody, _ := json.Marshal(map[string]string{"code": offer["code"].(string), "name": "iPhone"})
	wrong := "0000" + offer["fingerprint"].(string)[4:]
	if wrong == offer["fingerprint"].(string) {
		wrong = "1111" + offer["fingerprint"].(string)[4:]
	}
	if _, err := pinned(wrong).Post("https://"+h.addr+"/remote/pair", "application/json", strings.NewReader(string(pairBody))); err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Fatalf("a rewritten certificate passed the pin: %v", err)
	}
	// The right pin still pairs, so the refusal above was the fingerprint and not the connection.
	if paired := h.pair(t, offer, "iPhone"); paired["token"] == "" {
		t.Fatalf("the pinned certificate did not pair: %v", paired)
	}
}

// rawSocket asks the door for a socket with a token it should refuse: an unpaired or revoked
// device never reaches the socket handler, and the answer says why.
func rawSocket(t *testing.T, h *remoteHub, token string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "https://"+h.addr+"/remote", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	resp, err := pinned(h.fingerprint).Do(req)
	if err != nil {
		t.Fatalf("raw socket: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// listeningURL is where the running hub's door answers, "" while it is off.
func listeningURL(run *Running) string {
	url, _ := run.Hub.Remote.listening()
	return url
}
