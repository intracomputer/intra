package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// computerApp is "Intra Computer Use" as the bundle has it, before our name is on it. It can't be started: macOS may ask the
// person about an app from nobody, on their screen (2026-12-24), so the kernel refuses it before anything judges it.
func computerApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	program := filepath.Join(dir, "computer-program")
	if out, err := exec.Command("/bin/cp", "-c", "../plugins/computer/computer-program", program).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	out, err := exec.Command("../scripts/plugin-app.sh", "../plugins/computer", program, dir).Output()
	if err != nil {
		t.Fatalf("plugin-app.sh: %v", err)
	}
	app := strings.TrimSpace(string(out))
	if err := os.Chmod(filepath.Join(app, "Contents/MacOS/computer-program"), 0o644); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestNoTestStartsTheAppOfComputerUse(t *testing.T) {
	t.Parallel()
	program := filepath.Join(computerApp(t), "Contents/MacOS/computer-program")
	// Looked at first: one that could be started must not be tried.
	if info, err := os.Stat(program); err != nil || info.Mode().Perm()&0o111 != 0 {
		t.Fatalf("a test's app can be started: %v %v", info, err)
	}
	if err := exec.Command(program).Run(); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("it was not refused: %v", err)
	}
}

// macOS lets the program of computer use into other apps, so it works for the hub of the installed Intra and for nobody
// else: not opened by hand, not started by a program that gives itself for a hub, and it leaves no socket behind. It looks
// at who started it before it asks macOS for anything, so this is all of it that a test may run on a real Mac. It is the
// program alone, as it was built, and no app.
func TestComputerUseWorksForTheInstalledHubAlone(t *testing.T) {
	t.Parallel()
	program, err := filepath.Abs("../plugins/computer/computer-program")
	if err != nil {
		t.Fatal(err)
	}
	if marks, err := exec.Command("/usr/bin/xattr", program).CombinedOutput(); err != nil || strings.Contains(string(marks), "com.apple.quarantine") {
		t.Fatalf("not started, macOS could ask about it: %v %s", err, marks)
	}
	socket := filepath.Join(shortTemp(t), "s")
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	for name, env := range map[string][]string{
		"by hand":  nil,
		"as a hub": {"INTRA_SOCKET=" + socket, "INTRA_DATA=" + t.TempDir(), "INTRA_HUB_URL=http://127.0.0.1:1"},
	} {
		cmd := exec.CommandContext(ctx, program)
		cmd.Env = append(os.Environ(), env...)
		var said bytes.Buffer
		cmd.Stderr = &said
		if err := cmd.Run(); err == nil || ctx.Err() != nil {
			t.Fatalf("%s: it went on: %v", name, err)
		}
		if !strings.Contains(said.String(), "works for the installed Intra alone") {
			t.Errorf("%s: %q", name, said.String())
		}
		if _, err := os.Lstat(socket); err == nil {
			t.Errorf("%s: it served", name)
		}
	}
}

// What the manifest starts is that app, under a name of its own below Intra's, with the one entitlement it needs.
func TestComputerUseIsAnAppOfItsOwn(t *testing.T) {
	t.Parallel()
	app := computerApp(t)
	raw, err := os.ReadFile("../plugins/computer/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Programs struct{ Routes struct{ Command []string } }
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if want := "./" + filepath.Base(app) + "/Contents/MacOS/computer-program"; manifest.Programs.Routes.Command[0] != want {
		t.Errorf("the manifest starts %q, the app has %q", manifest.Programs.Routes.Command[0], want)
	}
	told, err := exec.Command("codesign", "-d", "--entitlements", "-", "-vv", app).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, told)
	}
	for _, want := range []string{"Identifier=computer.intra.app.computer\n", "runtime", "com.apple.security.automation.apple-events"} {
		if !strings.Contains(string(told), want) {
			t.Errorf("no %q in %s", want, told)
		}
	}
	if n := strings.Count(string(told), "[Key]"); n != 1 {
		t.Errorf("%d entitlements: %s", n, told)
	}
	if out, err := exec.Command("codesign", "--verify", "--strict", app).CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}

