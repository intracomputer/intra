package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// What a test reads and writes in a hub's folder by itself.

// Manifest is what a plug-in declares about itself when it is installed.
type Manifest struct {
	Plugin      string   `json:"plugin"`
	Sets        []string `json:"sets"`
	Permissions []string `json:"permissions"`
}

// Holder is who a token belongs to.
type Holder struct {
	Plugin, ID, Thread             string
	Person, Device, Agent, Browser bool
}

// Caller is who a program is told called.
type Caller struct {
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	Thread string `json:"thread,omitempty"`
}

const (
	CallerPerson = "person"
	CallerPlugin = "plugin"
)

type servedSet struct {
	Version string
	Routes  []string
	Streams map[string]bool
}

type servedSets map[string]servedSet

// area is a plug-in's folder of that kind: logins, transcripts or data.
func (r *Running) area(plugin, kind string) (string, error) {
	dir := filepath.Join(r.root, plugin, kind)
	return dir, os.MkdirAll(dir, 0o700)
}

func (r *Running) browserData() string { return filepath.Join(r.root, "browser", "data") }

func runFile(root, id string) string { return filepath.Join(root, "runs", id+".json") }

// keepRun writes the person's message to a chat as a hub that ended before it was answered leaves it.
func keepRun(t *testing.T, root, id, thread, input string) {
	t.Helper()
	now := time.Now().Format(time.RFC3339Nano)
	text := fmt.Sprintf(`{"id":%q,"threadId":%q,"provider":"providers","steps":[{"id":"reply","tool":"threads.send","input":%s,"caller":{"kind":"person"}}],"done":{},"attempts":{},"maxAttempts":6,"status":"running","createdAt":%q,"updatedAt":%q}`, id, thread, input, now, now)
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runFile(root, id), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runStatus(t *testing.T, root, id string) string {
	t.Helper()
	var run struct{ Status string }
	raw, _ := os.ReadFile(runFile(root, id))
	_ = json.Unmarshal(raw, &run)
	return run.Status
}

// cloneFlag is `cp`'s word for a clone where the disk can make one: each system has its own.
func cloneFlag() string {
	if runtime.GOOS == "darwin" {
		return "-c"
	}
	return "--reflink=auto"
}

// putCommand puts the `intra` command into folder, as beside the hub in the app.
func putCommand(t *testing.T, folder string) {
	t.Helper()
	if out, err := exec.Command("/bin/cp", cloneFlag(), built(t, "INTRA_CLI_PROGRAM"), filepath.Join(folder, "intra")).CombinedOutput(); err != nil {
		t.Fatalf("the command: %v %s", err, out)
	}
}
