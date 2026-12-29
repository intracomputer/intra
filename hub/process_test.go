package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A hub killed outright runs no Close. Its programs must see it go and end, never outlive it.
func TestAProgramEndsWithTheHubThatStartedIt(t *testing.T) {
	t.Parallel()
	_, hub, pid := startProgramOfAStandInHub(t, "../plugins/git/git-program")
	killHub(hub)
	until(t, "the program is gone", func() bool { return syscall.Kill(pid, 0) != nil })
}

// The hub may be killed before its program has looked who started it: launchd has the program by then.
func TestAProgramWhoseHubIsGoneAlreadyEnds(t *testing.T) {
	t.Parallel()
	program, err := filepath.Abs("../plugins/git/git-program")
	if err != nil {
		t.Fatal(err)
	}
	// The one in the middle ends at once; the program starts when it is launchd's.
	hub := exec.Command("/usr/bin/perl", "-e", `if (!fork) { if (!fork) { setpgrp(0, 0); $| = 1; print "$$\n"; select(undef, undef, undef, 0.01) while getppid() != 1; exec @ARGV; print "it never ran\n" } } `, program)
	hub.Env = append(os.Environ(), "INTRA_SOCKET="+filepath.Join(shortTemp(t), "s"))
	out, err := hub.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	said := bufio.NewReader(out)
	line, _ := said.ReadString('\n')
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("the program's pid: %q", line)
	}
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	until(t, "the program is gone", func() bool { return syscall.Kill(pid, 0) != nil })
	if more, _ := said.ReadString('\n'); more != "" {
		t.Fatalf("it said %q", more)
	}
	_ = hub.Wait()
}

// startProgramOfAStandInHub starts a program as the child of a process that stands in for the hub,
// so a test can kill that hub. It returns once the program serves its socket.
func startProgramOfAStandInHub(t *testing.T, path string, env ...string) (socket string, hub *exec.Cmd, pid int) {
	t.Helper()
	program, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(shortTemp(t), "s")
	// A program takes calls from the hub that started it alone, so the stand-in hub passes the test's on to it.
	socket = own + "h"
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	hub = exec.Command(self, program)
	hub.Env = append(append(os.Environ(), "INTRA_SOCKET="+own, "INTRA_TEST_HUB_OF="+socket), env...)
	out, err := hub.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killHub(hub) })
	line, _ := bufio.NewReader(out).ReadString('\n')
	pid, err = strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("the program's pid: %q", line)
	}
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	until(t, "the program serves", func() bool {
		conn, err := net.Dial("unix", own)
		if err == nil {
			_ = conn.Close()
		}
		return err == nil
	})
	return socket, hub, pid
}

// standAsHub is the test's own program as a hub: it starts the program, says its pid, and passes on what is said to it
// at `at`, the hanging up too.
func standAsHub(at string) {
	listener, err := net.Listen("unix", at)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	program := exec.Command(os.Args[1])
	program.Env = slices.DeleteFunc(os.Environ(), func(one string) bool { return strings.HasPrefix(one, "INTRA_TEST_HUB_OF=") })
	program.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := program.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(program.Process.Pid)
	time.AfterFunc(time.Minute, func() { os.Exit(0) })
	for {
		from, err := listener.Accept()
		if err != nil {
			os.Exit(1)
		}
		to, err := net.Dial("unix", os.Getenv("INTRA_SOCKET"))
		if err != nil {
			_ = from.Close()
			continue
		}
		pass := func(into, out net.Conn) {
			_, _ = io.Copy(into, out)
			_ = into.(*net.UnixConn).CloseWrite()
		}
		go pass(to, from)
		go pass(from, to)
	}
}

