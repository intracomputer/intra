package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A chat nobody has open reads as working in the list from its first message to its last word (#1473).
func TestAChatInTheBackgroundReadsAsWorkingUntilItEnds(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	ctx, stop := context.WithTimeout(context.Background(), 60*time.Second)
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"threads.list","params":{"watch":true}}`))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := h.must("threads.start", fmt.Sprintf(`{"provider":"mock","model":"mock-1","cwd":%q,"text":"/stream 3"}`, t.TempDir()))
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", out, err)
	}
	var seen []string
	lines := bufio.NewReader(resp.Body)
	for len(seen) == 0 || seen[len(seen)-1] != "idle" {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatalf("the list ended after %v: %v", seen, err)
		}
		if status := statusIn(line, started.Thread.ID); status != "" && (len(seen) == 0 || seen[len(seen)-1] != status) {
			seen = append(seen, status)
		}
	}
	if strings.Join(seen, " ") != "running idle" {
		t.Fatalf("the list showed the chat as %v", seen)
	}
}

// statusIn is how a line of the list's stream shows the thread, or nothing before its first reply.
func statusIn(line, thread string) string {
	type row struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Reply  string `json:"latestRunId"`
	}
	var told struct {
		Params struct {
			Data struct {
				Thread  row   `json:"thread"`
				Threads []row `json:"threads"`
			} `json:"data"`
		} `json:"params"`
	}
	if json.Unmarshal([]byte(line), &told) != nil {
		return ""
	}
	for _, each := range append(told.Params.Data.Threads, told.Params.Data.Thread) {
		if each.ID == thread && each.Reply != "" {
			return each.Status
		}
	}
	return ""
}
