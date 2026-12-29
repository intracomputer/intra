package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// What the door does with a program's answers, through a hub that runs. The program is this test's
// own: it attaches as the shell does and serves the browser set, so it can answer as badly as it likes.

// A route of the browser set that streams.
const browserStream = "browser.downloads"

const browserTick = `{"jsonrpc":"2.0","method":"event","params":{"call":1,"event":"tick","data":1}}`

// attachProgram starts a hub and attaches a program whose every call but the hello is `answer`'s.
func attachProgram(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, body []byte, asked envelope)) *Running {
	t.Helper()
	return attachProgramOf(t, "browser", t.TempDir(), answer)
}

func attachProgramOf(t *testing.T, name, root string, answer func(w http.ResponseWriter, r *http.Request, body []byte, asked envelope)) *Running {
	t.Helper()
	repo, _ := filepath.Abs("..")
	var served []byte
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var asked envelope
		_ = json.Unmarshal(body, &asked)
		if asked.Method == "program.routes" {
			w.Header().Set("content-type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"sets":[%s]}}`, asked.ID, served)
			return
		}
		answer(w, r, body, asked)
	}))
	t.Cleanup(program.Close)
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: t.TempDir(), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	set := run.Hub.Registry.Contract()[name]
	served, _ = json.Marshal(map[string]any{"set": name, "version": set.Version, "routes": set.Routes})
	attached, _ := io.ReadAll(doorCall(t, run, "program.attach", `{"name":"shell","base":"`+program.URL+`","sets":["`+name+`"]}`).Body)
	if !strings.Contains(string(attached), `"refused":[]`) {
		t.Fatalf("attach: %s", attached)
	}
	return run
}

func doorCall(t *testing.T, run *Running, method, params string) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
	req.Header.Set("Authorization", "Bearer "+run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func ticks(count int) func(http.ResponseWriter, *http.Request, []byte, envelope) {
	return func(w http.ResponseWriter, _ *http.Request, _ []byte, asked envelope) {
		w.Header().Set("content-type", ndjson)
		for range count {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","method":"event","params":{"call":%s,"event":"tick","data":1}}`+"\n", asked.ID)
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"count":%d}}`+"\n", asked.ID, count)
	}
}

// A number keeps its digits and an object its order: the hub passes params on, and never reads them over.
func TestTheDoorPassesParamsOnAsTheyAre(t *testing.T) {
	t.Parallel()
	got := make(chan []byte, 1)
	run := attachProgram(t, func(w http.ResponseWriter, _ *http.Request, body []byte, asked envelope) {
		var plain bytes.Buffer
		_ = json.Compact(&plain, asked.Params)
		got <- plain.Bytes()
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{}}`, asked.ID)
	})
	doorCall(t, run, "browser.tabs", `{"b":1,  "a":[2.50,"é",12345678901234567890]}`)
	if params := string(<-got); params != `{"b":1,"a":[2.50,"é",12345678901234567890]}` {
		t.Fatalf("the program got %s", params)
	}
}

func TestTheDoorStreamsLineByLine(t *testing.T) {
	t.Parallel()
	run := attachProgram(t, ticks(3))
	resp := doorCall(t, run, browserStream, `{}`)
	if kind := resp.Header.Get("content-type"); kind != ndjson {
		t.Fatalf("content-type %s", kind)
	}
	body, _ := io.ReadAll(resp.Body)
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], `"event":"tick"`) || !strings.Contains(lines[3], `"result":{"count":3}`) {
		t.Fatalf("lines: %q", lines)
	}
}

