package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// What hub/blood/trust/README.md lists and no other test proved. Each test starts the hub's binary
// and knows only its command line, its files and its doors, so any hub can stand in for the Go one:
// INTRA_HUB_PROGRAM names it. Each fails when the check it is named for is taken out.

// hubProgram is the hub as it ships.
func hubProgram(t *testing.T) string { return built(t, "INTRA_HUB_PROGRAM") }

// built is a program scripts/hub-tests.sh made and names in env.
func built(t *testing.T, env string) string {
	t.Helper()
	path := os.Getenv(env)
	if path == "" {
		t.Fatalf("%s names no program: scripts/hub-tests.sh builds them and runs these tests", env)
	}
	return path
}

type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

type hubProcess struct {
	t    *testing.T
	root string
	pid  int
	addr address
	log  *lockedLog
	done chan struct{}
	// The browser of the app its bundle is in, when that app has one.
	browser string
}

// launchHub starts the hub's binary on root from the app bundle, with umask 0: a mode it does not ask
// for itself shows. It waits for no answer.
func launchHub(t *testing.T, bin, root, bundle string, args ...string) *hubProcess {
	t.Helper()
	h := &hubProcess{t: t, root: root, log: &lockedLog{}, done: make(chan struct{})}
	if app, _, in := strings.Cut(bundle, "/Resources/"); in {
		h.browser = browserIn(t, app)
	}
	// TEST_LAUNCHED: it is one the app launched, which is written down before it runs, or the hub may have looked already.
	args = append([]string{"-c", `umask 000; [ -z "$TEST_LAUNCHED" ] || printf %s $$ > "$2/hub.launched"; exec "$0" "$@"`, bin, "--root", root, "--listen", "127.0.0.1:0", "--seed", bundle}, args...)
	cmd := exec.Command("/bin/sh", args...)
	cmd.Stdout, cmd.Stderr = h.log, h.log
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h.pid = cmd.Process.Pid
	go func() { _ = cmd.Wait(); close(h.done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-h.done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-h.done
		}
	})
	return h
}

func (h *hubProcess) waitUp() *hubProcess {
	h.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		raw, err := os.ReadFile(filepath.Join(h.root, "hub"))
		if err == nil && json.Unmarshal(raw, &h.addr) == nil && h.addr.URL != "" {
			return h
		}
		select {
		case <-h.done:
			h.t.Fatalf("the hub ended:\n%s", h.log)
		default:
		}
	}
	h.t.Fatalf("the hub did not come up:\n%s", h.log)
	return nil
}

func startHub(t *testing.T, args ...string) *hubProcess {
	t.Helper()
	bundle := testApp(t)
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	return launchHub(t, hubProgram(t), t.TempDir(), filepath.Join(bundle, "aaaaaaa"), args...).waitUp()
}

// testApp is where a test's app keeps its bundles, by the path the kernel says of what runs from it.
func testApp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "Test.app/Contents/Resources")
}

