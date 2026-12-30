package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// room is a script's room started as the program starts it: one socket for stdin and stdout.
type room struct {
	cmd  *exec.Cmd
	pipe net.Conn
	in   *bufio.Reader
}

func startRoom(t *testing.T, env []string, extra ...*os.File) *room {
	t.Helper()
	return startAs(t, exec.Command(browserProgram(), "script-room"), env, extra...)
}

func browserProgram() string {
	program, _ := filepath.Abs("../plugins/browser/browser-program")
	return program
}

func startAs(t *testing.T, cmd *exec.Cmd, env []string, extra ...*os.File) *room {
	t.Helper()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(pair[0])
	syscall.CloseOnExec(pair[1])
	ours, theirs := os.NewFile(uintptr(pair[0]), "ours"), os.NewFile(uintptr(pair[1]), "theirs")
	pipe, err := net.FileConn(ours)
	if err != nil {
		t.Fatal(err)
	}
	_ = ours.Close()
	cmd.Stdin, cmd.Stdout, cmd.Env, cmd.ExtraFiles = theirs, theirs, env, extra
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = theirs.Close()
	t.Cleanup(func() { _ = pipe.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() })
	_ = pipe.SetDeadline(time.Now().Add(20 * time.Second))
	return &room{cmd: cmd, pipe: pipe, in: bufio.NewReader(pipe)}
}

func (r *room) hear(t *testing.T) string {
	t.Helper()
	line, err := r.in.ReadString('\n')
	if err != nil {
		t.Fatalf("the room said nothing: %v", err)
	}
	return strings.TrimSpace(line)
}

func (r *room) run(t *testing.T, script string) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"run": script})
	if _, err := fmt.Fprintf(r.pipe, "%s\n", raw); err != nil {
		t.Fatal(err)
	}
	return r.hear(t)
}

// Shut in, the room itself has tried to read a file, write one, reach the network, start a process,
// and looked for anything it was handed: nothing is open. One that finds something open says what and
// ends without reading its script.
func TestAScriptRoomShutsItselfInFirst(t *testing.T) {
	t.Parallel()
	if said := startRoom(t, []string{}).hear(t); said != `{"ready":true,"open":[]}` {
		t.Errorf("a room has a way out: %s", said)
	}
	secret, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer secret.Close()
	for want, leaky := range map[string]*room{
		"environment":  startRoom(t, []string{"TOKEN=x"}),
		"descriptor 3": startRoom(t, []string{}, secret),
		// A process that is shut in once cannot shut itself in again, so shutting in fails here.
		"sandbox": startAs(t, exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", browserProgram(), "script-room"), []string{}),
	} {
		if said := leaky.hear(t); !strings.HasPrefix(said, `{"ready":false`) || !strings.Contains(said, strconv.Quote(want)) {
			t.Errorf("a room given its %s said %s", want, said)
		}
		fmt.Fprintln(leaky.pipe, `{"run":"1"}`)
		if line, err := leaky.in.ReadString('\n'); err == nil {
			t.Errorf("a room that is not shut in ran a script: %s", line)
		}
	}
}

// From inside, a script finds the language and the one call that asks the parent. What the parent
// answers is all it gets.
func TestAScriptFindsNoWayOut(t *testing.T) {
	t.Parallel()
	r := startRoom(t, []string{})
	r.hear(t)
	const language = " undefined NaN Infinity isNaN isFinite escape unescape decodeURI decodeURIComponent encodeURI encodeURIComponent eval globalThis parseInt parseFloat ArrayBuffer EvalError RangeError ReferenceError SyntaxError TypeError URIError AggregateError SuppressedError DisposableStack AsyncDisposableStack Proxy Reflect JSON Math Atomics Int8Array Int16Array Int32Array Uint8Array Uint8ClampedArray Uint16Array Uint32Array Float16Array Float32Array Float64Array BigInt64Array BigUint64Array DataView Date Error Boolean Map Number Set WeakMap WeakSet Object Function Array RegExp Iterator String Promise BigInt Symbol WeakRef FinalizationRegistry Intl WebAssembly Temporal SharedArrayBuffer ShadowRealm "
	var found struct{ End struct{ Value string } }
	_ = json.Unmarshal([]byte(r.run(t, `Reflect.ownKeys(globalThis).map(String).join(" ")`)), &found)
	for _, name := range strings.Fields(found.End.Value) {
		if !strings.Contains(language, " "+name+" ") && name != "console" && name != "__step" && name != "Symbol(Symbol.toStringTag)" {
			t.Errorf("a script finds %s", name)
		}
	}
	if len(found.End.Value) < 200 {
		t.Fatalf("the script's names: %q", found.End.Value)
	}
	for _, script := range []string{
		`await import("/etc/hosts")`, `await import("https://example.com/x.js")`, `await fetch("https://example.com")`,
		`new Worker("x.js")`, `new WebSocket("wss://example.com")`, `load("/etc/hosts")`, `readFile("/etc/hosts")`, `require("fs")`,
		`(() => {}).constructor("return process")()`, `$vm.dumpMemory()`, `run("/etc/hosts")`,
	} {
		if said := r.run(t, script); !strings.Contains(said, `"error":`) {
			t.Errorf("%s: %s", script, said)
		}
	}
}

// A room whose program is gone ends by itself, even from a script that never does.
func TestAScriptRoomEndsWithItsProgram(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"", `for (;;) {}`} {
		r := startRoom(t, []string{})
		r.hear(t)
		if script != "" {
			raw, _ := json.Marshal(map[string]string{"run": script})
			fmt.Fprintf(r.pipe, "%s\n", raw)
		}
		_ = r.pipe.Close()
		ended := make(chan error, 1)
		go func() { _, err := r.cmd.Process.Wait(); ended <- err }()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Errorf("a room running %q outlived its program", script)
		}
	}
}