// The hub's signature says that a yes takes a press, which is how the app of computer use tells it from an older hub.
func TestTheHubVouchesForThePress(t *testing.T) {
	t.Parallel()
	if out, err := exec.Command("codesign", "--verify", `-R=info [IntraPresses] = "1"`, hubProgram(t)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// A hub no team signed, as any built here is, starts computer use as it does every other program: in its own name macOS would
// ask the person about an app from nobody. That a team's hub starts it so is `hub/blood/programs` and the SDK's to show.
func TestAHubOfNoTeamGivesNoProgramItsOwnName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := filepath.Join(dir, "probe.c")
	probe := filepath.Join(dir, "probe")
	if err := os.WriteFile(source, []byte(`#include <stdio.h>
#include <unistd.h>
extern pid_t responsibility_get_pid_responsible_for_pid(pid_t);
int main(void) {
	FILE *out = fopen("answers.tmp", "w");
	fputs(responsibility_get_pid_responsible_for_pid(getpid()) == getpid() ? "itself" : "another", out);
	fclose(out);
	rename("answers.tmp", "answers");
	return sleep(60);
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("clang", source, "-o", probe).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	bundle, root := testApp(t), t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	seed := filepath.Join(bundle, "aaaaaaa")
	for id, set := range map[string]string{"computer": "computer@0", "probe": "git@0"} {
		folder := filepath.Join(seed, "plugins", id)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("/bin/cp", "-c", probe, filepath.Join(folder, "run")).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		_ = os.WriteFile(filepath.Join(folder, "plugin.json"), []byte(`{"name":"Probe","provides":["`+set+`"],"programs":{"routes":{"command":["./run"],"warm":true}}}`), 0o644)
	}
	// Every start has it off. It runs once the person has turned it on and something needs it: the probe never answers that.
	h := launchHub(t, hubProgram(t), root, seed).waitUp()
	h.mustPress("computer.settings-set", `{"on":true}`)
	ask, err := http.NewRequest(http.MethodPost, h.addr.URL+"/rpc", strings.NewReader(rpcBody("computer.allowed", `{}`)))
	if err != nil {
		t.Fatal(err)
	}
	ask.Header.Set("Authorization", "Bearer "+h.addr.Token)
	go func() {
		if answer, err := http.DefaultClient.Do(ask); err == nil {
			_ = answer.Body.Close()
		}
	}()
	for id, want := range map[string]string{"computer": "another", "probe": "another"} {
		answers := filepath.Join(root, "plugins/current/plugins", id, "answers")
		waitFor(t, id+" runs", func() bool { return isFile(answers) })
		if got, _ := os.ReadFile(answers); string(got) != want {
			t.Errorf("%s: macOS holds %s answerable", id, got)
		}
	}
}

// Files the browser's download mark is on make macOS ask about them, folders of an app too, so nothing the hub delivers of
// this app may have it, whatever of it can be started or not.
func TestNothingOfTheDeliveredAppIsMarked(t *testing.T) {
	t.Parallel()
	bundle, root := testApp(t), t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	seed := filepath.Join(bundle, "aaaaaaa")
	folder := filepath.Join(seed, "plugins/computer")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-R", computerApp(t), folder}, {"../plugins/computer/plugin.json", folder}} {
		if out, err := exec.Command("/bin/cp", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	// As it is shipped. Computer use is off here, so the hub starts nothing of it.
	if err := os.Chmod(filepath.Join(folder, "Intra Computer Use.app/Contents/MacOS/computer-program"), 0o755); err != nil {
		t.Fatal(err)
	}
	launchHub(t, hubProgram(t), root, seed).waitUp()
	app := filepath.Join(root, "plugins/current/plugins/computer/Intra Computer Use.app")
	if _, err := os.Stat(filepath.Join(app, "Contents/Info.plist")); err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command("/usr/bin/xattr", "-r", app).CombinedOutput(); strings.Contains(string(out), "com.apple.quarantine") {
		t.Errorf("marked: %s", out)
	}
	if out, err := exec.Command("codesign", "--verify", "--strict", app).CombinedOutput(); err != nil {
		t.Errorf("not whole any more: %v: %s", err, out)
	}
}
