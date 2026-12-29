package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// When the shipped hub ends by itself, and what it is made of. Each starts the hub's binary, as
// trust_doors_test.go does; INTRA_HUB_PROGRAM names another.

// behindBrowser is a stand-in shell as the hub sees it: it is gone once it is closed.
type behindBrowser struct{ Close func() }

func attachShell(t *testing.T, h *hubProcess) behindBrowser {
	t.Helper()
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var env envelope
		_ = json.NewDecoder(r.Body).Decode(&env)
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"sets":[{"set":"browser","version":"0","routes":["tab.list"]}]}}`, env.ID)
	}))
	t.Cleanup(served.Close)
	own, quit := h.asBrowser(served.URL)
	h.must("program.attach", fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, own))
	return behindBrowser{Close: quit}
}

func (h *hubProcess) endsWithin(d time.Duration) bool {
	select {
	case <-h.done:
		return true
	case <-time.After(d):
		return false
	}
}

// The hub quits once the shell that said it quits is gone, not while it still answers.
func TestTheHubQuitsWithItsShell(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	app := attachShell(t, h)
	h.must("program.detach", `{"name":"shell"}`)
	if h.endsWithin(700 * time.Millisecond) {
		t.Fatalf("the hub quit while its shell still ran:\n%s", h.log)
	}
	app.Close()
	if !h.endsWithin(10 * time.Second) {
		t.Fatalf("the hub outlived its shell:\n%s", h.log)
	}
	if _, err := os.Stat(filepath.Join(h.root, "hub")); err == nil {
		t.Error("the address of a hub that ended is still there")
	}
}

// A shell that crashes says nothing, and its hub serves the next; so does one whose quit was taken back.
func TestTheHubStaysForTheNextShell(t *testing.T) {
	t.Parallel()
	crashed, again := startHub(t), startHub(t)
	attachShell(t, crashed).Close()
	first := attachShell(t, again)
	again.must("program.detach", `{"name":"shell"}`)
	attachShell(t, again)
	first.Close()
	if crashed.endsWithin(1500 * time.Millisecond) {
		t.Fatalf("the hub quit with a shell that crashed:\n%s", crashed.log)
	}
	if again.endsWithin(time.Millisecond) {
		t.Fatalf("the hub quit though a shell attached again:\n%s", again.log)
	}
}

// The hub the browser started quits when no shell attached in time; any other hub stays.
func TestTheHubQuitsWhenNoShellComes(t *testing.T) {
	t.Setenv("INTRA_ATTACH_WITHIN", "2s")
	t.Setenv("TEST_LAUNCHED", "1")
	launched := startHub(t)
	t.Setenv("TEST_LAUNCHED", "")
	attached, other := startHub(t), startHub(t)
	attachShell(t, attached)
	// Written once it has its shell: on a busy Mac two seconds may pass before one attaches.
	if err := os.WriteFile(filepath.Join(attached.root, "hub.launched"), []byte(strconv.Itoa(attached.pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !launched.endsWithin(15 * time.Second) {
		t.Fatalf("the hub waits on for a shell:\n%s", launched.log)
	}
	if attached.endsWithin(time.Second) || other.endsWithin(time.Millisecond) {
		t.Fatalf("a hub that has its shell, or was started by hand, quit:\n%s\n%s", attached.log, other.log)
	}
}

// A second hub on a port that is taken says so and ends. It names who has it when lsof knows within a
// second, which a busy Mac may not give; a wrong name is never right.
func TestATakenPortSaysWhoHasIt(t *testing.T) {
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	bundle := t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	h := launchHub(t, hubProgram(t), t.TempDir(), filepath.Join(bundle, "aaaaaaa"), "--listen", taken.Addr().String())
	if !h.endsWithin(15 * time.Second) {
		t.Fatalf("the hub did not end:\n%s", h.log)
	}
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	said := h.log.String()
	if !strings.Contains(said, "port "+port+" is taken by another process") {
		t.Errorf("it does not say that the port is taken: %s", said)
	}
	if strings.Contains(said, "(pid ") && !strings.Contains(said, fmt.Sprintf("(pid %d)", os.Getpid())) {
		t.Errorf("it names somebody else: %s", said)
	}
}

// The hub the tests drive takes tokens and unsigned programs on its stdin's word. No hub that ships
// has it in it: a built one names the files it is made of, and none is that hub's.
func TestTheShippedHubIsNotTheTestsHub(t *testing.T) {
	t.Parallel()
	built, err := os.ReadFile(hubProgram(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"test-hub/", "hub/wired_child.go"} {
		if bytes.Contains(built, []byte(file)) {
			t.Errorf("%s is in it", file)
		}
	}
}
