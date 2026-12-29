package main

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// An app whose Info.plist has LSFileQuarantineEnabled, as the browser's has, draws nothing and starts the hub's starter
// as the browser does (chrome_exe_main_mac.c): first of all, before macOS knows it as an app and marks what it and all
// it starts write. Each line it reads is an order; it says the hub's pid and who answers for that hub.
const quarantiningApp = `
#import <AppKit/AppKit.h>
#import <spawn.h>
#import <sys/socket.h>
extern char **environ;
int responsibility_spawnattrs_setdisclaim(posix_spawnattr_t *, int);
pid_t responsibility_get_pid_responsible_for_pid(pid_t);
int main(int argc, char **argv) {
  int ends[2];
  socketpair(AF_UNIX, SOCK_STREAM, 0, ends);
  fcntl(ends[0], F_SETFD, FD_CLOEXEC);
  posix_spawn_file_actions_t files;
  posix_spawn_file_actions_init(&files);
  posix_spawn_file_actions_addopen(&files, 0, "/dev/null", O_RDONLY, 0);
  posix_spawn_file_actions_addinherit_np(&files, 1);
  posix_spawn_file_actions_addinherit_np(&files, 2);
  if (ends[1] == 3) posix_spawn_file_actions_addinherit_np(&files, 3); else posix_spawn_file_actions_adddup2(&files, ends[1], 3);
  posix_spawnattr_t how;
  posix_spawnattr_init(&how);
  posix_spawnattr_setflags(&how, POSIX_SPAWN_CLOEXEC_DEFAULT | POSIX_SPAWN_SETPGROUP);
  responsibility_spawnattrs_setdisclaim(&how, 1);
  char *words[] = {argv[1], "starter", argv[2], NULL};
  pid_t starter = 0;
  if (posix_spawn(&starter, argv[1], &files, &how, words, environ)) return 1;
  close(ends[1]);
  @autoreleasepool {
    [NSApplication sharedApplication];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
    [NSApp finishLaunching];
  }
  close(open(argv[3], O_CREAT | O_WRONLY, 0644));
  printf("%d\n", starter);
  fflush(stdout);
  char line[16];
  while (fgets(line, sizeof line, stdin)) {
    char said[16] = {0};
    if (write(ends[0], "s", 1) != 1 || read(ends[0], said, 15) < 1) { printf("0 0\n"); fflush(stdout); continue; }
    pid_t hub = atoi(said);
    printf("%d %d\n", hub, responsibility_get_pid_responsible_for_pid(hub));
    fflush(stdout);
  }
  return 0;
}`

const quarantiningPlist = `<?xml version="1.0"?><plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>dev.example.quarantining</string><key>CFBundleExecutable</key><string>app</string>
<key>CFBundlePackageType</key><string>APPL</string><key>LSBackgroundOnly</key><true/>
<key>LSFileQuarantineEnabled</key><true/></dict></plist>`

func marked(t *testing.T, path string) bool {
	t.Helper()
	out, err := exec.Command("/usr/bin/xattr", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v %s", path, err, out)
	}
	return strings.Contains(string(out), "com.apple.quarantine")
}

// standIn is the app that stands in for the browser, and its starter.
type standIn struct {
	t       *testing.T
	root    string
	made    string // what the app and the hub's programs write
	app     *exec.Cmd
	orders  io.WriteCloser
	says    *bufio.Reader
	starter int
}

// `there` is what the root has before.
func startStandIn(t *testing.T, there ...string) *standIn {
	t.Helper()
	return startStandInOn(t, t.TempDir(), there...)
}

