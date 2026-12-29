package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Computer use is off until the person turns it on, and while it is off its program is not there: not when the hub starts,
// not when the app looks, not when an agent asks. On, it still comes only with an agent's own call; turned off, it ends at
// once and stays away. A stand-in serves in its place and notes each of its runs, so nothing here touches the Mac.
func TestTheProgramOfComputerUseIsThereOnlyWhileItIsOn(t *testing.T) {
	t.Parallel()
	bin, err := gostub()
	if err != nil {
		t.Fatalf("the stand-in program: %v %s", err, bin)
	}
	repo, _ := filepath.Abs("..")
	base := t.TempDir()
	folder, runs, sets := filepath.Join(base, "plugins/computer"), filepath.Join(base, "runs"), filepath.Join(base, "sets.json")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	var set struct{ Version string }
	if raw, err := os.ReadFile(filepath.Join(repo, "contract/generated/computer/catalogue.json")); err != nil || json.Unmarshal(raw, &set) != nil {
		t.Fatalf("no contract of computer use: %v", err)
	}
	manifest := func(more string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, "plugin.json"), []byte(`{"name":"Computer","provides":["computer@0"],"programs":{"routes":{"command":["./run"]`+more+`}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Also one that asks to be there from the start is not, while it is off.
	manifest(`,"warm":true`)
	for path, text := range map[string]string{
		filepath.Join(folder, "run"): "#!/bin/sh\necho $$ >> '" + runs + "'\nexec '" + bin + "'\n",
		sets:                         `[{"set":"computer","version":"` + set.Version + `","routes":["computer.view","computer.activity","computer.answer","computer.allowed","computer.allow"]}]`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	start := func() *Running {
		t.Helper()
		run, err := Start(context.Background(), Config{
			Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: filepath.Join(base, "root"), Plugins: filepath.Join(base, "plugins"), Log: lineLog{t},
			Env: map[string][]string{"computer": {"STUB_SETS=" + sets}},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.Close)
		return run
	}
	run := start()
	pids := func() []string {
		raw, _ := os.ReadFile(runs)
		return strings.Fields(string(raw))
	}
	says := func(token, method, params, want string) {
		t.Helper()
		out, refused := contractCaller(t, run)(token, method, params)
		said := string(out)
		if refused != nil {
			said = refused.Message
		}
		if !strings.Contains(said, want) {
			t.Errorf("%s: %q, not %q", method, said, want)
		}
	}
	agent := run.book.IssueThreadAgent("a-chat")
	away := func(when string) {
		t.Helper()
		before := len(pids())
		says(run.Person, "computer.activity", `{}`, `"windows":[]`)
		says(run.Person, "computer.answer", `{"id":"1","answer":"once"}`, "Computer use is off")
		says(agent, "computer.view", `{"window":"Notes"}`, "Computer use is off")
		says(run.Person, "computer.allowed", `{}`, "Computer use is off")
		says(run.Person, "computer.allow", `{"what":"act"}`, "Computer use is off")
		says(run.Person, "computer.settings", `{}`, `{"on":false}`)
		time.Sleep(300 * time.Millisecond)
		if now := len(pids()); now != before {
			t.Fatalf("%s: it was started %d times", when, now-before)
		}
	}
	away("never turned on")

	// The real one does not ask for it: on, it comes with an agent's own call.
	run.Close()
	manifest("")
	run = start()
	says(run.Person, "computer.settings-set", `{"on":true}`, `{"on":true}`)
	time.Sleep(300 * time.Millisecond)
	if n := len(pids()); n != 0 {
		t.Fatalf("turning it on started it %d times", n)
	}
	// It does not outlast the hub, and no kept file turns it on.
	run.Close()
	kept := filepath.Join(base, "root/data/computer")
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "computer.json"), []byte(`{"on":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run = start()
	agent = run.book.IssueThreadAgent("a-chat")
	says(run.Person, "computer.settings", `{}`, `{"on":false}`)
	says(agent, "computer.view", `{"window":"Notes"}`, "Computer use is off")
	says(run.Person, "computer.settings-set", `{"on":true}`, `{"on":true}`)
	says(run.Person, "computer.activity", `{}`, `"windows":[]`)
	time.Sleep(300 * time.Millisecond)
	if n := len(pids()); n != 0 {
		t.Fatalf("on, it was started %d times before anybody needed it", n)
	}
	// The stand-in knows no such route, which is how one hears that it was asked.
	says(agent, "computer.view", `{"window":"Notes"}`, "unknown route")
	if n := len(pids()); n != 1 {
		t.Fatalf("an agent's call started it %d times", n)
	}
	says(run.Person, "computer.settings-set", `{"on":false}`, `{"on":false}`)
	pid, _ := strconv.Atoi(pids()[0])
	until(t, "it ended", func() bool { return pid > 0 && syscall.Kill(pid, 0) != nil })
	away("turned off")
	run.Close()
	manifest(`,"warm":true`)
	run = start()
	agent = run.book.IssueThreadAgent("a-chat")
	away("off, after another start")
}
