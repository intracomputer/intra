package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// A plug-in's program holds a token (handed on its input) that opens its own
// routes while the program runs on this machine, and no interface the hub listens on
// makes it good anywhere else: a program reaches the hub from here, and a copy of its
// token taken off this machine opens nothing.
func TestAPluginsTokenOpensNothingOffThisMachine(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	if err := run.book.Declare(Manifest{Plugin: "probe"}); err != nil {
		t.Fatal(err)
	}
	probe, err := run.book.Issue("probe")
	if err != nil {
		t.Fatal(err)
	}

	type answer struct {
		Result json.RawMessage
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
	}
	call := func(token, peer, params string) answer {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/rpc",
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"data.set","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.RemoteAddr = peer
		rec := httptest.NewRecorder()
		run.Hub.Handler().ServeHTTP(rec, req)
		var msg answer
		if err := json.Unmarshal(rec.Body.Bytes(), &msg); err != nil {
			t.Fatalf("answer %q: %v", rec.Body.String(), err)
		}
		return msg
	}

	const here = "127.0.0.1:50211"
	const elsewhere = "203.0.113.9:5432"
	write := `{"key":"note","value":1}`
	if got := call(probe, here, write); got.Error != nil || got.Result == nil {
		t.Fatalf("a program's token from this machine: %+v", got.Error)
	}
	if got := call(probe, elsewhere, write); got.Error == nil || got.Error.Code != forbidden || !strings.Contains(got.Error.Message, "this machine") {
		t.Fatalf("a program's token from another machine: %+v", got)
	}
	if got := call(run.Person, here, `{"plugin":"probe","key":"note","value":2}`); got.Error != nil || got.Result == nil {
		t.Fatalf("the person from this machine: %+v", got.Error)
	}
}
