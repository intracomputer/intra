package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	browsers "intra/contract/generated/browser"
	hubset "intra/contract/generated/hub"
	terminalset "intra/contract/generated/terminal"
	themectx "intra/contract/generated/theme"
)

// Regression tests for slice s66break: hostile inputs do not panic the hub, and
// a corrupted stored file is never replaced by an empty (or new-only) one.

func breakStart(t *testing.T, root string) (*Running, func(string, string) (string, bool)) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: t.TempDir(), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, params string) (string, bool) {
		res, rerr := contractCaller(t, run)(run.Person, method, params)
		return string(res), rerr != nil
	}
	return run, call
}

var breakNastyParams = []string{
	`null`, `123`, `"str"`, `[]`, `[1,2]`, `{}`, `true`,
	`{"x":1e309}`, `{"limit":-5}`, `{"limit":999999999999}`,
	`{"threadId":123}`, `{"threadId":""}`, `{"threadId":"🎉🎉🎉"}`,
	`{"name":null}`, `{"name":123,"to":[]}`,
	`{"theme":123,"mode":"nope"}`, `{"theme":null,"mode":null}`,
	`{"project":"relative","command":42}`,
	`{"id":"../escape","cwd":"🎉"}`,
	`{"host":"` + strings.Repeat("é", 100000) + `"}`,
	`{"traceId":"zz"}`, `{"traceId":"abcd"}`,
	`{"measures":[{"name":1,"ms":"x"}]}`,
}

// Every local route with missing, wrong-typed, huge and non-Latin inputs: no panic,
// and the hub still answers afterwards.
func TestHostileParamsDoNotPanicOrKillHub(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	run, call := breakStart(t, root)
	defer run.Close()
	routes := []string{
		hubset.RouteThreadsPinned, hubset.RouteThreadsPin,
		browsers.RouteBrowserOmnibox,
		browsers.RouteBrowserAgentLocks, browsers.RouteBrowserAgentLockAdd, browsers.RouteBrowserAgentLockRemove,
		browsers.RouteBrowserAgentActivity,
		terminalset.RouteTerminalStart, terminalset.RouteTerminalWrite, terminalset.RouteTerminalRead, terminalset.RouteTerminalClose,
		themectx.RouteThemeGet, themectx.RouteThemeSet, themectx.RouteThemeGenerate,
		themectx.RouteThemesList, themectx.RouteThemesImport, themectx.RouteThemesUse,
		themectx.RouteThemesRename, themectx.RouteThemesDelete,
		"perf.routes", "perf.trace", "perf.io", "perf.programs", "perf.report",
		"program.attach", "program.detach",
	}
	for _, route := range routes {
		for _, params := range breakNastyParams {
			func() {
				defer func() {
					if v := recover(); v != nil {
						t.Errorf("PANIC route=%s params=%.60s: %v", route, params, v)
					}
				}()
				_, _ = call(route, params)
			}()
		}
	}
	if _, failed := call(hubset.RouteThreadsPinned, `{}`); failed {
		t.Fatal("hub stopped answering after hostile params")
	}
}

// A corrupted stored file// A corrupted stored file is reported, never silently replaced by an empty (or
// new-only) one: the mutating call fails and the bytes on disk stay untouched.
func TestCorruptFilesAreNeverReplaced(t *testing.T) {
	t.Parallel()
	corrupt := "🎉{not json"
	cases := []struct {
		name   string
		file   string
		setup  func(t *testing.T, root string)
		try    func(t *testing.T, call func(string, string) (string, bool))
		target string // relative path checked byte-for-byte, "" = checked via setup's file
	}{
		{"pins", "pins.json", nil, func(t *testing.T, call func(string, string) (string, bool)) {
			_, _ = call("threads.pin", `{"threadId":"t1","pinned":true}`)
		}, "pins.json"},
		{"values", "", func(t *testing.T, root string) {
			dir := filepath.Join(root, "demo", "values")
			_ = os.MkdirAll(dir, 0o700)
			_ = os.WriteFile(filepath.Join(dir, "deadbeef.json"), []byte(corrupt), 0o600)
		}, func(t *testing.T, call func(string, string) (string, bool)) {
			_, _ = call("data.set", `{"plugin":"demo","key":"k","value":1}`)
		}, filepath.Join("demo", "values", "deadbeef.json")},
		{"saved themes", "", func(t *testing.T, root string) {
			dir := filepath.Join(root, "theme", "data")
			_ = os.MkdirAll(dir, 0o700)
			_ = os.WriteFile(filepath.Join(dir, "themes"), []byte(corrupt), 0o600)
		}, func(t *testing.T, call func(string, string) (string, bool)) {
			if _, failed := call(themectx.RouteThemesImport, `{"name":"NewOne","content":"{\"colors\":{\"editor.background\":\"#101010\"}}"}`); !failed {
				t.Error("themes.import succeeded over a corrupted themes file")
			}
		}, filepath.Join("theme", "data", "themes")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			run, call := breakStart(t, root)
			defer run.Close()
			if tc.setup != nil {
				tc.setup(t, root)
			}
			if tc.file != "" {
				if err := os.WriteFile(filepath.Join(root, tc.file), []byte(corrupt), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tc.try(t, call)
			raw, err := os.ReadFile(filepath.Join(root, tc.target))
			if err != nil {
				t.Fatalf("corrupted file gone: %v", err)
			}
			if string(raw) != corrupt {
				t.Errorf("corrupted file was replaced by %.80q", string(raw))
			}
		})
	}
}

// Many calls at once, hostile and ordinary mixed: every call answers (result or
// error, never a hang), and the hub answers normally afterwards. Run with -race.
func TestConcurrentHostileCalls(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	run, call := breakStart(t, root)
	defer run.Close()
	routes := []string{
		hubset.RouteThreadsPinned, hubset.RouteThreadsPin,
		browsers.RouteBrowserOmnibox,
		themectx.RouteThemesImport, themectx.RouteThemesList,
		"data.list",
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i, route := range routes {
				for _, params := range breakNastyParams {
					_, _ = call(route, params)
					_ = i
					_ = g
				}
			}
		}(g)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("concurrent hostile calls hung")
	}
	if _, failed := call(hubset.RouteThreadsPinned, `{}`); failed {
		t.Fatal("hub stopped answering after concurrent hostile calls")
	}
}