func startStandInOn(t *testing.T, root string, there ...string) *standIn {
	t.Helper()
	b := &standIn{t: t, root: root, made: t.TempDir()}
	for _, name := range there {
		_ = os.WriteFile(filepath.Join(b.root, name), []byte("{}"), 0o600)
	}
	contents := filepath.Join(t.TempDir(), "Quarantining.app", "Contents")
	bundle := filepath.Join(contents, "Resources", "intra")
	if err := os.MkdirAll(filepath.Join(contents, "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Dir(bundle), 0o755)
	app, source := filepath.Join(contents, "MacOS", "app"), filepath.Join(b.made, "app.m")
	_ = os.WriteFile(source, []byte(quarantiningApp), 0o644)
	_ = os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(quarantiningPlist), 0o644)
	if out, err := exec.Command("/usr/bin/clang", "-fobjc-arc", "-framework", "AppKit", source, "-o", app).CombinedOutput(); err != nil {
		t.Fatalf("clang: %v %s", err, out)
	}
	if marked(t, app) {
		t.Skip("not proven here: this run is itself in a process whose files are marked, so the app would be stopped with a question on the screen")
	}
	// Its folder in an app is named intra, and its version is a commit all the same.
	bundleFolder(t, b.made, "aaaaaaa", 1, map[string]string{"page": "A"})
	if err := os.Rename(filepath.Join(b.made, "aaaaaaa"), bundle); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/cp", "-c", hubProgram(t), filepath.Join(bundle, "hub")).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	agents := filepath.Join(contents, "Helpers", "Intra Agents.app", "Contents", "MacOS")
	_ = os.MkdirAll(agents, 0o755)
	if out, err := exec.Command("/bin/cp", "-c", built(t, "INTRA_AGENTS_PROGRAM"), filepath.Join(agents, "Intra Agents")).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	// The hub asks the login shell for its PATH: a child of the hub like every program and agent. It writes, compiles
	// and runs.
	shell := filepath.Join(b.made, "shell")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\ncd '"+b.made+"'\necho x > written\necho 'int main(){return 0;}' > one.c\n/usr/bin/clang one.c -o one\nxattr one | grep -q quarantine || ./one && echo ran > ran\necho /usr/bin:/bin\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.app = exec.Command(app, filepath.Join(bundle, "hub"), "--intra-root="+b.root, filepath.Join(b.made, "browsers"))
	b.app.Env = append(os.Environ(), "SHELL="+shell)
	b.orders, _ = b.app.StdinPipe()
	out, _ := b.app.StdoutPipe()
	b.says = bufio.NewReader(out)
	if err := b.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if said, _ := os.ReadFile(filepath.Join(b.root, "hub.log")); t.Failed() {
			t.Logf("hub.log:\n%s", said)
		}
		_ = b.app.Process.Kill()
		_ = b.app.Wait()
		raw, _ := os.ReadFile(filepath.Join(b.root, "hub.launched"))
		if n, _ := strconv.Atoi(strings.TrimSpace(string(raw))); n > 1 {
			_ = syscall.Kill(n, syscall.SIGKILL)
		}
	})
	line, _ := b.says.ReadString('\n')
	b.starter, _ = strconv.Atoi(strings.TrimSpace(line))
	if b.starter < 2 {
		t.Fatalf("no starter: %q", line)
	}
	return b
}

func (b *standIn) order() int {
	b.t.Helper()
	_, _ = io.WriteString(b.orders, "start\n")
	line, _ := b.says.ReadString('\n')
	hub, responsible, _ := strings.Cut(strings.TrimSpace(line), " ")
	pid, _ := strconv.Atoi(hub)
	if pid < 2 {
		raw, _ := os.ReadFile(filepath.Join(b.root, "hub.log"))
		b.t.Fatalf("no hub: %q\n%s", line, raw)
	}
	if responsible != hub {
		b.t.Errorf("%s answers for hub %s when macOS asks the person", responsible, hub)
	}
	return pid
}

func isThere(pid int) bool { return syscall.Kill(pid, 0) == nil }

func (b *standIn) ends(pid int, what string) {
	b.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); isThere(pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			b.t.Fatalf("%s does not end", what)
		}
	}
}

