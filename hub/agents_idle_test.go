package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// With no turn running, and a chat and the lists open and watched as Code has them, the agents
// program sleeps until something is written.
func TestAnIdleAgentsProgramUsesNoCPU(t *testing.T) {
	const quiet, share = 6 * time.Second, 0.005
	h := startEngineHub(t)
	thread := h.thread(t.TempDir())
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"hello"}`, thread))
	followUntilIdle(t, h, thread)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	for _, open := range []string{
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"threads.follow","params":{"threadId":%q,"watch":true}}`, thread),
		`{"jsonrpc":"2.0","id":2,"method":"threads.list","params":{"watch":true}}`,
		`{"jsonrpc":"2.0","id":3,"method":"providers.list","params":{"watch":true}}`,
	} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc", strings.NewReader(open))
		req.Header.Set("Authorization", "Bearer "+h.run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if _, err := resp.Body.Read(make([]byte, 1)); err != nil {
			t.Fatalf("%s did not open: %v", open, err)
		}
	}
	pid := h.run.Programs.Program("agents", "routes").PID()
	// What opening them set off settles first.
	time.Sleep(time.Second)
	before := cpuOf(t, pid)
	time.Sleep(quiet)
	used := cpuOf(t, pid) - before
	t.Logf("%v of CPU in %v idle", used, quiet)
	if used > time.Duration(share*float64(quiet)) {
		t.Fatalf("an idle agents program used %v of CPU in %v: %.1f%% of a core", used, quiet, 100*float64(used)/float64(quiet))
	}
}

// cpuOf reads ps's minutes:seconds.hundredths.
func cpuOf(t *testing.T, pid int) time.Duration {
	t.Helper()
	out, err := exec.Command("ps", "-o", "time=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("ps %d: %v", pid, err)
	}
	minutes, seconds, _ := strings.Cut(strings.TrimSpace(string(out)), ":")
	used, err := time.ParseDuration(minutes + "m" + seconds + "s")
	if err != nil {
		t.Fatalf("ps said %q: %v", out, err)
	}
	return used
}
