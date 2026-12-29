package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTheScaffoldedProgramServesThroughTheHub: what ./dev new makes, built by the one Blood
// door and served by a real hub: a call answered, bad input refused, the hub called back, and
// the program started again after it is killed.
func TestTheScaffoldedProgramServesThroughTheHub(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plugin := filepath.Join(plugins, "probe")
	for _, step := range [][]string{
		{"node", filepath.Join(repo, "scripts/new-plugin.mjs"), "--into", plugins, "probe"},
		{filepath.Join(repo, "scripts/blood.sh"), "build", plugin},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, step[0], step[1:]...)
		cmd.WaitDelay = 5 * time.Second
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", step, err, out)
		}
	}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	call := contractCaller(t, run)
	add := func(title string) (id, by string) {
		t.Helper()
		result, rerr := call(run.Person, "probe.add", `{"title":"`+title+`"}`)
		if rerr != nil {
			t.Fatalf("probe.add %s: %+v", title, rerr)
		}
		var added struct {
			Item struct{ ID, Title, By string }
		}
		if err := json.Unmarshal(result, &added); err != nil || added.Item.Title != title {
			t.Fatalf("probe.add %s: %v %s", title, err, result)
		}
		return added.Item.ID, added.Item.By
	}
	running := func() int {
		t.Helper()
		out, err := exec.Command("pgrep", "-f", filepath.Join(plugin, "probe-program")).Output()
		pid, perr := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil || perr != nil {
			t.Fatalf("one probe program: %v %v %q", err, perr, out)
		}
		return pid
	}

	id, by := add("first")
	if by != "person" {
		t.Fatalf("by %q", by)
	}
	if _, rerr := call(run.Person, "probe.add", `{"title":"  "}`); rerr == nil || rerr.Code != -32602 || rerr.Message != "title: not empty" {
		t.Fatalf("an empty title: %+v", rerr)
	}
	kept, rerr := call(realHubTrade(t, run, "probe"), "data.get", `{"key":"items/`+id+`"}`)
	if rerr != nil || !strings.Contains(string(kept), `"first"`) {
		t.Fatalf("the item the program kept through data.set: %s %+v", kept, rerr)
	}

	first := running()
	if err := syscall.Kill(first, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); syscall.Kill(first, 0) == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the killed program is still there")
		}
	}
	add("second")
	if again := running(); again == first {
		t.Fatalf("still pid %d", again)
	}
}
