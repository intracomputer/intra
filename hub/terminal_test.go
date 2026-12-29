package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	terminalset "intra/contract/generated/terminal"
)

// terminalTestHub serves a hub whose only plug-in is the Terminal package, or none at all:
// the terminal routes are the package's now, so a hub with no provider answers none.
func terminalTestHub(t *testing.T, withPackage bool) (*Running, func(token, method, params string) (json.RawMessage, *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
})) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	plugins := t.TempDir()
	if withPackage {
		if err := os.Symlink(filepath.Join(repo, "plugins/terminal"), filepath.Join(plugins, "terminal")); err != nil {
			t.Fatal(err)
		}
	}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return run, contractCaller(t, run)
}

// The terminal is the person's shell on the person's machine: the Terminal package starts it in
// the thread's folder, answers the person, and refuses everyone else — a granted plug-in, an agent
// and no token at all. The hub answers no terminal route itself.
func TestTerminalIsThePackagesAndThePersonsAlone(t *testing.T) {
	t.Parallel()
	run, call := terminalTestHub(t, true)
	cwd := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	start := `{"id":"term","cwd":` + strconv0(cwd) + `}`

	// Route shape: the terminal set, never for agents (so MCP never lists it), needing terminal.use.
	for _, name := range []string{terminalset.RouteTerminalStart, terminalset.RouteTerminalWrite, terminalset.RouteTerminalRead, terminalset.RouteTerminalClose} {
		route := run.Hub.Registry.Route(name)
		if route == nil || route.Set != terminalset.Set || route.Agents || route.Permission != "terminal.use" {
			t.Fatalf("%s registered as %+v", name, route)
		}
	}

	// A plug-in granted the permission still may not: the package answers the person alone.
	if err := run.book.Declare(Manifest{Plugin: "board", Permissions: []string{"terminal.use"}}); err != nil {
		t.Fatal(err)
	}
	if err := run.book.Grant("board", "terminal.use"); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("board")
	agent := run.book.IssueAgent()
	for who, token := range map[string]string{"a granted plug-in": plugin, "an agent": agent, "no token": ""} {
		if _, rerr := call(token, terminalset.RouteTerminalStart, start); rerr == nil || rerr.Code != forbidden {
			t.Fatalf("%s started a terminal: %+v", who, rerr)
		}
	}

	// A bad folder and a bad id are refused before any shell starts.
	if _, rerr := call(run.Person, terminalset.RouteTerminalStart, `{"id":"term","cwd":"/no/such/folder/intra-term"}`); rerr == nil || rerr.Code != invalidParams {
		t.Fatalf("a missing cwd started: %+v", rerr)
	}
	if _, rerr := call(run.Person, terminalset.RouteTerminalStart, `{"id":"../term","cwd":`+strconv0(cwd)+`}`); rerr == nil || rerr.Code != invalidParams {
		t.Fatalf("a path id started: %+v", rerr)
	}

	// The person, from this machine: a shell in the folder, answering commands.
	result, rerr := call(run.Person, terminalset.RouteTerminalStart, start)
	if rerr != nil || !strings.Contains(string(result), `"cwd":`+strconv0(cwd)) {
		t.Fatalf("terminal.start: %s %+v", result, rerr)
	}
	if _, rerr := call(run.Person, terminalset.RouteTerminalWrite, `{"id":"term","text":"echo hello-term\n"}`); rerr != nil {
		t.Fatalf("terminal.write echo: %+v", rerr)
	}
	readUntil := func(want string) terminalset.TerminalReadOutput {
		t.Helper()
		var out terminalset.TerminalReadOutput
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			raw, rerr := call(run.Person, terminalset.RouteTerminalRead, `{"id":"term","after":0}`)
			if rerr != nil {
				t.Fatalf("terminal.read: %+v", rerr)
			}
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.Text, want) {
				return out
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("output never showed %q; last %q", want, out.Text)
		return out
	}
	readUntil("hello-term")

	// A new size reaches the shell, and what has run off the top is scrolled back to.
	if _, rerr := call(run.Person, terminalset.RouteTerminalResize, `{"id":"term","cols":64,"rows":10}`); rerr != nil {
		t.Fatalf("terminal.resize: %+v", rerr)
	}
	if _, rerr := call(run.Person, terminalset.RouteTerminalWrite, `{"id":"term","text":"stty size; seq -f 'row %g.' 1 60; echo al''l-out\n"}`); rerr != nil {
		t.Fatalf("terminal.write rows: %+v", rerr)
	}
	if out := readUntil("all-out"); !strings.Contains(out.Text, "10 64") {
		t.Fatalf("the shell's size: %q", out.Text)
	}
	view := func(delta int) string {
		t.Helper()
		if _, rerr := call(run.Person, terminalset.RouteTerminalScroll, fmt.Sprintf(`{"id":"term","delta":%d}`, delta)); rerr != nil {
			t.Fatalf("terminal.scroll: %+v", rerr)
		}
		raw, _ := json.Marshal(readUntil("all-out").Screen.Lines)
		return string(raw)
	}
	if up := view(40); !strings.Contains(up, "row 15.") || strings.Contains(up, "row 60.") {
		t.Fatalf("40 lines up: %s", up)
	}
	if down := view(-40); !strings.Contains(down, "row 60.") || strings.Contains(down, "row 15.") {
		t.Fatalf("down again: %s", down)
	}
	if _, rerr := call(run.Person, terminalset.RouteTerminalScroll, `{"id":"nobody","delta":1}`); rerr == nil {
		t.Fatal("a session nobody started was scrolled")
	}

	// Closing the tab's session ends its shell; writing afterwards is refused.
	result, rerr = call(run.Person, terminalset.RouteTerminalClose, `{"id":"term"}`)
	if rerr != nil || string(result) != `{"closed":true}` {
		t.Fatalf("terminal.close: %s %+v", result, rerr)
	}
	if _, rerr := call(run.Person, terminalset.RouteTerminalWrite, `{"id":"term","text":"pwd\n"}`); rerr == nil {
		t.Fatal("wrote to a closed terminal")
	}
	if result, _ := call(run.Person, terminalset.RouteTerminalClose, `{"id":"term"}`); string(result) != `{"closed":false}` {
		t.Fatalf("second close: %s", result)
	}
}