// A call says who calls, so a program hears it from its hub alone.
func TestAProgramTakesCallsFromItsHubAlone(t *testing.T) {
	t.Parallel()
	through, _, _ := startProgramOfAStandInHub(t, "../plugins/git/git-program")
	said := func(socket string) string {
		conn, err := net.Dial("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		body := `{"jsonrpc":"2.0","id":1,"method":"program.routes","params":{}}`
		fmt.Fprintf(conn, "POST /rpc HTTP/1.1\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		line, _ := bufio.NewReader(conn).ReadString('\n')
		return line
	}
	if got := said(through); !strings.Contains(got, "200") {
		t.Fatalf("its hub: %q", got)
	}
	if got := said(strings.TrimSuffix(through, "h")); got != "" {
		t.Errorf("not its hub, and answered: %q", got)
	}
}

func killHub(hub *exec.Cmd) {
	_ = hub.Process.Kill()
	_ = hub.Wait()
}

// A script's room is a child outside the program's group. In the middle of a script it hears nothing
// from its parent, so the program must end it when the hub is killed, as on a normal stop.
func TestAScriptEndsWithTheKilledHub(t *testing.T) {
	t.Parallel()
	asked := make(chan struct{}, 64)
	hub := startBrowserOfAStandInHub(t, func(route string) {
		if route == "browser-native.tabs" {
			asked <- struct{}{}
		}
	})
	hub.run(t, `await tabs(); while (true) {}`)
	select {
	case <-asked:
	case <-time.After(20 * time.Second):
		t.Fatal("the script took no step")
	}
	room := hub.room(t)
	// Now it computes, for two seconds before anything else would end it.
	time.Sleep(200 * time.Millisecond)
	if room == 0 || syscall.Kill(room, 0) != nil {
		t.Fatalf("the script's room %d ended by itself", room)
	}
	killed := time.Now()
	killHub(hub.process)
	until(t, "the program is gone", func() bool { return syscall.Kill(hub.pid, 0) != nil })
	until(t, "the script's room is gone", func() bool { return syscall.Kill(room, 0) != nil })
	if took := time.Since(killed); took > 1500*time.Millisecond {
		t.Errorf("the script's room lived %s longer than the hub", took)
	}
}

// Once its caller is gone a script changes nothing more: what the browser does already is finished,
// and a step whose guards are still asking never reaches it.
func TestAStoppedScriptTakesNoMoreSteps(t *testing.T) {
	t.Parallel()
	const script = `await attach("7"); for (;;) await page.keyboard.press("ArrowDown")`
	// The caller hangs up during the call of this route that has this number; the calls to the browser
	// before its first key, and the keys, once the script is over.
	stopAt := func(route string, number int) (before, keys int) {
		var hub *standInHub
		var mu sync.Mutex
		calls := 0
		ready := make(chan *net.UnixConn, 1)
		hub = startBrowserOfAStandInHub(t, func(asked string) {
			mu.Lock()
			defer mu.Unlock()
			if asked == "browser-native.act" {
				keys++
			} else if asked == "browser-native.tabs" && keys == 0 {
				before++
			}
			if asked == route {
				if calls++; calls == number {
					_ = (<-ready).CloseWrite()
				}
			}
		})
		ready <- hub.run(t, script)
		until(t, "the script begins", func() bool { mu.Lock(); defer mu.Unlock(); return calls >= number })
		until(t, "the stopped script's room is gone", func() bool { return hub.room(t) == 0 })
		mu.Lock()
		defer mu.Unlock()
		return before, keys
	}
	guards, keys := stopAt("browser-native.act", 1)
	if keys != 1 {
		t.Errorf("stopped during its first key, a script pressed %d", keys)
	}
	if guards == 0 {
		t.Fatal("no guard asked for the tabs before the first key")
	}
	if _, keys := stopAt("browser-native.tabs", guards); keys != 0 {
		t.Errorf("stopped before its first key, a script pressed %d", keys)
	}
}

// standInHub is Browser's program under a hub that a test plays: it can be killed, and it can hang up.
type standInHub struct {
	process *exec.Cmd
	socket  string
	pid     int
}

// startBrowserOfAStandInHub tells asked each route the program calls, before it is answered.
func startBrowserOfAStandInHub(t *testing.T, asked func(route string)) *standInHub {
	t.Helper()
	answers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			Method string
			Params struct{ Watch bool }
		}
		_ = json.NewDecoder(r.Body).Decode(&call)
		if !call.Params.Watch { // the program follows the browser itself
			asked(call.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch call.Method {
		case "browser-native.tabs":
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"tabs":[{"id":"7","window":"1","index":0,"url":"https://example.com/","title":"Example","active":true,"profile":"work"}],"popups":[]}}`)
		case "browser-native.act":
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"done":true,"problem":null}}`)
		case "browser-native.devtools":
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"No such route."}}`)
		default:
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		}
	}))
	t.Cleanup(answers.Close)
	socket, process, pid := startProgramOfAStandInHub(t, "../plugins/browser/browser-program",
		"INTRA_HUB_URL="+answers.URL, "INTRA_DATA="+t.TempDir(), "HOME="+t.TempDir())
	return &standInHub{process: process, socket: socket, pid: pid}
}

// run sends the program an agent's script. CloseWrite is the hub hanging up; after Close alone, a process
// that is being spawned may still hold a copy of the connection.
func (h *standInHub) run(t *testing.T, script string) *net.UnixConn {
	t.Helper()
	call, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "browser.run",
		"params": map[string]string{"script": script}, "caller": map[string]string{"kind": "agent", "id": "a"}})
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: h.socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := fmt.Fprintf(conn, "POST /rpc HTTP/1.1\r\nContent-Length: %d\r\n\r\n%s", len(call), call); err != nil {
		t.Fatal(err)
	}
	return conn
}

// room is the pid of the program's one child, 0 for none.
func (h *standInHub) room(t *testing.T) int {
	t.Helper()
	out, _ := exec.Command("/usr/bin/pgrep", "-P", strconv.Itoa(h.pid)).Output()
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pid
}

func shortTemp(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "intra-hub-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !is(); {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within 10 s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