// startRoomsHub serves a Browser program of this test's own, so that its rooms can be counted, with
// chats this test names: each one's folder. asked is every call the chats' program got.
func startRoomsHub(t *testing.T, folders map[string]string) (run *Running, stub *stubShell, rooms func() []int, asked func(route string) int) {
	t.Helper()
	plugins := browserPackageBundle(t)
	repo, _ := filepath.Abs("..")
	own := filepath.Join(plugins, "browser")
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plugin.json", "house"} {
		if err := os.Symlink(filepath.Join(repo, "plugins/browser", name), filepath.Join(own, name)); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(own, "browser-program")
	raw, err := os.ReadFile(filepath.Join(repo, "plugins/browser/browser-program"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	rows := []map[string]any{}
	for id, folder := range folders {
		rows = append(rows, map[string]any{"id": id, "title": id, "provider": "mock", "model": "mock", "cwd": folder, "status": "idle",
			"latestRunId": nil, "archived": false, "createdAt": "2026-01-01T00:00:00Z", "updatedAt": "2026-01-01T00:00:00Z"})
	}
	list, _ := json.Marshal(rows)
	var catalogue struct{ Version string }
	about, _ := os.ReadFile(filepath.Join(repo, "contract/generated/providers/catalogue.json"))
	_ = json.Unmarshal(about, &catalogue)
	version, _ := json.Marshal(catalogue.Version)
	writeTree(t, filepath.Join(plugins, "providers"), map[string]string{
		"plugin.json":  `{"name":"Providers","version":"0.1.0","provides":["providers@0"],"programs":{"routes":{"command":["node","program.mjs"]}}}`,
		"program.mjs":  scriptedThreads,
		"version.json": string(version),
		"threads.json": string(list),
	})
	asked = func(route string) int {
		raw, _ := os.ReadFile(filepath.Join(plugins, "providers", "asked.txt"))
		return strings.Count(string(raw), route+"\n")
	}
	run, stub = startBrowserStubWith(t, plugins, t.TempDir(), false, nil)
	waitForRoute(t, run, "browser.agent-activity")
	rooms = func() []int {
		out, _ := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
		var pids []int
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, filepath.Base(filepath.Dir(plugins))+"/"+filepath.Base(plugins)+"/browser/browser-program script-room") {
				pid, _ := strconv.Atoi(strings.Fields(line)[0])
				pids = append(pids, pid)
			}
		}
		return pids
	}
	return run, stub, rooms, asked
}

func waitForRooms(t *testing.T, rooms func() []int, want int, why string) []int {
	t.Helper()
	for deadline := time.Now().Add(12 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if got := rooms(); len(got) == want {
			return got
		} else if time.Now().After(deadline) {
			t.Fatalf("%s: %d rooms, not %d", why, len(got), want)
		}
	}
}