func TestTheSocketStreamsRefusesAndCancels(t *testing.T) {
	t.Parallel()
	gone := make(chan struct{})
	run := attachProgram(t, func(w http.ResponseWriter, r *http.Request, body []byte, asked envelope) {
		if !strings.Contains(string(asked.Params), "stay") {
			ticks(2)(w, r, body, asked)
			return
		}
		w.Header().Set("content-type", ndjson)
		fmt.Fprintln(w, browserTick)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(gone)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(run.URL, "http")+"/socket", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + run.Person}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	say := func(message string) {
		if err := conn.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	hear := func(want string) {
		t.Helper()
		if _, got, err := conn.Read(ctx); err != nil || !strings.Contains(string(got), want) {
			t.Fatalf("got %s (%v), want %s", got, err, want)
		}
	}
	say(`{"jsonrpc":"2.0","id":2,"method":"` + browserStream + `","params":{}}`)
	hear(`"event":"tick"`)
	hear(`"event":"tick"`)
	hear(`"result":{"count":2}`)
	say(`{"jsonrpc":"2.0","id":3,"method":"nope.nope","params":{}}`)
	hear(`"code":-32601`)
	say(`{"jsonrpc":"2.0","method":"cancel","params":{"call":99}}`)
	say(`{"jsonrpc":"2.0","id":4,"method":"` + browserStream + `","params":{"stay":true}}`)
	hear(`"event":"tick"`)
	say(`{"jsonrpc":"2.0","method":"cancel","params":{"call":4}}`)
	select {
	case <-gone:
	case <-ctx.Done():
		t.Fatal("the program still sends to a call that was cancelled")
	}
}

// A keep-alive is a blank line. Written with an event, or before half of the next one, it must not hold
// that event back: a quiet stream would show nothing until its next change.
func TestAnEventArrivesWhateverIsWrittenBesideIt(t *testing.T) {
	t.Parallel()
	for name, wrote := range map[string]string{
		"a keep-alive":     browserTick + "\n\n",
		"half an event":    browserTick + "\n" + browserTick[:20],
		"alive, then half": browserTick + "\n\n" + browserTick[:20],
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := attachProgram(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ envelope) {
				w.Header().Set("content-type", ndjson)
				fmt.Fprint(w, wrote)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			})
			resp := doorCall(t, run, browserStream, `{}`)
			line, err := bufio.NewReader(resp.Body).ReadString('\n')
			if err != nil || strings.TrimSpace(line) != browserTick {
				t.Fatalf("the event did not arrive: %q (%v)", line, err)
			}
			_ = resp.Body.Close()
		})
	}
}

// A line without an end is held to a plain answer's size, or a program could fill the hub's memory.
func TestALineWithoutAnEndIsRefused(t *testing.T) {
	t.Parallel()
	run := attachProgram(t, func(w http.ResponseWriter, _ *http.Request, _ []byte, _ envelope) {
		w.Header().Set("content-type", ndjson)
		_, _ = io.WriteString(w, browserTick[:len(browserTick)-2]+`"`+strings.Repeat("x", maxMessage+1<<20)+"\n")
	})
	body, _ := io.ReadAll(io.LimitReader(doorCall(t, run, browserStream, `{}`).Body, maxMessage))
	if len(body) >= maxMessage || !strings.Contains(string(body), `"code":-32004`) {
		t.Fatalf("answered %d bytes: %.200q", len(body), body)
	}
}

// An attached program that breaks off is asked again what it serves before it gets the next call.
func TestAnAttachedProgramIsCheckedAgainWhenItComesBack(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	registry, _, err := LoadRegistry(filepath.Join(repo, "contract/generated"))
	if err != nil {
		t.Fatal(err)
	}
	set := registry.Contract()["providers"]
	var version atomic.Value
	version.Store(set.Version)
	var broken atomic.Bool
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var asked envelope
		_ = json.NewDecoder(r.Body).Decode(&asked)
		if broken.Load() {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("content-type", "application/json")
		if asked.Method == "program.routes" {
			served, _ := json.Marshal(map[string]any{"set": "providers", "version": version.Load(), "routes": set.Routes})
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"sets":[%s]}}`, asked.ID, served)
			return
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"threads":[]}}`, asked.ID)
	}))
	t.Cleanup(program.Close)
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	said := func(method, params string) string {
		t.Helper()
		body, _ := io.ReadAll(doorCall(t, run, method, params).Body)
		return string(body)
	}
	attach := `{"name":"shell","base":"` + program.URL + `","sets":["providers"]}`
	version.Store("0.0.1")
	if got := said("program.attach", attach); !strings.Contains(got, `"error"`) {
		t.Fatalf("attached with another contract: %s", got)
	}
	version.Store(set.Version)
	said("program.attach", attach)
	if got := said("threads.list", `{}`); !strings.Contains(got, `"threads"`) {
		t.Fatalf("threads.list: %s", got)
	}
	broken.Store(true)
	if got := said("threads.list", `{}`); !strings.Contains(got, `"code":-32004`) {
		t.Fatalf("a broken program answered: %s", got)
	}
	broken.Store(false)
	version.Store("0.0.1")
	if got := said("threads.list", `{}`); !strings.Contains(got, `"code":-32004`) {
		t.Fatalf("it came back with another contract and was believed: %s", got)
	}
	version.Store(set.Version)
	until(t, "it answers again", func() bool { return strings.Contains(said("threads.list", `{}`), `"threads"`) })
}

