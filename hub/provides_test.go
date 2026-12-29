package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// notesRoutes is one route of the notes set, so a test plug-in providing notes has a schema to
// serve and a call that reaches whichever program provides it.
const notesRoutes = `{
  "set": "notes",
  "version": "0.1.0",
  "description": "Notes' routes.",
  "types": {},
  "routes": [
    {
      "name": "notes.ping",
      "description": "Says which program served it.",
      "access": "read",
      "agents": false,
      "permission": "notes.ping",
      "budgetMs": 200,
      "input": { "description": "Nothing.", "type": "object", "properties": {} },
      "output": {
        "description": "Who answered.",
        "type": "object",
        "properties": { "provider": { "description": "The program's name.", "type": "string" } },
        "required": ["provider"]
      }
    }
  ]
}`

// providerStub builds the stand-in routes program (testdata/providerstub): it serves the set it
// is started for and says who it is.
func providerStub(t *testing.T) string {
	t.Helper()
	return goProgram(t, "providerstub")
}

// goProgram builds testdata/<name> and returns its path.
func goProgram(t *testing.T, name string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./testdata/"+name)
	build.WaitDelay = 5 * time.Second
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", name, err, out)
	}
	return bin
}

// providerPlugin writes plugins/<id>: its manifest (provides, and a program when command is
// given) and, when routes is not empty, its routes.json.
func providerPlugin(t *testing.T, plugins, id string, provides []string, command []string, routes string) {
	t.Helper()
	dir := filepath.Join(plugins, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"name": id, "version": "0.1.0"}
	if provides != nil {
		manifest["provides"] = provides
	}
	if command != nil {
		manifest["programs"] = map[string]any{"routes": map[string]any{"command": command}}
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if routes != "" {
		if err := os.WriteFile(filepath.Join(dir, "routes.json"), []byte(routes), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// providersHub starts a hub on the repo's contract serving the plug-ins in plugins.
func providersHub(t *testing.T, plugins string) *Running {
	t.Helper()
	repo, _ := filepath.Abs("..")
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      &syncLog{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return run
}

// TestTheFirstProviderByIdServes: two plug-ins provide notes@0, and the first by id serves it.
func TestTheFirstProviderByIdServes(t *testing.T) {
	t.Parallel()
	stub := providerStub(t)
	plugins := t.TempDir()
	providerPlugin(t, plugins, "notes", []string{"notes@0"}, []string{stub, "notes", "0.1.0", "alpha"}, notesRoutes)
	providerPlugin(t, plugins, "notes-two", []string{"notes@0"}, []string{stub, "notes", "0.1.0", "beta"}, "")
	run := providersHub(t, plugins)
	call := contractCaller(t, run)
	ping := func() string {
		t.Helper()
		result, rerr := call(run.Person, "notes.ping", `{}`)
		if rerr != nil {
			t.Fatalf("notes.ping: %+v", rerr)
		}
		var out struct {
			Provider string `json:"provider"`
		}
		if err := json.Unmarshal(result, &out); err != nil {
			t.Fatalf("notes.ping: %s: %v", result, err)
		}
		return out.Provider
	}
	if got := ping(); got != "alpha" {
		t.Fatalf("the first provider by id serves: got %q, want alpha", got)
	}
}

// TestProviderOlderMajorRefusesItsUser: notes provides notes@0, and a plug-in using notes@1 is
// refused at load with a reason naming the provided major, shown with the hub's refusals.
func TestProviderOlderMajorRefusesItsUser(t *testing.T) {
	t.Parallel()
	stub := providerStub(t)
	plugins := t.TempDir()
	providerPlugin(t, plugins, "notes", []string{"notes@0"}, []string{stub, "notes", "0.1.0", "alpha"}, notesRoutes)
	if err := os.MkdirAll(filepath.Join(plugins, "asks"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"name": "Asks", "version": "0.1.0",
		"uses": map[string]any{"routes": []string{"notes@1"}}})
	if err := os.WriteFile(filepath.Join(plugins, "asks", "plugin.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	run := providersHub(t, plugins)
	call := contractCaller(t, run)
	result, rerr := call(run.Person, "state.get", `{}`)
	if rerr != nil {
		t.Fatalf("state.get: %+v", rerr)
	}
	var state struct {
		Errors []string `json:"errors"`
	}
	if err := json.Unmarshal(result, &state); err != nil {
		t.Fatalf("state.get: %s: %v", result, err)
	}
	want := "uses routes notes@1: notes is provided at major 0"
	if shown := strings.Join(state.Errors, "\n"); !strings.Contains(shown, want) {
		t.Fatalf("the refusal is not shown: want %q in %v", want, state.Errors)
	}
}