// What the hub's programs write is not marked as a download, so an agent can run what it builds; the browser's own files
// stay marked. So it is again after the hub crashed.
func TestWhatTheHubsProgramsWriteCanRun(t *testing.T) {
	b := startStandIn(t)
	for _, when := range []string{"at first", "after a crash"} {
		for _, name := range []string{"written", "one", "ran"} {
			_ = os.Remove(filepath.Join(b.made, name))
		}
		if when != "at first" {
			_ = os.Remove(filepath.Join(b.root, "hub"))
		}
		pid := b.order()
		h := &hubProcess{t: t, root: b.root, pid: pid, log: &lockedLog{}, done: make(chan struct{})}
		h.waitUp()
		for _, path := range []string{filepath.Join(b.root, "hub"), filepath.Join(b.made, "written"), filepath.Join(b.made, "one")} {
			if marked(t, path) {
				t.Errorf("%s: %s is marked as a download", when, filepath.Base(path))
			}
		}
		if _, err := os.Stat(filepath.Join(b.made, "ran")); err != nil {
			t.Errorf("%s: what a program of the hub's built did not run", when)
		}
		out, _ := exec.Command("/bin/ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
		if words := strings.Fields(string(out)); len(words) != 4 || !strings.HasPrefix(words[1], "--root=") || !strings.HasPrefix(words[2], "--listen=") || !strings.HasPrefix(words[3], "--seed=") {
			t.Errorf("%s: the hub is started with %q", when, out)
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		// A dead hub nobody took away would seem to run.
		b.ends(pid, "the killed hub")
	}
	if !marked(t, filepath.Join(b.made, "browsers")) {
		t.Fatal("the app's own file is not marked, so this shows nothing")
	}
}

// The first hub does not wait for the browser's window, and the first order is answered with it.
func TestTheFirstHubStartsAtOnce(t *testing.T) {
	t.Run("on a new root", func(t *testing.T) { startsAtOnce(t) })
	// The Mac lost its power: the address of a hub that is no more is still there.
	t.Run("after a power cut", func(t *testing.T) { startsAtOnce(t, "hub", "hub.lock") })
}

func startsAtOnce(t *testing.T, there ...string) {
	b := startStandIn(t, there...)
	early := 0
	for deadline := time.Now().Add(5 * time.Second); early == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		raw, _ := os.ReadFile(filepath.Join(b.root, "hub.launched"))
		early, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
	}
	if early == 0 {
		t.Fatal("no hub starts before it is asked for")
	}
	if pid := b.order(); pid != early {
		t.Errorf("the order starts hub %d beside %d", pid, early)
	}
}

// The starter does nothing until it is asked when a hub serves, and ends with the browser, whichever way that ends; the
// hub serves on.
func TestTheStarterEndsWithTheBrowser(t *testing.T) {
	t.Run("a second launch", func(t *testing.T) {
		// The hub that serves holds its root.
		root := t.TempDir()
		lock, err := os.Create(filepath.Join(root, "hub.lock"))
		if err != nil || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			t.Fatal("the root can't be held", err)
		}
		defer lock.Close()
		b := startStandInOn(t, root, "hub")
		_ = b.orders.Close()
		_ = b.app.Wait()
		b.ends(b.starter, "the starter")
		if left, _ := os.ReadDir(b.root); len(left) != 2 {
			t.Errorf("it left %v", left)
		}
	})
	t.Run("a killed browser", func(t *testing.T) {
		b := startStandIn(t)
		pid := b.order()
		h := &hubProcess{t: t, root: b.root, pid: pid, log: &lockedLog{}, done: make(chan struct{})}
		h.waitUp()
		_ = b.app.Process.Kill()
		_ = b.app.Wait()
		b.ends(b.starter, "the starter")
		if !isThere(pid) {
			t.Error("the hub ended with the starter")
		}
	})
}

// Nobody else can have it wait for orders.
func TestOnlyTheBrowserStartsTheStarter(t *testing.T) {
	alone := exec.Command(hubProgram(t), "starter", "--intra-root="+t.TempDir())
	ours, theirs, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer theirs.Close()
	piped := exec.Command(hubProgram(t), "starter")
	piped.ExtraFiles = []*os.File{ours}
	for _, one := range []*exec.Cmd{alone, piped} {
		out, _ := one.CombinedOutput()
		if one.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), "only Intra") {
			t.Errorf("it said %q and ended with %d", out, one.ProcessState.ExitCode())
		}
	}
}
