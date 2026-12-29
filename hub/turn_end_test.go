package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// A turn always ends (#1143): when the provider's process dies in the middle of a reply, the thread
// leaves "running" at once and says why. Before, it stayed "running" for good.
func TestThreadLeavesWorkingWhenItsProviderDies(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "pid")
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_HANGS="+pidFile)
	thread := startClaude(t, h, "go")

	type standing struct {
		Status  string `json:"status"`
		Outcome string `json:"outcome"`
		Error   string `json:"error"`
	}
	var last json.RawMessage
	stands := func() standing {
		last = h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread))
		var snap struct {
			Thread standing `json:"thread"`
		}
		if err := json.Unmarshal(last, &snap); err != nil {
			t.Fatalf("threads.follow: %s (%v)", last, err)
		}
		return snap.Thread
	}
	waitFor := func(what string, within time.Duration, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(within); !ok(); time.Sleep(25 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out after %v waiting for %s: %s", within, what, last)
			}
		}
	}

	var pid int
	waitFor("the provider to take the message", 30*time.Second, func() bool {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(string(b))
		return pid > 0
	})
	waitFor("the thread to show running", 10*time.Second, func() bool { return stands().Status == "running" })
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor("the thread to leave running after its provider died", 3*time.Second, func() bool { return stands().Status != "running" })
	t.Logf("after the provider died: %s", last)
}