// A chat has one room, kept for its next script; what breaks a limit, a stopped call, a closed chat
// and the program's end each end it.
func TestAChatsScriptRoomEndsWithItsReason(t *testing.T) {
	t.Parallel()
	run, _, rooms, _ := startRoomsHub(t, map[string]string{"chat-1": t.TempDir(), "chat-2": t.TempDir()})
	closes := func(route, params string) {
		t.Helper()
		if _, rerr := browserCall(t, run, run.Person, route, params); rerr != "" {
			t.Fatalf("%s: %s", route, rerr)
		}
	}
	agent := run.book.IssueThreadAgent("chat-1")
	runScript(t, run, agent, `let kept = 1`)
	first := waitForRooms(t, rooms, 1, "after a script")
	if text, failed := runScript(t, run, agent, `kept + 1`); failed || !strings.Contains(text, "2") {
		t.Errorf("the next script: %s", text)
	}
	if again := waitForRooms(t, rooms, 1, "after two"); again[0] != first[0] {
		t.Errorf("a second script has another room: %d, %d", first[0], again[0])
	}
	if text, failed := runScript(t, run, agent, `const all = []; for (;;) all.push(new Uint8Array(4e6).fill(1))`); !failed || !strings.Contains(text, "MB of memory") {
		t.Errorf("a script that fills the memory: %s", text)
	}
	waitForRooms(t, rooms, 0, "after the memory limit")
	if text, failed := runScript(t, run, agent, `const all = []; for (;;) { all.push(new Uint8Array(2e5).fill(1)); await sleep(0) }`); !failed || !strings.Contains(text, "MB of memory") {
		t.Errorf("a script that fills the memory between steps: %s", text)
	}
	waitForRooms(t, rooms, 0, "after the memory limit, between steps")

	if text, failed := runScript(t, run, agent, `for (;;) {}`); !failed || !strings.Contains(text, "more than 2 seconds") {
		t.Errorf("a script that never takes a step: %s", text)
	}
	waitForRooms(t, rooms, 0, "after the time limit")

	// One that waits between steps, and one that takes none: the call's end is heard at once, not at
	// the time limit.
	for _, script := range []string{`await sleep(60000)`, `for (;;) {}`} {
		ctx, stop := context.WithCancel(context.Background())
		over := make(chan bool)
		go func() {
			runScriptWithin(t, ctx, run, agent, script)
			close(over)
		}()
		room := waitForRooms(t, rooms, 1, "before its call stopped")[0]
		stop()
		stopped := time.Now()
		// The process itself is watched: on a busy Mac a list of them all takes longer than the room to end.
		for syscall.Kill(room, 0) == nil && time.Since(stopped) < 12*time.Second {
			time.Sleep(2 * time.Millisecond)
		}
		if took := time.Since(stopped); took > time.Second {
			t.Errorf("%s ran on for %s after its call stopped", script, took)
		}
		<-over
		waitForRooms(t, rooms, 0, "after its call stopped")
	}

	runScript(t, run, agent, `1`)
	first = waitForRooms(t, rooms, 1, "in an open chat")
	runScript(t, run, run.book.IssueThreadAgent("chat-2"), `1`)
	waitForRooms(t, rooms, 2, "in two chats")
	closes("threads.archive", `{"threadId":"chat-1","archived":false}`)
	waitForRooms(t, rooms, 2, "after a chat was restored")
	closes("threads.archive", `{"threadId":"chat-1","archived":true}`)
	if left := waitForRooms(t, rooms, 1, "after one chat was archived"); left[0] == first[0] {
		t.Error("archiving a chat ended another one's room")
	}
	closes("threads.delete", `{"threadId":"chat-2"}`)
	waitForRooms(t, rooms, 0, "after the other was deleted")
	ended := make(chan string, 1)
	go func() {
		text, _ := runScript(t, run, agent, `await sleep(60000)`)
		ended <- text
	}()
	waitForRooms(t, rooms, 1, "in the middle of a script")
	closes("threads.archive", `{"threadId":"chat-1","archived":true}`)
	waitForRooms(t, rooms, 0, "after the chat closed in the middle of its script")
	if text := <-ended; !strings.Contains(text, "session ended") {
		t.Errorf("a script whose chat closed: %s", text)
	}

	runScript(t, run, agent, `1`)
	waitForRooms(t, rooms, 1, "in the chat again")
	run.Close()
	waitForRooms(t, rooms, 0, "after the program ended")
}

