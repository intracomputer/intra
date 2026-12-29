package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain keeps the tests off the person's accounts, home and processor.
func TestMain(m *testing.M) {
	// Started as the browser of a test's app: it presses one button and ends.
	if hub := os.Getenv("INTRA_TEST_PRESS"); hub != "" {
		pressOnce(hub)
		return
	}
	// Or as the part of it that listens: it passes what reaches it on to a stand-in shell.
	if shell := os.Getenv("INTRA_TEST_LISTEN"); shell != "" {
		listenAsBrowser(shell)
		return
	}
	// Or as a hub that started a program.
	if at := os.Getenv("INTRA_TEST_HUB_OF"); at != "" {
		standAsHub(at)
		return
	}
	// Behind the person's own apps, as ./dev does it (scripts/bg.sh), when go test is run by itself.
	if os.Getenv("INTRA_BG") == "" {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19)
	}
	// No test reaches an account: Agents serves its scripted provider unless a test names another.
	os.Setenv("INTRA_AGENTS_MOCK", "1")
	// Nor the person's own Claude, OpenCode, Codex, Antigravity, Kiro, Cursor, fx, Muse or Pi, or any other agent: a test that serves it names a stand-in.
	os.Setenv("INTRA_OPENCODE_BINARY", "/nonexistent/opencode")
	os.Setenv("INTRA_CODEX_BINARY", "/nonexistent/codex")
	os.Setenv("INTRA_CLAUDE_BINARY", "/nonexistent/claude")
	os.Setenv("INTRA_ANTIGRAVITY_BINARY", "/nonexistent/agy")
	os.Setenv("INTRA_KIRO_BINARY", "/nonexistent/kiro-cli")
	os.Setenv("INTRA_CURSOR_BINARY", "/nonexistent/cursor-agent")
	os.Setenv("INTRA_FX_BINARY", "/nonexistent/fx")
	os.Setenv("INTRA_MUSE_BINARY", "/nonexistent/muse")
	os.Setenv("INTRA_PI_BINARY", "/nonexistent/pi")
	os.Setenv("INTRA_OTHER_AGENTS", "/nonexistent")
	home := leaveHome()
	// scripts/hub-run.py knows what each test started, and looks itself.
	if os.Getenv("INTRA_TEST_MARK") != "" {
		code := m.Run()
		os.RemoveAll(home)
		os.Exit(code)
	}
	before := leftStandIns()
	code := m.Run()
	os.RemoveAll(home)
	if left := standInsLeftSince(before); len(left) > 0 {
		fmt.Printf("--- FAIL: stand-ins of the providers' CLIs outlived their tests:\n%s\n", strings.Join(left, "\n"))
		code = 1
	}
	os.Exit(code)
}

// leftStandIns are this checkout's stand-ins (plugins/agents/test) that run with no parent, by pid.
func leftStandIns() map[string]string {
	folder, _ := filepath.Abs("../plugins/agents/test")
	out, err := exec.Command("/bin/ps", "-axwwo", "pid=,ppid=,command=").Output()
	if err != nil {
		panic(err)
	}
	left := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if one := strings.Fields(line); len(one) > 2 && one[1] == "1" && strings.Contains(line, folder+"/") {
			left[one[0]] = strings.TrimSpace(line)
		}
	}
	return left
}

// standInsLeftSince gives the time to end that `until` gives, then ends and names those that did not.
func standInsLeftSince(before map[string]string) (left []string) {
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		left = nil
		for pid, line := range leftStandIns() {
			if before[pid] == "" {
				left = append(left, line)
			}
		}
		if len(left) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			break
		}
	}
	for _, line := range left {
		if pid, err := strconv.Atoi(strings.Fields(line)[0]); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	return left
}

// leaveHome gives the run a home of its own and drops the shell's Claude settings: replayed chats
// of tests that inherited CLAUDE_CONFIG_DIR once landed in the person's real folder. A test that
// records a real CLI names the person's home itself (recordedChat). Go keeps its caches.
func leaveHome() string {
	for _, name := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		if os.Getenv(name) != "" {
			continue
		}
		if out, err := exec.Command("go", "env", name).Output(); err == nil {
			os.Setenv(name, strings.TrimSpace(string(out)))
		}
	}
	own, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	for name, path := range map[string]string{"BLOOD_HOME": ".blood", "INTRA_BLOOD_PKG_CACHE": "Library/Caches/intra-blood/pkgs"} {
		if os.Getenv(name) == "" {
			os.Setenv(name, filepath.Join(own, path))
		}
	}
	for _, pair := range os.Environ() {
		if name, _, _ := strings.Cut(pair, "="); strings.HasPrefix(name, "CLAUDE") {
			os.Unsetenv(name)
		}
	}
	home, err := os.MkdirTemp("", "intra-hub-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	return home
}

// TestHubRefusesNonAppSeedOnOwnRoot is the black-box proof: the hub binary, on a temp
// HOME whose default root it is, with a non-app --seed, refuses before touching the root
// and its message names the right way.
func TestHubRefusesNonAppSeedOnOwnRoot(t *testing.T) {
	home := t.TempDir()
	seed := t.TempDir() // a non-app seed: refusal precedes any read of it
	root := filepath.Join(home, ".intra")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, hubProgram(t), "--root", root, "--seed", seed, "--listen=127.0.0.1:0")
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("hub served the person's own root from a non-app seed; output:\n%s", out)
	}
	text := string(out)
	for _, want := range []string{"will not serve the person's own root", "/Applications/Intra.app", "throwaway --root"} {
		if !strings.Contains(text, want) {
			t.Fatalf("refusal %q does not contain %q", text, want)
		}
	}
	if _, serr := os.Stat(root); !os.IsNotExist(serr) {
		t.Fatalf("refusing hub touched the person's own root (%s): stat err %v", root, serr)
	}
}

// TestHubRefusesAnotherHomesOwnRoot: a browser started with a throwaway HOME still names the person's own root, for macOS
// tells it the home, not HOME. The hub is not fooled by that HOME. Both homes here are invented.
func TestHubRefusesAnotherHomesOwnRoot(t *testing.T) {
	person, throwaway, seed := t.TempDir(), t.TempDir(), t.TempDir()
	root := filepath.Join(person, ".intra")
	link := filepath.Join(throwaway, "root")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	for _, named := range []string{root, link} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, hubProgram(t), "--root", named, "--seed", seed, "--listen=127.0.0.1:0")
		cmd.Env = append(os.Environ(), "HOME="+throwaway)
		out, err := cmd.CombinedOutput()
		cancel()
		text := strings.TrimSpace(string(out))
		if err == nil || !strings.Contains(text, "will not serve the person's own root") || strings.Contains(text, "\n") {
			t.Fatalf("--root %s with another HOME: %v, wanted one line that refuses, got:\n%s", named, err, text)
		}
		if left, _ := os.ReadDir(root); len(left) != 0 {
			t.Fatalf("the refusing hub wrote in the person's own root: %v", left)
		}
	}
}
