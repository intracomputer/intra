package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type lineLog struct{ t *testing.T }

func (l lineLog) Write(b []byte) (int, error) {
	l.t.Log(strings.TrimRight(string(b), "\n"))
	return len(b), nil
}

// The wired hub on throwaway paths, serving the theme itself and running plugins/agents' mock behind
// the shim: routes answer through it, a plug-in cannot reach another's data, and perf sees it all.
func TestWiredHub(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	plugins := pluginsFolder(t, repo, "plugins/theme")

	started := time.Now()
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     root,
		Plugins:  plugins,
		Log:      lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	raw, err := os.ReadFile(filepath.Join(root, "hub"))
	if err != nil {
		t.Fatalf("address file: %v", err)
	}
	t.Logf("hub start to address file: %s", time.Since(started).Round(time.Millisecond))
	var addr address
	if err := json.Unmarshal(raw, &addr); err != nil || addr.URL != run.URL || addr.Token == "" {
		t.Fatalf("address file %s", raw)
	}

	call := func(token, method, params string, header ...string) map[string]json.RawMessage {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, addr.URL+"/rpc",
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+token)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer map[string]json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return answer
	}
	result := func(answer map[string]json.RawMessage, method string) string {
		t.Helper()
		if answer["error"] != nil || answer["result"] == nil {
			t.Fatalf("%s: %s", method, answer["error"])
		}
		return string(answer["result"])
	}

	const trace = "0af7651916cd43dd8448eb211c80319c"
	for range sampleEvery {
		result(call(addr.Token, "theme.get", `{}`, "traceparent", "00-"+trace+"-b7ad6b7169203331-01"), "theme.get")
	}
	if threads := result(call(addr.Token, "threads.list", `{}`), "threads.list"); !strings.Contains(threads, `"threads"`) {
		t.Fatalf("threads.list: %s", threads)
	}

	result(call(addr.Token, "theme.set", `{"theme":null,"mode":"dark"}`), "theme.set")

	theme, err := run.book.Issue("theme")
	if err != nil {
		t.Fatal(err)
	}
	result(call(theme, "data.set", `{"key":"note","value":1}`), "data.set")
	refused := call(theme, "data.get", `{"plugin":"agents","key":"note"}`)
	var rerr struct{ Code int }
	if err := json.Unmarshal(refused["error"], &rerr); err != nil || rerr.Code != forbidden {
		t.Fatalf("theme reaching the Agents plug-in's data: %v", refused)
	}
	if answer := call("nobody", "theme.get", `{}`); answer["error"] == nil {
		t.Fatalf("an unknown token got through: %v", answer)
	}

	if io := result(call(addr.Token, "perf.io", `{"plugin":"theme"}`), "perf.io"); !strings.Contains(io, `"storage.read"`) || !strings.Contains(io, `"data.set"`) {
		t.Fatalf("perf.io: %s", io)
	}
	if traces := result(call(addr.Token, "perf.trace", `{"traceId":"`+trace+`"}`), "perf.trace"); !strings.Contains(traces, `"theme.get"`) {
		t.Fatalf("perf.trace: %s", traces)
	}

	run.Close()
	if _, err := os.Stat(filepath.Join(root, "hub")); !os.IsNotExist(err) {
		t.Fatalf("address file left after Close: %v", err)
	}
}

// The person's token counts in the Authorization header alone. A browser sends a cookie of this machine to every port, so a
// token in one would reach any server here; the hub sets none and knows none, nor one in an address.
func TestATokenCountsInTheHeaderAlone(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	resp, err := http.Get(run.URL + "/files/studio/index.html?token=" + run.Person)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if cookies := resp.Header.Values("Set-Cookie"); len(cookies) != 0 {
		t.Fatalf("a token in the URL set %q", cookies)
	}
	detach := func(name, value string) string {
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"program.detach","params":{"name":"x"}}`))
		if name != "" {
			req.Header.Set(name, value)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer struct{ Result, Error json.RawMessage }
		_ = json.NewDecoder(resp.Body).Decode(&answer)
		return string(answer.Result) + string(answer.Error)
	}
	if got := detach("Authorization", "Bearer "+run.Person); got != `{"detached":false}` {
		t.Fatalf("with the header: %s", got)
	}
	if got := detach("Cookie", "intra-session="+run.Person); !strings.Contains(got, "-32003") {
		t.Fatalf("with a cookie: %s", got)
	}
	if got := detach("", ""); !strings.Contains(got, "-32003") {
		t.Fatalf("with neither: %s", got)
	}
}