// The chat is closed over and over from the moment its script is asked for, so the first close that finds
// a room finds one that has not said yet that it is shut in.
func TestAChatThatClosesWhileItsRoomStartsSaysSo(t *testing.T) {
	t.Parallel()
	run, _, rooms, _ := startRoomsHub(t, map[string]string{"chat-1": t.TempDir()})
	agent := run.book.IssueThreadAgent("chat-1")
	for range 5 {
		ended := make(chan string, 1)
		go func() {
			text, _ := runScript(t, run, agent, `await sleep(60000)`)
			ended <- text
		}()
		for text := ""; text == ""; {
			if _, rerr := browserCall(t, run, run.Person, "threads.archive", `{"threadId":"chat-1","archived":true}`); rerr != "" {
				t.Fatalf("threads.archive: %s", rerr)
			}
			select {
			case text = <-ended:
				if !strings.Contains(text, "session ended") {
					t.Fatalf("a script whose chat closed as it began: %s", text)
				}
			default:
			}
		}
	}
	waitForRooms(t, rooms, 0, "after every close")
}

// A room is frozen as it is seen, most times before it has said that it is shut in. The call that asked for it
// stops, and that is heard then too, not when the room has had its ten seconds to start.
func TestACallThatStopsWhileItsRoomStartsIsHeard(t *testing.T) {
	t.Parallel()
	run, _, rooms, _ := startRoomsHub(t, map[string]string{"chat-1": t.TempDir()})
	agent := run.book.IssueThreadAgent("chat-1")
	runScript(t, run, agent, `1`)
	out, _ := exec.Command("/bin/ps", "-o", "ppid=", "-p", strconv.Itoa(waitForRooms(t, rooms, 1, "after a script")[0])).Output()
	program, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	if _, rerr := browserCall(t, run, run.Person, "threads.archive", `{"threadId":"chat-1","archived":true}`); rerr != "" {
		t.Fatalf("threads.archive: %s", rerr)
	}
	waitForRooms(t, rooms, 0, "after its chat closed")
	for range 3 {
		ctx, stop := context.WithCancel(context.Background())
		over := make(chan bool)
		go func() {
			runScriptWithin(t, ctx, run, agent, `await sleep(60000)`)
			close(over)
		}()
		for deadline := time.Now().Add(12 * time.Second); ; {
			// proc_info: the processes whose parent is this one. ps takes longer than a room does to start.
			var pids [64]int32
			got, _, _ := syscall.Syscall6(syscall.SYS_PROC_INFO, 1, 6, uintptr(program), 0, uintptr(unsafe.Pointer(&pids)), unsafe.Sizeof(pids))
			if got >= 4 && syscall.Kill(int(pids[0]), syscall.SIGSTOP) == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("no room was started")
			}
		}
		stop()
		stopped := time.Now()
		waitForRooms(t, rooms, 0, "after its call stopped")
		if took := time.Since(stopped); took > 5*time.Second {
			t.Errorf("a room that was starting went %s after its call stopped", took)
		}
		<-over
	}
}

// What a page asked one chat's script is no other's to hear: the guard's refusal comes first.
func TestAPagesQuestionIsItsAgents(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = []stubTab{}
	stub.mu.Unlock()
	mine, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	runScript(t, run, mine, `await open("https://example.org/")`)
	stub.say(`{"method":"Page.javascriptDialogOpening","params":{"type":"confirm","message":"Pay 300?"}}`)
	if text, _ := runScript(t, run, mine, `await page.snapshot()`); !strings.Contains(text, "Pay 300?") {
		t.Fatalf("its own agent is not told: %s", text)
	}
	for _, step := range []string{"dialog", "look"} {
		if text, failed := runScript(t, run, other, `__step("`+step+`", '{"tab":"100"}')`); !failed || strings.Contains(text, "Pay 300?") || !strings.Contains(text, "agent space") {
			t.Errorf("another agent's %s: %s", step, text)
		}
	}
}

