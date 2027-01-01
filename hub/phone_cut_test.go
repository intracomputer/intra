package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This version has no phone control: an "on" kept from another one is off and calls nobody, and nothing turns it on.
func TestThisVersionHasNoPhoneControl(t *testing.T) {
	t.Parallel()
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer door.Close()
	called := make(chan struct{}, 1)
	go func() {
		if c, err := door.Accept(); err == nil {
			c.Close()
			called <- struct{}{}
		}
	}()
	at := door.Addr().String()
	bundle, root := testApp(t), t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	if err := os.MkdirAll(filepath.Join(root, "remote"), 0o700); err != nil {
		t.Fatal(err)
	}
	kept := `{"on":true,"accounts":"https://` + at + `","relay":"wss://` + at + `","account":"a@example.com","device":"d1","session":"s1"}`
	for name, body := range map[string]string{"line.json": kept, "line-key": strings.Repeat("ab", 32)} {
		if err := os.WriteFile(filepath.Join(root, "remote", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa"))
	h.waitUp()
	off := func(when string) {
		t.Helper()
		line, _ := h.must("phone.get", `{}`)["line"].(map[string]any)
		if line["state"] != "off" {
			t.Fatalf("%s the line is %v", when, line)
		}
	}
	off("with a kept on,")
	if _, refused := h.press("phone.line", `{"on":true,"accounts":"https://`+at+`","relay":"wss://`+at+`"}`); !strings.Contains(refused, "no phone control") {
		t.Fatalf("turning it on was answered %q", refused)
	}
	off("after that,")
	// No agent is offered the person's other computers, or may name one.
	agent := h.mint(`{"agent":true}`)
	tools := func(method, params string) string {
		t.Helper()
		_, raw := h.send(http.MethodPost, "/mcp", agent, `{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`, nil)
		return string(raw)
	}
	offered := tools("tools/list", `{}`)
	if !strings.Contains(offered, `"threads_list"`) || strings.Contains(offered, "computers_list") || strings.Contains(offered, "A computer of the account") {
		t.Fatalf("an agent is offered %s", offered)
	}
	if said := tools("tools/call", `{"name":"threads_list","arguments":{"computer":"Den"}}`); !strings.Contains(said, "can't be done on another computer") {
		t.Fatalf("naming a computer was answered %s", said)
	}
	if said := tools("tools/call", `{"name":"computers_list","arguments":{}}`); !strings.Contains(said, `"error"`) {
		t.Fatalf("the list of computers was answered %s", said)
	}
	select {
	case <-called:
		t.Fatal("the hub called the service")
	case <-time.After(3 * time.Second):
	}
}