// A set no program serves is said so, and the hub answers none of it itself.
func TestARouteNobodyServesIsSaid(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	for _, route := range []string{"git.status", "terminal.start", "threads.list"} {
		if body, _ := io.ReadAll(doorCall(t, run, route, `{}`).Body); !strings.Contains(string(body), `"code":-32004`) {
			t.Errorf("%s: %s", route, body)
		}
	}
}

// The person's connection drops while a message is on its way: it is still sent, once, and what was said
// doesn't stay on disk.
func TestAMessageIsSentThoughItsSenderIsGone(t *testing.T) {
	t.Parallel()
	entered, gone := make(chan struct{}), make(chan struct{})
	keys := make(chan string, 16)
	var calls atomic.Int32
	root := t.TempDir()
	run := attachProgramOf(t, "providers", root, func(w http.ResponseWriter, _ *http.Request, _ []byte, asked envelope) {
		if asked.Method != "threads.send" {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{}}`, asked.ID)
			return
		}
		var params struct{ IdempotencyKey string }
		_ = json.Unmarshal(asked.Params, &params)
		if calls.Add(1) == 1 {
			close(entered)
			<-gone
		}
		keys <- params.IdempotencyKey
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"runId":"r"}}`, asked.ID)
	})
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	left := make(chan error, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"threads.send","params":{"threadId":"t1","text":"hello there"}}`))
		req.Header.Set("Authorization", "Bearer "+run.Person)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		left <- err
	}()
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("the message never reached the program")
	}
	leave()
	if <-left == nil {
		t.Fatal("the sender got an answer")
	}
	time.Sleep(200 * time.Millisecond) // The hub has seen the connection end.
	close(gone)
	kept := func() string {
		files, _ := filepath.Glob(filepath.Join(root, "runs", "*.json"))
		if len(files) != 1 {
			return ""
		}
		raw, _ := os.ReadFile(files[0])
		return string(raw)
	}
	until(t, "the message is sent", func() bool {
		return strings.Contains(strings.ReplaceAll(kept(), " ", ""), `"status":"completed"`)
	})
	if strings.Contains(kept(), "hello there") {
		t.Fatal("what was said stays on disk")
	}
	first := <-keys
	for len(keys) > 0 {
		if again := <-keys; again != first {
			t.Fatalf("sent as two messages: %q and %q", first, again)
		}
	}
}

// A socket sets no header for each call, so the call itself carries its trace.
func TestACallOnTheSocketJoinsItsTrace(t *testing.T) {
	t.Parallel()
	told := make(chan string, 1)
	run := attachProgram(t, func(w http.ResponseWriter, r *http.Request, _ []byte, asked envelope) {
		told <- r.Header.Get("Traceparent")
		// Over its budget: of the others only one in 64 is kept.
		time.Sleep(700 * time.Millisecond)
		w.Header().Set("content-type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tabs":[]}}`, asked.ID)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(run.URL, "http")+"/socket", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + run.Person}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	const trace = "0af7651916cd43dd8448eb211c80319c"
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"jsonrpc":"2.0","id":1,"method":"browser.tabs","traceparent":"00-`+trace+`-b7ad6b7169203331-01","params":{}}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-told; !strings.Contains(got, trace) {
		t.Fatalf("the program was told of trace %q", got)
	}
	body, _ := io.ReadAll(doorCall(t, run, "perf.trace", `{"traceId":"`+trace+`"}`).Body)
	if !strings.Contains(string(body), `"route":"browser.tabs"`) {
		t.Fatalf("perf.trace: %s", body)
	}
}
