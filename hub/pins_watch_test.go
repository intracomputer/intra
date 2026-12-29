package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	hubset "intra/contract/generated/hub"
)

// TestThreadsPinnedWatch streams threads.pinned: the snapshot first, then pins.changed
// with the whole list when a pin lands through a separate threads.pin call (#451 — a pin
// made outside Code's row menu reaches every watcher at once).
func TestThreadsPinnedWatch(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  t.TempDir(),
		Log:      lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	post := func(ctx context.Context, method, params string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc",
			strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watch := post(ctx, hubset.RouteThreadsPinned, `{"watch":true}`)
	defer watch.Body.Close()
	if !strings.HasPrefix(watch.Header.Get("content-type"), ndjson) {
		t.Fatalf("content-type %q, want a stream", watch.Header.Get("content-type"))
	}
	lines := bufio.NewReader(watch.Body)
	next := func() streamed {
		t.Helper()
		line, err := lines.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var msg streamed
		if err := json.Unmarshal(line, &msg); err != nil {
			t.Fatalf("stream line %s: %v", line, err)
		}
		return msg
	}
	if first := next(); first.Params.Event != "snapshot" || !strings.Contains(string(first.Params.Data), `"threadIds":[]`) {
		t.Fatalf("first message %+v, want the empty snapshot", first)
	}

	pin := post(context.Background(), hubset.RouteThreadsPin, `{"threadId":"t1","pinned":true}`)
	pin.Body.Close()
	if changed := next(); changed.Params.Event != "pins.changed" || !strings.Contains(string(changed.Params.Data), `"t1"`) {
		t.Fatalf("after pin %+v, want pins.changed naming t1", changed)
	}

	unpin := post(context.Background(), hubset.RouteThreadsPin, `{"threadId":"t1","pinned":false}`)
	unpin.Body.Close()
	if changed := next(); changed.Params.Event != "pins.changed" || !strings.Contains(string(changed.Params.Data), `"threadIds":[]`) {
		t.Fatalf("after unpin %+v, want pins.changed with the empty list", changed)
	}

	// Without watch the call still answers once with the list.
	plain := post(context.Background(), hubset.RouteThreadsPinned, `{}`)
	defer plain.Body.Close()
	var msg struct {
		Result hubset.ThreadsPinnedOutput `json:"result"`
	}
	if err := json.NewDecoder(plain.Body).Decode(&msg); err != nil {
		t.Fatalf("plain threads.pinned: %v", err)
	}
	if len(msg.Result.ThreadIds) != 0 {
		t.Fatalf("plain threads.pinned %v, want empty after the unpin", msg.Result.ThreadIds)
	}
}
