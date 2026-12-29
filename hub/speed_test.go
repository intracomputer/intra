package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestHubSpeed measures the hubs INTRA_SPEED names, a folder each with `test-hub` and `intra`, one beside the other in
// turns (scripts/hub-tests.sh speed). It fails on nothing but a hub that doesn't answer.
func TestHubSpeed(t *testing.T) {
	folders := filepath.SplitList(os.Getenv("INTRA_SPEED"))
	if len(folders) == 0 {
		t.Skip("measured by scripts/hub-tests.sh speed")
	}
	const turns, each = 3, time.Second
	repo, _ := filepath.Abs("..")
	checkout := t.TempDir()
	if out, err := exec.Command("git", "-C", checkout, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	at, _ := json.Marshal(map[string]string{"cwd": checkout})
	type hub struct {
		run   *Running
		intra string
		took  map[string][]float64
	}
	var hubs []*hub
	for _, folder := range folders {
		t.Setenv("INTRA_TEST_HUB", filepath.Join(folder, "test-hub"))
		root := t.TempDir()
		run, err := Start(context.Background(), Config{
			Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root,
			Plugins: pluginsFolder(t, repo), Log: lineLog{t},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.Close)
		file, _ := json.Marshal(map[string]string{"url": run.URL, "token": run.Person})
		if err := os.WriteFile(filepath.Join(root, "hub"), file, 0o600); err != nil {
			t.Fatal(err)
		}
		hubs = append(hubs, &hub{run, filepath.Join(folder, "intra"), map[string][]float64{}})
	}
	rows := []string{"state.get, 1 connection, calls/s", "state.get, 16 connections, calls/s", "git.status, 1 connection, calls/s", "intra to its answer, ms", "500 quiet streams, CPU ms in 2 s", "500 quiet streams, MB"}
	for turn := range turns {
		for i := range hubs {
			// Each turn another goes first.
			h := hubs[(i+turn)%len(hubs)]
			note := func(row int, value float64) { h.took[rows[row]] = append(h.took[rows[row]], value) }
			note(0, callsASecond(t, h.run, "state.get", "{}", 1, each))
			note(1, callsASecond(t, h.run, "state.get", "{}", 16, each))
			note(2, callsASecond(t, h.run, "git.status", string(at), 1, each))
			var starts []float64
			for range 7 {
				started := time.Now()
				cmd := exec.Command(h.intra, "hub", "state.get")
				cmd.Env = append(os.Environ(), "INTRA_ROOT="+h.run.root)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s: %v: %s", h.intra, err, out)
				}
				starts = append(starts, float64(time.Since(started).Microseconds())/1000)
			}
			note(3, median(starts))
		}
	}
	for _, h := range hubs {
		cpu, memory := quietStreams(t, h.run, 500, 2*time.Second)
		h.took[rows[4]], h.took[rows[5]] = []float64{cpu}, []float64{memory}
	}
	var table strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&table, "\n%-36s", row)
		for _, h := range hubs {
			fmt.Fprintf(&table, " %12.1f", median(h.took[row]))
		}
	}
	t.Log(table.String())
}

func median(of []float64) float64 {
	sorted := slices.Sorted(slices.Values(of))
	return sorted[len(sorted)/2]
}

func speedSocket(t *testing.T, run *Running) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(run.URL, "http")+"/socket",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + run.Person}}})
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(1 << 24)
	return c
}

// callsASecond has that many connections call one after another for a while.
func callsASecond(t *testing.T, run *Running, method, params string, connections int, during time.Duration) float64 {
	t.Helper()
	question := []byte(`{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`)
	ask := func(c *websocket.Conn) error {
		if err := c.Write(context.Background(), websocket.MessageText, question); err != nil {
			return err
		}
		_, answer, err := c.Read(context.Background())
		if err == nil && !strings.Contains(string(answer), `"result"`) {
			return fmt.Errorf("%s: %s", method, answer)
		}
		return err
	}
	var sockets []*websocket.Conn
	for range connections {
		c := speedSocket(t, run)
		defer c.CloseNow()
		// The first call may start the program.
		if err := ask(c); err != nil {
			t.Fatal(err)
		}
		sockets = append(sockets, c)
	}
	var calls atomic.Int64
	var all sync.WaitGroup
	started := time.Now()
	for _, c := range sockets {
		all.Go(func() {
			for time.Since(started) < during {
				if err := ask(c); err != nil {
					t.Error(err)
					return
				}
				calls.Add(1)
			}
		})
	}
	all.Wait()
	return float64(calls.Load()) / time.Since(started).Seconds()
}

// quietStreams is what the hub's process spends while that many callers follow and nothing changes.
func quietStreams(t *testing.T, run *Running, streams int, during time.Duration) (cpuMs, megabytes float64) {
	t.Helper()
	for i := range streams {
		c := speedSocket(t, run)
		defer c.CloseNow()
		question := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"data.list","params":{"plugin":"git","prefix":"","watch":true}}`, i+1)
		if err := c.Write(context.Background(), websocket.MessageText, []byte(question)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Read(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(500 * time.Millisecond)
	pid := strconv.Itoa(run.line.cmd.Process.Pid)
	before, _ := spent(t, pid)
	time.Sleep(during)
	after, memory := spent(t, pid)
	return after - before, memory
}

// spent is a process's CPU time so far in ms and its memory in MB, as ps tells them.
func spent(t *testing.T, pid string) (cpuMs, megabytes float64) {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-o", "time=,rss=", "-p", pid).Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) != 2 {
		t.Fatalf("ps %s: %v: %s", pid, err, out)
	}
	for _, part := range strings.Split(fields[0], ":") {
		n, _ := strconv.ParseFloat(part, 64)
		cpuMs = cpuMs*60 + n
	}
	kilobytes, _ := strconv.ParseFloat(fields[1], 64)
	return cpuMs * 1000, kilobytes / 1024
}