// browserIn puts a browser in a test's app: this very program, which knows by INTRA_TEST_PRESS that it is one. The hub takes
// a yes from the browser of its own app alone, so the test presses through one as the window does.
func browserIn(t *testing.T, app string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	browser := filepath.Join(app, "MacOS/Test")
	if _, err := os.Stat(browser); err == nil {
		return browser
	}
	if err := os.MkdirAll(filepath.Dir(browser), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/cp", cloneFlag(), self, browser).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return browser
}

// press is one call as the window makes it: from the browser's own process, with the person's token.
func (h *hubProcess) press(method, params string) (map[string]any, string) {
	h.t.Helper()
	cmd := exec.Command(h.browser)
	cmd.Env = append(os.Environ(), "INTRA_TEST_PRESS="+h.addr.URL)
	cmd.Stdin = strings.NewReader(h.addr.Token + "\n" + rpcBody(method, params))
	out, err := cmd.Output()
	if err != nil {
		h.t.Fatalf("press %s: %v", method, err)
	}
	return parted(h.t, string(out))
}

func (h *hubProcess) mustPress(method, params string) map[string]any {
	h.t.Helper()
	out, refused := h.press(method, params)
	if refused != "" {
		h.t.Fatalf("%s: %s", method, refused)
	}
	return out
}

// pressOnce is that browser's whole life.
func pressOnce(hub string) {
	said, _ := io.ReadAll(os.Stdin)
	token, body, _ := strings.Cut(string(said), "\n")
	req, _ := http.NewRequest(http.MethodPost, hub+"/rpc", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(os.Stdout, resp.Body)
}

// asBrowser is where a stand-in shell is reached through the browser of the hub's app: its own process listens, as the
// real one's does.
func (h *hubProcess) asBrowser(shell string) (address string, quit func()) {
	h.t.Helper()
	cmd := exec.Command(h.browser)
	cmd.Env = append(os.Environ(), "INTRA_TEST_LISTEN="+shell)
	// It ends when its input does.
	input, err := cmd.StdinPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	quit = sync.OnceFunc(func() {
		_ = input.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	h.t.Cleanup(quit)
	address, err = bufio.NewReader(out).ReadString('\n')
	if err != nil {
		h.t.Fatalf("the stand-in browser: %v", err)
	}
	return strings.TrimSpace(address), quit
}

func listenAsBrowser(shell string) {
	target, err := url.Parse(shell)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	fmt.Println("http://" + listener.Addr().String())
	_ = http.Serve(listener, httputil.NewSingleHostReverseProxy(target))
}

// What attaches is what the hub calls as the browser, so the browser of its app alone is attached.
func TestOnlyTheBrowserItselfAttaches(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	served := httptest.NewServer(&stubShell{})
	t.Cleanup(served.Close)
	attach := func(base string) string { return fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, base) }
	for _, how := range []func(string, string) (map[string]any, string){
		func(method, params string) (map[string]any, string) { return h.call(h.addr.Token, method, params) },
		h.press,
	} {
		if _, refused := how("program.attach", attach(served.URL)); !strings.Contains(refused, "only the browser of this hub's own app may be attached") {
			t.Errorf("not the browser, and attached: %q", refused)
		}
	}
	own, _ := h.asBrowser(served.URL)
	if _, refused := h.call(h.addr.Token, "program.attach", attach(own)); strings.Contains(refused, "may be attached") {
		t.Errorf("the browser itself: %q", refused)
	}
}

// A yes is a press. Whoever has the person's token can read, but the routes that say yes for them, open a way in or bring in
// what another browser keeps answer the browser of the hub's own app alone.
func TestAYesTakesAPressInTheBrowser(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	for method, params := range map[string]string{
		"phone.pair": `{}`, "phone.set": `{"enabled":true}`, "mcpservers.resolve-request": `{"id":"r1","decision":"allow"}`,
		"providers.install":             `{"provider":"no-such","confirmed":true}`,
		"browser-native.download-retry": `{"id":"7"}`,
		"threads.app-yes":               `{"threadId":"t1","rowId":"i1","text":"Move it"}`,
	} {
		if _, refused := h.call(h.addr.Token, method, params); !strings.Contains(refused, "only a press on its button in Intra may") {
			t.Errorf("%s with the token alone: %q", method, refused)
		}
		if _, refused := h.press(method, params); strings.Contains(refused, "only a press") {
			t.Errorf("%s pressed: %q", method, refused)
		}
	}
}

// A plug-in's program has its token from the hub that starts it. Nobody is handed one at a door.
func TestNoDoorHandsOutAPluginsToken(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	for _, body := range []string{`{"plugin":"agents"}`, `{"plugin":"browser"}`, `{"plugin":"page"}`} {
		if status, said := h.send(http.MethodPost, "/mcp/token", h.addr.Token, body, nil); !strings.Contains(said, "-32602") || strings.Contains(said, `"token":`) {
			t.Errorf("%s: %d", body, status)
		}
	}
}

// The private window answers the browser's own window alone. Whoever else has the person's token is answered as if there were none.
func TestThePrivateWindowAnswersTheWindowAlone(t *testing.T) {
	t.Parallel()
	bundle := testApp(t)
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	seed := filepath.Join(bundle, "aaaaaaa")
	_ = os.Mkdir(filepath.Join(seed, "plugins/browser"), 0o755)
	for _, file := range []string{"contract.json", "browser-program"} {
		if out, err := exec.Command("/bin/cp", "-c", "../plugins/browser/"+file, filepath.Join(seed, "plugins/browser", file)).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	// Without the plug-ins it works with, which are not here.
	_ = os.WriteFile(filepath.Join(seed, "plugins/browser/plugin.json"), []byte(`{"name":"Browser","uses":{"routes":["browser@0","browser-native@0","data@0"]},"provides":["browser@0"],"programs":{"routes":{"command":["./browser-program"],"warm":true}},"permissions":["browser.read","browser.control"]}`), 0o644)
	h := launchHub(t, hubProgram(t), t.TempDir(), seed).waitUp()
	routes := []string{}
	files, _ := filepath.Glob("../contract/routes/browser-native/browser-native.*.json")
	for _, file := range files {
		routes = append(routes, "browser."+strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "browser-native."), ".json"))
	}
	stub := &stubShell{tabProfile: "private"}
	stub.set, _ = json.Marshal(map[string]any{"set": "browser", "version": "0", "routes": routes})
	served := httptest.NewServer(stub)
	own, _ := h.asBrowser(served.URL)
	h.must("program.attach", fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, own))
	t.Cleanup(served.CloseClientConnections)
	defer func() {
		if t.Failed() {
			t.Logf("the hub:\n%s", h.log)
		}
	}()
	// The browser's program answers once it runs, and until then the browser itself.
	waitFor(t, "Browser's program", func() bool { _, refused := h.press("browser.agent-activity", `{}`); return refused == "" })
	lists := func(out map[string]any) bool {
		raw, _ := json.Marshal(out["tabs"])
		return strings.Contains(string(raw), `"7"`)
	}
	waitFor(t, "the window sees its private tab", func() bool { out, _ := h.press("browser.tabs", `{"private":true}`); return lists(out) })
	for _, params := range []string{`{"private":true}`, `{"private":false,"private":true}`, `{"priv\u0061te":true}`} {
		out, refused := h.call(h.addr.Token, "browser.tabs", params)
		if lists(out) || refused != "" && !strings.Contains(refused, "-32602") {
			t.Errorf("browser.tabs %s: %v %q", params, out, refused)
		}
	}
	if out, refused := h.call(h.addr.Token, "browser-native.tabs", `{}`); lists(out) || !strings.Contains(refused, "only a press") {
		t.Errorf("browser-native.tabs: %v %q", out, refused)
	}
	if out, refused := h.press("browser-native.tabs", `{}`); !lists(out) {
		t.Errorf("the window's own browser-native.tabs: %v %q", out, refused)
	}
	if _, refused := h.call(h.addr.Token, "browser.close", `{"tabs":["7"],"private":true}`); !strings.Contains(refused, "no such tab") {
		t.Errorf("browser.close: %q", refused)
	}
}

// send makes one request at a door and answers its status and body.
func (h *hubProcess) send(method, path, token, body string, headers map[string]string) (int, string) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, h.addr.URL+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Errorf("%s %s: %v", method, path, err)
		return 0, ""
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func rpcBody(method, params string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)
}

// call is one route call: its result, or its error with the code in front.
func (h *hubProcess) call(token, method, params string) (map[string]any, string) {
	h.t.Helper()
	_, raw := h.send(http.MethodPost, "/rpc", token, rpcBody(method, params), nil)
	return parted(h.t, raw)
}

