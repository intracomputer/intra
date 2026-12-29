package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A hub, and a shell that has not attached to it yet: `acted` counts what was done to it.
func hubAndShell(t *testing.T, limits Limits) (run *Running, shell *httptest.Server, acted *atomic.Int32, call func(token, method, params string) (result, rerr string)) {
	t.Helper()
	acted = &atomic.Int32{}
	repo, _ := filepath.Abs("..")
	var browser []byte
	shell = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var env envelope
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &env)
		w.Header().Set("content-type", "application/json")
		if env.Method == "browser.activate" {
			acted.Add(1)
		}
		switch env.Method {
		case "program.routes":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"sets":[%s]}}`, env.ID, browser)
		default:
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"sequence":1,"tabs":[]}}`, env.ID)
		}
	}))
	t.Cleanup(shell.Close)

	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t}, Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { run.Close() })
	set := run.Hub.Registry.Contract()["browser"]
	browser, _ = json.Marshal(map[string]any{"set": "browser", "version": set.Version, "routes": set.Routes})
	call = func(token, method, params string) (result, rerr string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc",
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer struct{ Result, Error json.RawMessage }
		_ = json.NewDecoder(resp.Body).Decode(&answer)
		return string(answer.Result), string(answer.Error)
	}
	return run, shell, acted, call
}

// Who asks a browser that never comes is told so after a while, and what it asked for is not done once it does come.
func TestNobodyWaitsForeverForAShell(t *testing.T) {
	t.Parallel()
	run, shell, acted, call := hubAndShell(t, Limits{ShellMs: 700})
	began := time.Now()
	if _, rerr := call(run.Person, "browser-native.activate", `{"tab":"1"}`); !strings.Contains(rerr, "-32004") {
		t.Fatalf("no shell came: %s", rerr)
	}
	if took := time.Since(began); took < 600*time.Millisecond || took > 9*time.Second {
		t.Fatalf("told after %s", took)
	}
	if result, rerr := call(run.Person, "program.attach", `{"name":"shell","base":"`+shell.URL+`","sets":["browser"]}`); result != `{"refused":[]}` {
		t.Fatalf("attach: %s %s", result, rerr)
	}
	if result, rerr := call(run.Person, "browser-native.tabs", `{}`); !strings.Contains(result, `"tabs"`) {
		t.Fatalf("after a late shell: %s %s", result, rerr)
	}
	if n := acted.Load(); n != 0 {
		t.Fatalf("what was refused was done later, %d times", n)
	}
}

// The shell is not a manifest program: it attaches itself, its routes answer through the hub, and
// detaching takes them away. Only the person may, and only from this machine.
func TestShellAttachesAndDetaches(t *testing.T) {
	t.Parallel()
	run, shell, acted, call := hubAndShell(t, Limits{})
	attach := `{"name":"shell","base":"` + shell.URL + `","sets":["browser"]}`

	// Even a plug-in granted the permission may not: attaching is the person's.
	if err := run.book.Declare(Manifest{Plugin: "board", Permissions: []string{"program.attach"}}); err != nil {
		t.Fatal(err)
	}
	if err := run.book.Grant("board", "program.attach"); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("board")
	if _, rerr := call(plugin, "program.attach", attach); !strings.Contains(rerr, "-32003") {
		t.Fatalf("a plug-in attached: %s", rerr)
	}
	if _, rerr := call(run.Person, "program.attach", `{"name":"shell","base":"http://example.com"}`); !strings.Contains(rerr, "-32602") {
		t.Fatalf("an off-machine base attached: %s", rerr)
	}
	if _, rerr := call(run.Person, "program.attach", `{"name":"shell","base":"`+shell.URL+`","sets":["browser","theme"]}`); !strings.Contains(rerr, `did not answer declared set \"theme\"`) {
		t.Fatalf("a shell not serving a set it named attached: %s", rerr)
	}
	// Who asks the browser before the shell is there is told once it is, and need not ask again.
	early := make(chan string, 3)
	for route, params := range map[string]string{"browser-native.tabs": `{}`, "browser-native.profile-shown": `{}`, "browser-native.activate": `{"tab":"1"}`} {
		go func() {
			result, rerr := call(run.Person, route, params)
			early <- result + rerr
		}()
	}
	select {
	case said := <-early:
		t.Fatalf("answered before the shell attached: %s", said)
	case <-time.After(200 * time.Millisecond):
	}
	if result, rerr := call(run.Person, "program.attach", attach); result != `{"refused":[]}` {
		t.Fatalf("attach: %s %s", result, rerr)
	}
	for range 3 {
		if said := <-early; !strings.Contains(said, `"tabs"`) {
			t.Fatalf("a call that came before the shell: %s", said)
		}
	}
	if n := acted.Load(); n != 1 {
		t.Fatalf("a call that changes something reached the shell %d times", n)
	}
	if result, rerr := call(run.Person, "browser.tabs", `{}`); !strings.Contains(result, `"tabs"`) {
		t.Fatalf("browser.tabs through the attached shell: %s %s", result, rerr)
	}
	// One that says again where it listens did not start again; at another address it did.
	again := httptest.NewServer(shell.Config.Handler)
	t.Cleanup(again.Close)
	for _, one := range []struct{ base, restarts string }{{shell.URL, `"restarts":0`}, {again.URL, `"restarts":1`}, {again.URL, `"restarts":1`}} {
		if result, rerr := call(run.Person, "program.attach", `{"name":"shell","base":"`+one.base+`","sets":["browser"]}`); result != `{"refused":[]}` {
			t.Fatalf("attach again: %s %s", result, rerr)
		}
		if result, _ := call(run.Person, "perf.programs", `{}`); !strings.Contains(result, one.restarts) {
			t.Fatalf("attached at %s, want %s: %s", one.base, one.restarts, result)
		}
	}
	if result, _ := call(run.Person, "program.detach", `{"name":"shell"}`); result != `{"detached":true}` {
		t.Fatalf("detach: %s", result)
	}
	if _, rerr := call(run.Person, "browser.tabs", `{}`); !strings.Contains(rerr, "-32004") {
		t.Fatalf("browser.tabs answered after detach: %s", rerr)
	}
	// It left: nobody waits for it.
	if _, rerr := call(run.Person, "browser-native.activate", `{"tab":"1"}`); !strings.Contains(rerr, "-32004") {
		t.Fatalf("a call after detach: %s", rerr)
	}
}
