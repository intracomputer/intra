package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Intra quits or updates while replies are starting. That cuts them; it fails none, and every
// message the hub took is still there when it is back: said, or waiting in the queue.
func TestStoppingTheHubLosesNoMessageThatWasStarting(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	log := &keptLog{also: lineLog{t}}
	config := Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  pluginsFolder(t, repo),
		Log:      log,
	}
	open := func() *engineHub {
		run, err := Start(context.Background(), config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.Close)
		return &engineHub{t: t, run: run}
	}
	cwd := t.TempDir()
	h := open()
	h.thread(cwd)
	for round := range 6 {
		taken := startMany(h, cwd, 12, time.Duration(150+100*round)*time.Millisecond)
		h = open()
		for _, id := range taken {
			raw := string(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, id)))
			if !strings.Contains(raw, "/say hi") || strings.Contains(raw, `"status":"failed"`) {
				t.Errorf("round %d, a message the hub had taken: %s", round, raw)
			}
		}
	}
	if said := log.String(); strings.Contains(said, "turn start failed") {
		t.Errorf("a start outlived its session:\n%s", said)
	}
}

// startMany starts n chats at once, closes the hub after a moment, and names the chats it took.
func startMany(h *engineHub, cwd string, n int, after time.Duration) []string {
	var all sync.WaitGroup
	var mu sync.Mutex
	var taken []string
	url, token := h.run.URL+"/rpc", h.run.Person
	for range n {
		all.Go(func() {
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"threads.start","params":{"provider":"mock","cwd":%q,"text":"/say hi"}}`, cwd)
			request, _ := http.NewRequest("POST", url, strings.NewReader(body))
			request.Header.Set("Authorization", "Bearer "+token)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				return
			}
			defer response.Body.Close()
			var out struct {
				Result struct {
					Thread struct {
						ID string `json:"id"`
					} `json:"thread"`
				} `json:"result"`
			}
			if json.NewDecoder(response.Body).Decode(&out) == nil && out.Result.Thread.ID != "" {
				mu.Lock()
				taken = append(taken, out.Result.Thread.ID)
				mu.Unlock()
			}
		})
	}
	time.Sleep(after)
	h.run.Close()
	all.Wait()
	return taken
}

type keptLog struct {
	mu   sync.Mutex
	kept strings.Builder
	also io.Writer
}

func (l *keptLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept.Write(line)
	return l.also.Write(line)
}

func (l *keptLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.kept.String()
}