// shellOf names a chat's first shell as Code does (plugins/code/house/panes.ts, termSessionOf).
func shellOf(chat string) string {
	name := regexp.MustCompile(`[^A-Za-z0-9_-]`).ReplaceAllString(chat, "")
	return name[max(0, len(name)-48):] + "_1"
}

// A chat's shells end with it whoever closes it, an agent too; another chat's go on. Ending them is the
// hub's to ask: at its door nobody may, and an agent may use no other terminal route either.
func TestAChatAnAgentArchivesLeavesNoShell(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	call := recoverCallFn(t, env.run, 30*time.Second)
	provider, model := recoverModel(t, call, env.code)
	// A chat, and the process of a shell in it.
	open := func(title string) (chat, shell string, pid int) {
		t.Helper()
		params, _ := json.Marshal(map[string]any{"provider": provider, "model": model, "cwd": env.project, "title": title, "text": "Hi."})
		var started struct{ Thread struct{ ID string } }
		if err := json.Unmarshal(recoverMust(t, call, env.code, "threads.start", string(params)), &started); err != nil || started.Thread.ID == "" {
			t.Fatalf("threads.start: %v", err)
		}
		chat = started.Thread.ID
		shell = shellOf(chat)
		recoverMust(t, call, env.run.Person, terminalset.RouteTerminalStart, `{"id":`+strconv0(shell)+`,"cwd":`+strconv0(env.project)+`}`)
		recoverMust(t, call, env.run.Person, terminalset.RouteTerminalWrite, `{"id":`+strconv0(shell)+`,"text":"echo pid=$$.\n"}`)
		until(t, "the shell says its pid", func() bool {
			var out terminalset.TerminalReadOutput
			_ = json.Unmarshal(recoverMust(t, call, env.run.Person, terminalset.RouteTerminalRead, `{"id":`+strconv0(shell)+`,"after":0}`), &out)
			if found := regexp.MustCompile(`pid=(\d+)\.`).FindStringSubmatch(out.Text); found != nil {
				pid, _ = strconv.Atoi(found[1])
			}
			return pid > 0
		})
		return chat, shell, pid
	}
	mine, shell, pid := open("Closed by an agent")
	theirs, _, other := open("Still open")
	agent := env.run.book.IssueThreadAgent(theirs)

	refused := func(who, token, route, params string) {
		t.Helper()
		if _, rerr, err := call(token, route, params); err != nil || rerr == nil || rerr.Code != forbidden {
			t.Errorf("%s called %s: %+v %v", who, route, rerr, err)
		}
	}
	for who, token := range map[string]string{"the person": env.run.Person, "a plug-in": env.code, "an agent": agent} {
		refused(who, token, terminalset.RouteTerminalCloseThread, `{"threadId":`+strconv0(mine)+`}`)
	}
	id := `"id":` + strconv0(shell)
	for route, params := range map[string]string{
		terminalset.RouteTerminalStart:  `{` + id + `,"cwd":` + strconv0(env.project) + `}`,
		terminalset.RouteTerminalWrite:  `{` + id + `,"text":"exit\n"}`,
		terminalset.RouteTerminalRead:   `{` + id + `,"after":0}`,
		terminalset.RouteTerminalResize: `{` + id + `,"cols":80,"rows":24}`,
		terminalset.RouteTerminalScroll: `{` + id + `,"delta":1}`,
		terminalset.RouteTerminalClose:  `{` + id + `}`,
	} {
		refused("an agent", agent, route, params)
	}
	if syscall.Kill(pid, 0) != nil {
		t.Fatal("a refused call ended the shell")
	}

	recoverMust(t, call, agent, "threads.archive", `{"threadId":`+strconv0(mine)+`,"archived":true}`)
	until(t, "the archived chat's shell is gone", func() bool { return syscall.Kill(pid, 0) != nil })
	if syscall.Kill(other, 0) != nil {
		t.Error("archiving a chat ended another one's shell")
	}
}

func strconv0(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}