// Some calls of the browser's native half are the person's alone, refused to the program that serves the browser too: its
// settings, passwords, permissions, and clearing what it kept. Which they are is read from that refusal, and what each does
// from its contract, so nobody keeps a second list: one that does more than read takes a press.
func TestWhatChangesThePersonsSettingsTakesAPress(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	agent := h.mint(`{"agent":true}`)
	files, _ := filepath.Glob("../contract/routes/browser-native/browser-native.*.json")
	changes := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var route struct{ Name, Access string }
		if err := json.Unmarshal(raw, &route); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if _, refused := h.call(agent, route.Name, `{}`); !strings.Contains(refused, "only the person may") {
			continue
		}
		if route.Access == "read" {
			continue
		}
		changes++
		if _, refused := h.call(h.addr.Token, route.Name, `{}`); !strings.Contains(refused, "only a press on its button in Intra may") {
			t.Errorf("%s changes what is the person's alone, and answers their token alone: %q", route.Name, refused)
		}
	}
	if changes == 0 {
		t.Fatal("no call that changes the person's settings was found")
	}
}

func parted(t *testing.T, raw string) (map[string]any, string) {
	t.Helper()
	var answer struct {
		Result map[string]any
		Error  *struct {
			Code    int
			Message string
		}
	}
	if err := json.Unmarshal([]byte(raw), &answer); err != nil {
		t.Errorf("not an answer: %q", raw)
		return nil, "unreadable"
	}
	if answer.Error != nil {
		return nil, fmt.Sprintf("%d %s", answer.Error.Code, answer.Error.Message)
	}
	return answer.Result, ""
}

func (h *hubProcess) must(method, params string) map[string]any {
	h.t.Helper()
	out, refused := h.call(h.addr.Token, method, params)
	if refused != "" {
		h.t.Fatalf("%s: %s", method, refused)
	}
	return out
}

func (h *hubProcess) mint(body string) string {
	h.t.Helper()
	_, raw := h.send(http.MethodPost, "/mcp/token", h.addr.Token, body, nil)
	var out struct{ Token string }
	if json.Unmarshal([]byte(raw), &out) != nil || out.Token == "" {
		h.t.Fatalf("no token for %s: %s", body, raw)
	}
	return out.Token
}

// phone is what a phone knows: the address and the certificate the offer named, then its token.
type phone struct {
	t               *testing.T
	address, print  string
	code, id, token string
}

func (h *hubProcess) offer() phone {
	h.t.Helper()
	state := h.mustPress("phone.pair", `{}`)
	offer, _ := state["offer"].(map[string]any)
	if offer == nil {
		h.t.Fatalf("no offer: %v", state)
	}
	return phone{t: h.t, address: offer["address"].(string), print: offer["fingerprint"].(string), code: offer["code"].(string)}
}

func (p phone) post(body string) map[string]any {
	p.t.Helper()
	resp, err := pinned(p.print).Post(p.address+"/remote/pair", "application/json", strings.NewReader(body))
	if err != nil {
		p.t.Fatalf("pair: %v", err)
	}
	defer resp.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		p.t.Fatalf("pair: %v", err)
	}
	return answer
}

func (p phone) pair(name string) phone {
	p.t.Helper()
	body, _ := json.Marshal(map[string]string{"code": p.code, "name": name})
	answer := p.post(string(body))
	p.token, _ = answer["token"].(string)
	p.id, _ = answer["device"].(string)
	if p.token == "" || p.id == "" {
		p.t.Fatalf("pair: %v", answer)
	}
	return p
}

func (p phone) dial(headers map[string]string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	header := http.Header{"Authorization": {"Bearer " + p.token}}
	for name, value := range headers {
		header.Set(name, value)
	}
	conn, _, err := websocket.Dial(ctx, p.address+"/remote", &websocket.DialOptions{HTTPClient: pinned(p.print), HTTPHeader: header})
	if err == nil {
		p.t.Cleanup(func() { _ = conn.CloseNow() })
	}
	return conn, err
}

