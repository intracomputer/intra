package main

import (
	"context"

	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestALocalPluginRouteAnswersOnlyThisMachine(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins := t.TempDir()
	writeTree(t, plugins, map[string]string{
		"notes/plugin.json": `{"name":"Notes","version":"0.1.0","provides":["notes@0"],"programs":{"routes":{"command":["/usr/bin/true"]}}}`,
		"notes/routes.json": `{"set":"notes","version":"0.1.0","description":"Notes.","routes":[{"name":"notes.list","description":"The notes.","access":"read","agents":false,"local":true,"permission":"notes.read","budgetMs":1000,"input":{"description":"Nothing.","type":"object","properties":{},"required":[]},"output":{"description":"Nothing.","type":"object","properties":{},"required":[]},"example":{"input":{},"output":{}}}]}`,
	})
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	call := func(peer string) string {
		req := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"notes.list","params":{}}`))
		req.RemoteAddr = peer
		req.Header.Set("Authorization", "Bearer "+run.Person)
		rec := httptest.NewRecorder()
		run.Hub.Handler().ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if got := call("127.0.0.1:5000"); strings.Contains(got, "only from this machine") {
		t.Fatalf("this machine: %s", got)
	}
	if got := call("203.0.113.9:5432"); !strings.Contains(got, `"code":-32003`) || !strings.Contains(got, "only from this machine") {
		t.Fatalf("another machine: %s", got)
	}
}
