package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two hubs started at once on one root: one serves it, with its address file and its programs;
// the other answers ErrRunning without touching either. Once the first closes, the root is free.
func TestOneHubPerRoot(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	plugins := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "plugins/theme"), filepath.Join(plugins, "theme")); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: plugins, Log: lineLog{t}}
	type started struct {
		run *Running
		err error
	}
	both := make(chan started, 2)
	for range 2 {
		go func() {
			run, err := Start(context.Background(), cfg)
			both <- started{run, err}
		}()
	}
	var running []*Running
	refused := 0
	for range 2 {
		s := <-both
		switch {
		case s.err == nil:
			running = append(running, s.run)
		case errors.Is(s.err, ErrRunning):
			refused++
		default:
			t.Fatal(s.err)
		}
	}
	if len(running) != 1 || refused != 1 {
		t.Fatalf("%d hubs running, %d refused", len(running), refused)
	}
	run := running[0]
	raw, err := os.ReadFile(filepath.Join(root, "hub"))
	var addr address
	if err != nil || json.Unmarshal(raw, &addr) != nil || addr.URL != run.URL {
		t.Fatalf("address file %s (%v), want %s", raw, err, run.URL)
	}
	req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"theme.get","params":{}}`))
	req.Header.Set("Authorization", "Bearer "+addr.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	answer, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(answer), `"result"`) {
		t.Fatalf("theme.get on the running hub: %s", answer)
	}

	if _, err := Start(context.Background(), cfg); !errors.Is(err, ErrRunning) {
		t.Fatalf("a later hub: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "hub")); err != nil {
		t.Fatal("a refused hub removed the address file")
	}
	run.Close()
	again, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("after the first closed: %v", err)
	}
	again.Close()
}

// On a fixed port another process holds, the hub names the port and its holder, leaves no address
// file, and releases the lock, so a later hub on a free port serves the root.
func TestTakenPort(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	root := t.TempDir()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	cfg := Config{Listen: taken.Addr().String(), Contract: filepath.Join(repo, "contract/generated"), Root: root, Plugins: t.TempDir(), Log: lineLog{t}}
	_, err = Start(context.Background(), cfg)
	_, port, _ := net.SplitHostPort(cfg.Listen)
	// The holder is named only when lsof answers within a second (wire.go); a loaded machine may not.
	want := fmt.Sprintf("port %s is taken by another process (pid %d)", port, os.Getpid())
	bare := fmt.Sprintf("port %s is taken by another process", port)
	if err == nil || (err.Error() != want && err.Error() != bare) {
		t.Fatalf("got %v, want %q", err, want)
	}
	if _, err := os.Stat(filepath.Join(root, "hub")); !os.IsNotExist(err) {
		t.Fatal("a hub that could not listen wrote the address file")
	}
	cfg.Listen = "127.0.0.1:0"
	run, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("the lock was kept: %v", err)
	}
	run.Close()
}