// Browser learns that a chat closed and which folder a script's chat works in, and nothing else of any
// chat. Only the hub says either.
func TestBrowserReadsNoChats(t *testing.T) {
	t.Parallel()
	run, _, _, asked := startRoomsHub(t, map[string]string{"chat-1": t.TempDir()})
	browser, agent := realHubTrade(t, run, "browser"), run.book.IssueThreadAgent("chat-1")
	for route, params := range map[string]string{"threads.list": `{}`, "threads.read": `{"thread":"chat-1"}`, "threads.follow": `{"threadId":"chat-1"}`} {
		if got, rerr := browserCall(t, run, browser, route, params); !strings.Contains(rerr, "-32003") {
			t.Errorf("Browser called %s: %s %s", route, got, rerr)
		}
	}
	for who, token := range map[string]string{"the person": run.Person, "Browser": browser, "an agent": agent} {
		if got, rerr := browserCall(t, run, token, "browser.close-thread", `{"threadId":"chat-1"}`); !strings.Contains(rerr, "-32003") {
			t.Errorf("%s closed a chat's room: %s %s", who, got, rerr)
		}
	}
	before := asked("threads.list")
	if _, rerr := browserCall(t, run, run.Person, "browser.agent-locks", `{}`); rerr != "" {
		t.Fatal(rerr)
	}
	if after := asked("threads.list"); after != before {
		t.Errorf("a call that is no script asked for the chats %d times", after-before)
	}
	runScript(t, run, agent, `1`)
	if after := asked("threads.list"); after != before+1 {
		t.Errorf("a script's start asked for the chats %d times", after-before)
	}
}

// A script gives a page the files of its own chat's folder. The folder is the hub's word: what the
// caller sends about itself changes nothing, and a chat the hub knows no folder of has none.
func TestAScriptGivesOnlyItsChatsFiles(t *testing.T) {
	t.Parallel()
	mine, others := t.TempDir(), t.TempDir()
	run, stub, _, _ := startRoomsHub(t, map[string]string{"chat-1": mine, "chat-2": others, "chat-3": ""})
	for path, text := range map[string]string{filepath.Join(mine, "mine.txt"): "mine", filepath.Join(others, "theirs.txt"): "theirs"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(others, "theirs.txt"), filepath.Join(mine, "link.txt")); err != nil {
		t.Fatal(err)
	}
	// Every place a caller could write a folder of its choice.
	give := func(token, path string) string {
		t.Helper()
		script := fmt.Sprintf(`await attach("7"); await page.locator("n2").setInputFiles(%q)`, path)
		claim := map[string]any{"kind": "agent", "id": "a", "thread": "chat-2", "folder": others}
		call, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "browser.run", "caller": claim, "folder": others,
			"params": map[string]any{"script": script, "caller": claim, "folder": others, "thread": "chat-2"}})
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", bytes.NewReader(call))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}
	agent := run.book.IssueThreadAgent("chat-1")
	if text := give(agent, "mine.txt"); !strings.Contains(stub.callWith(`"files"`), "/mine.txt") {
		t.Fatalf("its own chat's file: %s", text)
	}
	given := stub.count(`"files"`)
	for _, path := range []string{filepath.Join(others, "theirs.txt"), "../" + filepath.Base(others) + "/theirs.txt", "link.txt"} {
		if text := give(agent, path); !strings.Contains(text, "is not a file in this chat's folder") {
			t.Errorf("%s from another folder: %s", path, text)
		}
	}
	for who, token := range map[string]string{"a chat with no folder": run.book.IssueThreadAgent("chat-3"),
		"a chat nobody knows": run.book.IssueThreadAgent("chat-9"), "an agent of no chat": run.book.IssueBrowserAgent()} {
		if text := give(token, filepath.Join(others, "theirs.txt")); !strings.Contains(text, "only a chat in a project folder") {
			t.Errorf("%s gave a file: %s", who, text)
		}
	}
	if now := stub.count(`"files"`); now != given {
		t.Errorf("%d refused files reached the page", now-given)
	}
}

// Each line's end is a Shift+Enter in a box of several lines, and no key at all in a field of one, where it would send the form.
func TestLinesAreKeptOnlyWhereABoxHasThem(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"fill", "type", "pressSequentially"} {
		for many, want := range map[bool]int{true: 2, false: 0} {
			run, stub := startBrowserPackageStub(t)
			stub.mu.Lock()
			stub.manyLines = many
			stub.mu.Unlock()
			if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-1"), `await attach("7"); await page.locator("n2").`+way+`("one\n\ntwo")`); failed {
				t.Fatal(text)
			}
			if got := stub.count(`"Enter"`); got != want || stub.count(`"Shift"`) != want {
				t.Errorf("%s, a box of several lines %t: %d line ends, not %d", way, many, got, want)
			}
			if stub.count(`"text":"one"`) != 1 || stub.count(`"text":"two"`) != 1 {
				t.Errorf("%s, a box of several lines %t: the lines did not arrive", way, many)
			}
		}
	}
}