// Nothing the hub keeps can be read by another account of this Mac, even under an umask that takes
// nothing away: every file it writes is the person's alone, and so is every folder.
func TestWhatTheHubKeepsIsThePersonsAlone(t *testing.T) {
	t.Parallel()
	h := startHub(t, "--remote-listen", "127.0.0.1:0")
	h.offer().pair("iPhone")
	h.must("mcpservers.add", `{"name":"Linear","kind":"remote","url":"https://mcp.example/mcp","auth":"bearer"}`)
	seen := map[string]bool{}
	err := filepath.WalkDir(h.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(h.root, path)
		// A bundle's files are what the app ships, open to read; its folder keeps others out.
		if strings.Count(rel, "/") > 0 && strings.HasPrefix(rel, "plugins/") {
			return fs.SkipDir
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if rel != "." && info.Mode()&fs.ModeSymlink == 0 && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is %v", rel, info.Mode())
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"hub", "hub.lock", "mcpservers.json", "remote", "remote/devices.json", "remote/remote-key.pem"} {
		if !seen[name] {
			t.Errorf("%s was not there to check", name)
		}
	}
}

// Grants others may read, as an older hub or a copy may leave them, are the person's alone once the hub is up.
func TestGrantsOthersCouldReadAreMadePrivate(t *testing.T) {
	t.Parallel()
	bundle, root := testApp(t), t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	grants := filepath.Join(root, "grants.json")
	if err := os.WriteFile(grants, []byte(`{"studio":["data.read"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa")).waitUp()
	if info, err := os.Stat(grants); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("grants.json: %v (%v)", info, err)
	}
}

// Neither the hub's log nor what it answers carries a credential: not the person's token, the app's
// key, an agent's token, a phone's token or its digest, a pairing code, or a server's key.
func TestNoCredentialReachesTheLog(t *testing.T) {
	t.Parallel()
	h := startHub(t, "--remote-listen", "127.0.0.1:0")
	agent := h.mint(`{"agent":true}`)
	first := h.offer()
	first.post(`{"code":"nope","name":"iPhone"}`)
	paired := first.pair("iPhone")
	server := h.must("mcpservers.add", `{"name":"Linear","kind":"remote","url":"https://mcp.example/mcp","auth":"bearer"}`)["server"].(map[string]any)
	connected := h.must("mcpservers.connect-key", fmt.Sprintf(`{"serverId":%q,"key":"key-made-by-this-test"}`, server["id"]))
	if _, refused := h.call(agent, "mcpservers.connect-key", `{"serverId":"x","key":"key-made-by-this-test"}`); refused == "" {
		t.Error("an agent connected a server")
	}
	h.send(http.MethodPost, "/rpc", "token-nobody-has", rpcBody("theme.get", `{}`), nil)
	// No screen shows the words of a refusal, so the log has them: once, and nothing of what was sent.
	for range 2 {
		if _, refused := h.call(h.addr.Token, "mcpservers.connect-key", `{"serverId":"x","key":"key-made-by-this-test"}`); refused == "" {
			t.Error("a server nobody added was connected")
		}
	}
	words := `hub: mcpservers.connect-key refused: "no such MCP server or account"`
	waitFor(t, "the log has the hub's words", func() bool { return strings.Contains(h.log.String(), words) })
	if n := strings.Count(h.log.String(), words); n != 1 {
		t.Errorf("the log says it %d times", n)
	}
	raw, _ := os.ReadFile(filepath.Join(h.root, "remote", "devices.json"))
	digest := regexp.MustCompile(`[0-9a-f]{64}`).FindString(string(raw))
	if digest == "" || digest == paired.token || strings.Contains(string(raw), paired.token) {
		t.Fatalf("devices.json keeps more than a digest, or none: %s", raw)
	}
	_, devices := h.send(http.MethodGet, "/remote/devices", h.addr.Token, "", nil)
	told := map[string]string{
		"the log": h.log.String(), "the devices": devices, "the connected server": fmt.Sprint(connected),
		"the servers": fmt.Sprint(h.must("mcpservers.list", `{}`)), "phone access": fmt.Sprint(h.must("phone.get", `{}`)),
	}
	for where, text := range told {
		for what, secret := range map[string]string{
			"the person's token": h.addr.Token, "an agent's token": agent, "a phone's token": paired.token,
			"a phone's digest": digest, "a pairing code": first.code, "a server's key": "key-made-by-this-test", "an unknown token": "token-nobody-has",
		} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %s", where, what)
			}
		}
	}
}

// A web page of another site cannot open the hub's socket, even in a browser that would send the
// person's cookie with it.
func TestTheSocketRefusesAnotherSitesPage(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	dial := func(origin string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, _, err := websocket.Dial(ctx, h.addr.URL+"/socket", &websocket.DialOptions{HTTPHeader: http.Header{
			"Origin": {origin}, "Cookie": {"intra-session=" + h.addr.Token},
		}})
		if err == nil {
			_ = conn.CloseNow()
		}
		return err
	}
	for _, origin := range []string{"https://evil.example", "http://127.0.0.1.evil.example", "null", "http://127.0.0.1:1"} {
		if dial(origin) == nil {
			t.Errorf("a page of %s opened the socket", origin)
		}
	}
	if err := dial(h.addr.URL); err != nil {
		t.Errorf("the hub's own page: %v", err)
	}
}

// A page whose own name was led to this Mac says that name, and a frame cut off from its site says no
// origin: no door answers either, whatever token it holds.
func TestNoDoorAnswersAPageLedHere(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	ask := func(method, path, host, origin string) int {
		body := ""
		if path == "/rpc" {
			body = rpcBody("programs.list", "{}")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, method, h.addr.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+h.addr.Token)
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(h.addr.URL, "http://"))
	for _, door := range [][2]string{{"POST", "/rpc"}, {"POST", "/mcp"}, {"GET", "/socket"}, {"GET", "/files/demo/a"}, {"GET", "/remote/devices"}, {"GET", "/health"}, {"GET", "/"}} {
		for _, led := range [][2]string{{"evil.example:" + port, ""}, {"127.0.0.1.evil.example:" + port, "http://127.0.0.1.evil.example:" + port}, {"0.0.0.0:" + port, ""}, {"", "null"}} {
			if status := ask(door[0], door[1], led[0], led[1]); status != http.StatusForbidden {
				t.Errorf("%s %s as %q from %q: %d", door[0], door[1], led[0], led[1], status)
			}
		}
	}
	for _, own := range []string{"", "localhost:" + port} {
		if status := ask("POST", "/rpc", own, ""); status != http.StatusOK {
			t.Errorf("this Mac's own name %q: %d", own, status)
		}
	}
}

// The network door speaks TLS 1.3 and nothing older, with the certificate the offer named.
func TestTheRemoteDoorRefusesOldTLS(t *testing.T) {
	t.Parallel()
	h := startHub(t, "--remote-listen", "127.0.0.1:0")
	at := strings.TrimPrefix(h.offer().address, "https://")
	shake := func(newest uint16) (uint16, error) {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", at, &tls.Config{InsecureSkipVerify: true, MaxVersion: newest})
		if err != nil {
			return 0, err
		}
		defer conn.Close()
		return conn.ConnectionState().Version, nil
	}
	if version, err := shake(tls.VersionTLS12); err == nil {
		t.Fatalf("the door spoke %s", tls.VersionName(version))
	}
	if version, err := shake(tls.VersionTLS13); err != nil || version != tls.VersionTLS13 {
		t.Fatalf("TLS 1.3: %s %v", tls.VersionName(version), err)
	}
}

// A phone is a phone whatever it puts on the wire: the person's cookie, sent beside its token,
// opens no route a phone may not call.
func TestAPhoneCannotPassForTheApp(t *testing.T) {
	t.Parallel()
	h := startHub(t, "--remote-listen", "127.0.0.1:0")
	p := h.offer().pair("iPhone")
	conn, err := p.dial(map[string]string{"Cookie": "intra-session=" + h.addr.Token, "X-Intra-Delegate": "made-up"})
	if err != nil {
		t.Fatal(err)
	}
	if got := errorOf(ask(t, conn, "theme.get", `{}`)); !strings.Contains(got, "marked for a device") {
		t.Errorf("theme.get: %q", got)
	}
	// The person's own token is this Mac's: the network door does not know it.
	person := p
	person.token = h.addr.Token
	if _, err := person.dial(nil); err == nil {
		t.Error("the person's token opened the network door")
	}
}

// What a stranger on the network may send is bounded, and the name a phone gives itself is one short
// line of text wherever it is read, the log among them.
func TestWhatAPhoneSendsToPairIsBounded(t *testing.T) {
	t.Parallel()
	h := startHub(t, "--remote-listen", "127.0.0.1:0")
	p := h.offer()
	long, _ := json.Marshal(map[string]string{"name": strings.Repeat("a", 8<<10), "code": p.code})
	if answer := p.post(string(long)); answer["error"] == nil {
		t.Errorf("an 8 KiB request paired: %v", answer)
	}
	for _, body := range []string{fmt.Sprintf(`{"code":%q,"name":" \n\t "}`, p.code), fmt.Sprintf(`{"code":%q}`, p.code), `[]`, ``} {
		if answer := p.post(body); answer["error"] == nil {
			t.Errorf("%q paired: %v", body, answer)
		}
	}
	p.pair("My\nphone\x1b[31m\u0000 " + strings.Repeat("x", 100))
	devices, _ := h.must("phone.get", `{}`)["devices"].([]any)
	if len(devices) != 1 {
		t.Fatalf("devices: %v", devices)
	}
	name, _ := devices[0].(map[string]any)["name"].(string)
	if !strings.HasPrefix(name, "My phone [31m xxx") || len(name) != 64 {
		t.Errorf("the phone is called %q (%d bytes)", name, len(name))
	}
	if strings.ContainsAny(h.log.String(), "\x1b\x00") {
		t.Error("a phone's name put control bytes in the log")
	}
}

// A certificate that cannot be read is never quietly replaced: every paired phone pinned it, so the
// hub says so, keeps both files as they are and opens no network door.
func TestAnUnreadableCertificateIsNotReplaced(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"remote-cert.pem", "remote-key.pem"} {
		for _, gone := range []bool{false, true} {
			bundle, root := testApp(t), t.TempDir()
			bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
			seed := filepath.Join(bundle, "aaaaaaa")
			first := launchHub(t, hubProgram(t), root, seed, "--remote-listen", "127.0.0.1:0").waitUp()
			first.stop()
			path := filepath.Join(root, "remote", broken)
			if gone {
				_ = os.Remove(path)
			} else if err := os.WriteFile(path, []byte("not a certificate"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := folderBytes(t, filepath.Join(root, "remote"))
			next := launchHub(t, hubProgram(t), root, seed, "--remote-listen", "127.0.0.1:0")
			select {
			case <-next.done:
			case <-time.After(20 * time.Second):
				t.Errorf("%s (gone: %v): the hub serves", broken, gone)
			}
			if !strings.Contains(next.log.String(), "this Mac's certificate for phones is unreadable") {
				t.Errorf("%s (gone: %v): the hub said:\n%s", broken, gone, next.log)
			}
			if after := folderBytes(t, filepath.Join(root, "remote")); after != before {
				t.Errorf("%s (gone: %v): the files changed:\n%s\n%s", broken, gone, before, after)
			}
		}
	}
}

func (h *hubProcess) stop() {
	h.t.Helper()
	raw, _ := exec.Command("/usr/bin/pgrep", "-f", "--", "--root "+h.root+" ").Output()
	for _, pid := range strings.Fields(string(raw)) {
		var n int
		if _, err := fmt.Sscan(pid, &n); err == nil {
			_ = syscall.Kill(n, syscall.SIGTERM)
		}
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(h.root, "hub")); os.IsNotExist(err) {
			select {
			case <-h.done:
				return
			default:
			}
		}
	}
	h.t.Fatalf("the hub did not stop:\n%s", h.log)
}

func folderBytes(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		raw, _ := os.ReadFile(filepath.Join(dir, entry.Name()))
		fmt.Fprintf(&all, "%s %x\n", entry.Name(), sha256.Sum256(raw))
	}
	return all.String()
}

// Who is paired is never lost in silence: a file that cannot be read is kept
// aside byte for byte, and the hub starts trusting nobody it named.
func TestUnreadableTrustFilesAreKeptAside(t *testing.T) {
	t.Parallel()
	bundle, root := testApp(t), t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	const broken = `{"devices": [{"id": "device-1", "dig`
	_ = os.MkdirAll(filepath.Join(root, "remote"), 0o700)
	files := []string{"remote/devices.json"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa"), "--remote-listen", "127.0.0.1:0").waitUp()
	for _, name := range files {
		aside, _ := filepath.Glob(filepath.Join(root, name+".corrupt-*"))
		if len(aside) != 1 {
			t.Errorf("%s: kept aside as %v", name, aside)
			continue
		}
		if raw, _ := os.ReadFile(aside[0]); string(raw) != broken {
			t.Errorf("%s was changed: %q", name, raw)
		}
	}
	if devices, _ := h.must("phone.get", `{}`)["devices"].([]any); len(devices) != 0 {
		t.Errorf("paired: %v", devices)
	}
}

// A picture of the web is fetched over https and kept: with its server gone it shows from the disk, and one that was never
// fetched does not. The server is this test's own, and curl is told to trust its certificate by curl's own variable.
func TestAPictureShowsAgainWithoutTheNetwork(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	asked := make(chan string, 8)
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		_, _ = w.Write(png)
	}))
	defer web.Close()
	trusted := filepath.Join(t.TempDir(), "web.pem")
	if err := os.WriteFile(trusted, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: web.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CURL_CA_BUNDLE", trusted)
	h := startHub(t)
	params := fmt.Sprintf(`{"url":%q}`, web.URL+"/tide.png")
	first := h.must("picture.fetch", params)
	path, _ := first["path"].(string)
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, png) || first["cached"] != false || first["contentType"] != "image/png" {
		t.Fatalf("the first time: %v %v", first, err)
	}
	web.Close()
	if again := h.must("picture.fetch", params); again["path"] != path || again["cached"] != true {
		t.Errorf("without the network: %v", again)
	}
	if _, refused := h.call(h.addr.Token, "picture.fetch", fmt.Sprintf(`{"url":%q}`, web.URL+"/other.png")); !strings.HasPrefix(refused, "-32004") {
		t.Errorf("one never fetched, without the network: %q", refused)
	}
	if len(asked) != 1 {
		t.Errorf("the server was asked %d times", len(asked))
	}
}

// The connected servers are the person's: an agent may ask for a change and do nothing else to them.
func TestAnAgentOnlyAsksAboutTheConnectedServers(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	agent := h.mint(`{"agent":true}`)
	for _, method := range []string{"list", "add", "update", "remove", "set-enabled", "add-account", "remove-account", "rename-account", "set-active-account",
		"connect-key", "disconnect-account", "connect-oauth-start", "connect-oauth-poll", "connect-oauth-cancel", "resolve-request", "hand-over"} {
		if _, refused := h.call(agent, "mcpservers."+method, `{}`); !strings.HasPrefix(refused, "-32003") {
			t.Errorf("mcpservers.%s for an agent: %q", method, refused)
		}
	}
	if _, refused := h.call(agent, "mcpservers.request", `{"action":"remove","serverId":"x"}`); refused != "" {
		t.Errorf("mcpservers.request for an agent: %q", refused)
	}
}

// A sign-in's return address answers only the browser that left with its state, and the code it brings
// is worth nothing without the verifier, which only the hub has.
func TestASignInReturnsOnlyWithItsState(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var posted url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		here := "http://" + r.Host
		w.Header().Set("content-type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/.well-known/oauth-authorization-server"):
			fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q}`, here+"/authorize", here+"/token", here+"/register")
		case r.URL.Path == "/register":
			fmt.Fprint(w, `{"client_id":"client"}`)
		case r.URL.Path == "/token":
			_ = r.ParseForm()
			mu.Lock()
			posted = r.PostForm
			mu.Unlock()
			fmt.Fprint(w, `{"access_token":"made-by-this-test"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	h := startHub(t)
	added := h.must("mcpservers.add", fmt.Sprintf(`{"name":"CRM","kind":"remote","url":%q,"auth":"oauth"}`, server.URL+"/mcp"))["server"].(map[string]any)
	started := h.must("mcpservers.connect-oauth-start", fmt.Sprintf(`{"serverId":%q}`, added["id"]))
	leaving, _ := url.Parse(started["authorizeUrl"].(string))
	query := leaving.Query()
	if len(query.Get("state")) < 22 || query.Get("code_challenge_method") != "S256" || query.Get("code_challenge") == "" {
		t.Fatalf("the sign-in leaves with %v", query)
	}
	poll := func() any {
		return h.must("mcpservers.connect-oauth-poll", fmt.Sprintf(`{"flowId":%q}`, started["flowId"]))["status"]
	}
	for _, state := range []string{"", "guessed", query.Get("state")[1:]} {
		if status, _ := h.send(http.MethodGet, "/mcp/oauth/callback?code=stolen&state="+url.QueryEscape(state), "", "", nil); status != http.StatusNotFound {
			t.Errorf("state %q: %d", state, status)
		}
	}
	if status := poll(); status != "pending" {
		t.Errorf("after guessed states: %v", status)
	}
	if status, _ := h.send(http.MethodGet, "/mcp/oauth/callback?code=real&state="+url.QueryEscape(query.Get("state")), "", "", nil); status != http.StatusOK {
		t.Errorf("the right state: %d", status)
	}
	if status := poll(); status != "done" {
		t.Errorf("after the right state: %v", status)
	}
	mu.Lock()
	defer mu.Unlock()
	proof := sha256.Sum256([]byte(posted.Get("code_verifier")))
	if posted.Get("code") != "real" || base64.RawURLEncoding.EncodeToString(proof[:]) != query.Get("code_challenge") {
		t.Errorf("exchanged %v for challenge %s", posted, query.Get("code_challenge"))
	}
}

// scriptPlugin adds a plug-in whose program is a shell script that leaves its environment in a file:
// proof that it ran, and of what it was given.
func scriptPlugin(t *testing.T, bundle, ran string) string {
	t.Helper()
	dir := filepath.Join(bundle, "plugins", "probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh\n/usr/bin/env > '"+ran+".tmp' && /bin/cat > '"+ran+".input' && /bin/mv '"+ran+".tmp' '"+ran+"'\nexec /bin/sleep 60\n"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"Probe","provides":["git@0"],"programs":{"routes":{"command":["./run.sh"],"warm":true}}}`), 0o644)
	return dir
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if done() {
			return
		}
	}
	t.Fatalf("not in time: %s", what)
}

// A plug-in with a library that is not signed never runs, and one that passed is checked again once
// that library is another. The library needs no exec bit: it is loaded, not started.
func TestAPluginWithAnUnsignedLibraryNeverRuns(t *testing.T) {
	t.Parallel()
	bundle, root, ran := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "ran")
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	seed := filepath.Join(bundle, "aaaaaaa")
	dir := scriptPlugin(t, seed, ran)
	self, _ := os.Executable()
	signed, _ := os.ReadFile(self)
	unsigned := filepath.Join(t.TempDir(), "unsigned")
	_ = os.WriteFile(unsigned, signed, 0o644)
	if out, err := exec.Command("/usr/bin/codesign", "--remove-signature", unsigned).CombinedOutput(); err != nil {
		t.Fatalf("unsign: %v %s", err, out)
	}
	stripped, _ := os.ReadFile(unsigned)
	if err := os.WriteFile(filepath.Join(dir, "lib.dylib"), signed, 0o644); err != nil {
		t.Fatal(err)
	}
	h := launchHub(t, hubProgram(t), root, seed).waitUp()
	waitFor(t, "the signed plug-in runs", func() bool { return isFile(ran) })
	h.stop()

	_ = os.Remove(ran)
	served := filepath.Join(root, "plugins", "aaaaaaa", "plugins", "probe", "lib.dylib")
	_ = os.WriteFile(served+".new", stripped, 0o644)
	if err := os.Rename(served+".new", served); err != nil {
		t.Fatal(err)
	}
	h = launchHub(t, hubProgram(t), root, seed).waitUp()
	waitFor(t, "the hub refuses the plug-in", func() bool { return strings.Contains(h.log.String(), "not signed by the hub's signer") })
	if isFile(ran) {
		t.Fatal("a plug-in with an unsigned library ran")
	}
}

// A hub hands over to a newer one and back to the older without the app noticing: the same address,
// the same token, the phones still paired. No program is given what one hub tells the next.
func TestAHubHandsOverAndBack(t *testing.T) {
	t.Parallel()
	bundle, root, ran := testApp(t), t.TempDir(), filepath.Join(t.TempDir(), "ran")
	next := os.Getenv("INTRA_HUB_NEXT")
	if next == "" {
		next = hubProgram(t)
	}
	for i, v := range []struct{ sha, hub string }{{"aaaaaaa", hubProgram(t)}, {"bbbbbbb", next}, {"ccccccc", hubProgram(t)}} {
		bundleFolder(t, bundle, v.sha, int64(i+1), map[string]string{"page": v.sha})
		dir := filepath.Join(bundle, v.sha)
		raw, err := os.ReadFile(v.hub)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "hub"), raw, 0o755)
		scriptPlugin(t, dir, ran)
		_ = os.WriteFile(filepath.Join(dir, "digests.json"), []byte(fmt.Sprintf(`{"engine":%q,"plugins":{}}`, v.sha)), 0o644)
	}
	h := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa"), "--remote-listen", "127.0.0.1:0").waitUp()
	t.Cleanup(func() { h.stopAll() })
	before := h.addr
	h.offer().pair("iPhone")
	page := func() string {
		_, body := h.send(http.MethodGet, "/files/page/index.html", h.addr.Token, "", nil)
		return body
	}
	deliveries := filepath.Join(root, "plugins")
	for _, sha := range []string{"bbbbbbb", "ccccccc"} {
		waitFor(t, "the program runs", func() bool { return isFile(ran) })
		_ = os.Remove(ran)
		if out, err := exec.Command("/bin/cp", "-Rc", filepath.Join(bundle, sha), filepath.Join(deliveries, sha)).CombinedOutput(); err != nil {
			t.Fatalf("deliver: %v %s", err, out)
		}
		link := filepath.Join(deliveries, ".flip")
		_ = os.Symlink(sha, link)
		if err := os.Rename(link, filepath.Join(deliveries, "current")); err != nil {
			t.Fatal(err)
		}
		waitFor(t, sha+" serves", func() bool {
			client := http.Client{Timeout: time.Second}
			resp, err := client.Get(before.URL + "/files/page/index.html")
			if err != nil {
				return false
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			return string(body) == sha && isFile(filepath.Join(root, "hub"))
		})
		h.waitUpAgain()
		if h.addr.URL != before.URL || h.addr.Token != before.Token {
			t.Fatalf("%s moved the app's hub: %s, same token: %v", sha, h.addr.URL, h.addr.Token == before.Token)
		}
		if got := page(); got != sha {
			t.Fatalf("serving %q, want %s", got, sha)
		}
		if devices, _ := h.must("phone.get", `{}`)["devices"].([]any); len(devices) != 1 {
			t.Fatalf("%s: paired phones: %v", sha, devices)
		}
	}
	waitFor(t, "the last hub's program runs", func() bool { return isFile(ran) })
	env, _ := os.ReadFile(ran)
	// Its token comes on its input, not in its environment.
	token, _ := os.ReadFile(ran + ".input")
	if len(token) < 32 || strings.Contains(string(env), string(token)) || string(token) == before.Token {
		t.Fatalf("the program's token: %d bytes, in its environment: %v", len(token), strings.Contains(string(env), string(token)))
	}
	for _, line := range strings.Split(string(env), "\n") {
		if strings.HasPrefix(line, "INTRA_HUB_PERSON") || strings.HasPrefix(line, "INTRA_HUB_LISTENER") || strings.Contains(line, before.Token) {
			t.Error("a program was given what one hub tells the next")
		}
	}
}

func (h *hubProcess) waitUpAgain() {
	h.t.Helper()
	waitFor(h.t, "the next hub's address", func() bool {
		raw, err := os.ReadFile(filepath.Join(h.root, "hub"))
		return err == nil && json.Unmarshal(raw, &h.addr) == nil
	})
}

// stopAll ends the hubs that took over: they are nobody's children.
func (h *hubProcess) stopAll() {
	raw, _ := exec.Command("/usr/bin/pgrep", "-f", "--", "--root "+h.root+" ").Output()
	for _, pid := range strings.Fields(string(raw)) {
		var n int
		if _, err := fmt.Sscan(pid, &n); err == nil {
			_ = syscall.Kill(n, syscall.SIGTERM)
		}
	}
	waitFor(h.t, "the hubs end", func() bool {
		return exec.Command("/usr/bin/pgrep", "-f", "--", "--root "+h.root+" ").Run() != nil
	})
}

// A bundle names its version folder and lists its files: neither can name a place outside the
// deliveries.
func TestABundleStaysInItsFolder(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"../../escaped 5", "aaaaaaa/../../escaped 5", "current 5", "AAAAAAA 5", "aaaaaaa"} {
		bundle, root := t.TempDir(), filepath.Join(t.TempDir(), "in", "root")
		bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
		seed := filepath.Join(bundle, "aaaaaaa")
		_ = os.WriteFile(filepath.Join(seed, "version"), []byte(version+"\n"), 0o644)
		h := launchHub(t, hubProgram(t), root, seed)
		select {
		case <-h.done:
		case <-time.After(20 * time.Second):
			t.Errorf("version %q is served", version)
		}
		if left, _ := os.ReadDir(filepath.Join(root, "plugins")); len(left) != 0 {
			t.Errorf("version %q left %v", version, left)
		}
	}

	base := t.TempDir()
	prev, next, victim := filepath.Join(base, "prev"), filepath.Join(base, "next"), filepath.Join(base, "victim")
	for _, dir := range []string{prev, next} {
		_ = os.MkdirAll(dir, 0o755)
	}
	_ = os.WriteFile(filepath.Join(prev, "data"), []byte("planted"), 0o644)
	_ = os.WriteFile(victim, []byte("kept"), 0o644)
	sum := sha256.Sum256([]byte("planted"))
	for dir, listed := range map[string]string{prev: "data", next: "../victim"} {
		f, _ := os.Create(filepath.Join(dir, filesList))
		zipped := gzip.NewWriter(f)
		fmt.Fprintf(zipped, "%x  %s\n", sum, listed)
		_ = zipped.Close()
		_ = f.Close()
	}
	if out, err := exec.Command(hubProgram(t), "share", prev, next).CombinedOutput(); err != nil {
		t.Fatalf("share: %v %s", err, out)
	}
	if raw, _ := os.ReadFile(victim); string(raw) != "kept" {
		t.Errorf("a listed path outside the bundle was replaced: %q", raw)
	}
}

// mcpClient is a client of `intra mcp`, which a shell started for this test on that root.
type mcpClient struct {
	t     *testing.T
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
}

func startIntraMCP(t *testing.T, root string) *mcpClient {
	t.Helper()
	command := os.Getenv("INTRA_CLI_PROGRAM")
	if command == "" {
		t.Skip("needs the hub in Blood, and INTRA_CLI_PROGRAM to name its command")
	}
	c := &mcpClient{t: t, cmd: exec.Command(command, "mcp"), lines: make(chan string, 64)}
	c.cmd.Env = append(os.Environ(), "INTRA_ROOT="+root)
	in, err := c.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.in = in
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.cmd.Process.Kill(); _ = c.cmd.Wait() })
	go func() {
		for all := bufio.NewReader(out); ; {
			line, err := all.ReadString('\n')
			if err != nil {
				return
			}
			c.lines <- line
		}
	}()
	return c
}

func (c *mcpClient) hear() string {
	c.t.Helper()
	select {
	case line := <-c.lines:
		return line
	case <-time.After(20 * time.Second):
		c.t.Fatal("intra mcp said nothing")
		return ""
	}
}

func (c *mcpClient) ask(line string) string {
	c.t.Helper()
	_, _ = io.WriteString(c.in, line+"\n")
	return c.hear()
}

// The token of `intra mcp` ends with it, also when it is killed and can say nothing.
func TestTheTokenOfAKilledIntraMCPEnds(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	// Between the two, to see the token: each connection as it is, ended with either side.
	between, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = between.Close() })
	seen := &lockedLog{}
	go func() {
		for {
			near, err := between.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp", strings.TrimPrefix(h.addr.URL, "http://"))
			if err != nil {
				_ = near.Close()
				return
			}
			end := func() { _ = near.Close(); _ = far.Close() }
			go func() { defer end(); _, _ = io.Copy(far, near) }()
			go func() { defer end(); _, _ = io.Copy(io.MultiWriter(near, seen), far) }()
		}
	}()
	root := t.TempDir()
	raw, _ := json.Marshal(address{URL: "http://" + between.Addr().String(), Token: h.addr.Token})
	if err := os.WriteFile(filepath.Join(root, "hub"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c := startIntraMCP(t, root)
	_, _ = io.WriteString(c.in, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`+"\n")
	c.hear()
	if said := c.ask(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(said, `"theme_get"`) {
		t.Fatalf("tools: %s", said)
	}
	found := regexp.MustCompile(`"token":"([0-9a-f]{64})"`).FindAllStringSubmatch(seen.String(), -1)
	if len(found) != 1 {
		t.Fatalf("%d tokens were handed out", len(found))
	}
	token := found[0][1]
	if _, refused := h.call(token, "theme.get", `{}`); refused != "" {
		t.Fatalf("while it runs: %s", refused)
	}
	_ = c.cmd.Process.Kill()
	refused := ""
	for deadline := time.Now().Add(10 * time.Second); refused == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		_, refused = h.call(token, "theme.get", `{}`)
	}
	if !strings.Contains(refused, "unknown token") {
		t.Fatalf("after it was killed: %q", refused)
	}
}
