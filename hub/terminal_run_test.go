package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	terminalset "intra/contract/generated/terminal"
)

// What "Run in terminal" leans on: a line is typed only into a shell that waits at its prompt in the asked folder, with
// nothing half typed and nothing running; and only the person may ask.
func TestARunLineGoesOnlyToAFreeShell(t *testing.T) {
	t.Parallel()
	run, call := terminalTestHub(t, true)
	cwd := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	do := func(route, params string) json.RawMessage {
		t.Helper()
		raw, rerr := call(run.Person, route, params)
		if rerr != nil {
			t.Fatalf("%s: %+v", route, rerr)
		}
		return raw
	}
	write := func(text string) {
		t.Helper()
		do(terminalset.RouteTerminalWrite, `{"id":"r","text":`+strconv0(text)+`}`)
	}
	tried := func(folder, command string) string {
		t.Helper()
		var out terminalset.TerminalRunOutput
		raw := do(terminalset.RouteTerminalRun, `{"ids":["gone","r"],"cwd":`+strconv0(folder)+`,"command":`+strconv0(command)+`}`)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out.Id
	}
	// Asked until the shell is at its prompt again.
	free := func(command string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if tried(cwd, command) == "r" {
				return
			}
		}
		t.Fatalf("the shell never took %q", command)
	}
	there := func(name string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(cwd, name)); err == nil {
				return
			}
		}
		t.Fatalf("%s never appeared", name)
	}
	do(terminalset.RouteTerminalStart, `{"id":"r","cwd":`+strconv0(cwd)+`}`)
	free("touch one")
	there("one")

	// Something runs: nothing is typed into it.
	free("sleep 30")
	time.Sleep(500 * time.Millisecond)
	if got := tried(cwd, "touch into-sleep"); got != "" {
		t.Fatalf("typed into a running program: %q", got)
	}
	write("\u0003")
	free("touch two")
	there("two")

	// A background job counts as running too.
	free("sleep 30 &")
	time.Sleep(500 * time.Millisecond)
	if got := tried(cwd, "touch beside-job"); got != "" {
		t.Fatalf("typed beside a background job: %q", got)
	}
	write("kill %1; wait\r")
	time.Sleep(500 * time.Millisecond)

	// Half a line typed by the person would be run with ours.
	free("touch three")
	there("three")
	write("rm -rf ")
	time.Sleep(200 * time.Millisecond)
	if got := tried(cwd, "keep"); got != "" {
		t.Fatalf("appended to a half-typed line: %q", got)
	}
	write("\u0003")
	free("touch four")
	there("four")

	// The shell has gone elsewhere.
	free("cd /")
	time.Sleep(500 * time.Millisecond)
	if got := tried(cwd, "touch elsewhere"); got != "" {
		t.Fatalf("ran in another folder: %q", got)
	}

	for _, bad := range []string{"ls\nrm x", "ls\rrm x", "ls \u001b[201~", "ls\t", ""} {
		if _, rerr := call(run.Person, terminalset.RouteTerminalRun, `{"ids":["r"],"cwd":`+strconv0(cwd)+`,"command":`+strconv0(bad)+`}`); rerr == nil || rerr.Code != invalidParams {
			t.Fatalf("%q was not refused: %+v", bad, rerr)
		}
	}
	agent := run.book.IssueAgent()
	for _, route := range []string{terminalset.RouteTerminalRun, terminalset.RouteTerminalPrograms} {
		if _, rerr := call(agent, route, `{"ids":["r"],"cwd":"/","command":"ls","words":["ls"]}`); rerr == nil || rerr.Code != forbidden {
			t.Fatalf("an agent called %s: %+v", route, rerr)
		}
	}
}

func TestOnlyProgramsAreNamedAsPrograms(t *testing.T) {
	t.Parallel()
	run, call := terminalTestHub(t, true)
	cwd := t.TempDir()
	for name, mode := range map[string]os.FileMode{"go.sh": 0o755, "notes.sh": 0o644} {
		if err := os.WriteFile(filepath.Join(cwd, name), []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	raw, rerr := call(run.Person, terminalset.RouteTerminalPrograms, `{"cwd":`+strconv0(cwd)+`,"words":["ls","Ls","no-such-program-here","./go.sh","./notes.sh","./missing.sh","$","/bin/ls","/bin"]}`)
	if rerr != nil {
		t.Fatal(rerr)
	}
	var out terminalset.TerminalProgramsOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(out.Runs, " "); got != "ls ./go.sh /bin/ls" {
		t.Fatalf("runs: %q", got)
	}
}
