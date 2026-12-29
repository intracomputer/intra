package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A recorded chat runs on the stand-in of its provider's CLI, which replays it. By hand, the same
// test has the chat with the real CLI, on the person's own sign-in, and records it again:
//
//	INTRA_RECORD=<claude|codex|opencode|antigravity> scripts/hub-tests.sh Recorded
type chat struct {
	// What the Agents program runs with.
	env []string
	// Whether this is the real CLI.
	real bool
	// The folder the chat works in.
	folder   string
	provider string
	scenario string
}

func recordedChat(t *testing.T, provider, scenario string) chat {
	t.Helper()
	test, _ := filepath.Abs("../plugins/agents/test")
	recording := recordingOf(t, provider+"_"+scenario)
	c := chat{folder: t.TempDir(), provider: provider, scenario: scenario}
	binary := "INTRA_" + strings.ToUpper(provider) + "_BINARY="
	if os.Getenv("INTRA_RECORD") != provider {
		variable := map[string]string{"claude": "CLAUDE_RECORDING=", "codex": "CODEX_RECORDING=", "opencode": "OPENCODE_FAKE_RECORDING=", "antigravity": "ANTIGRAVITY_FAKE_RECORDING="}[provider]
		c.env = []string{"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", binary + filepath.Join(test, provider+".py"), variable + recording}
		return c
	}
	c.real = true
	command := provider
	if provider == "antigravity" {
		command = "agy"
	}
	real, err := exec.LookPath(command)
	if err != nil {
		t.Fatal(err)
	}
	said, err := exec.Command(real, "--version").Output()
	version := regexp.MustCompile(`\d+\.\d+\.\d+\S*`).FindString(string(said))
	if err != nil || version == "" {
		t.Fatalf("%s --version: %q (%v)", provider, said, err)
	}
	person, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(t.TempDir(), "raw.ndjson")
	recorder := filepath.Join(test, "record.py")
	// The CLI signs in from the person's own home, which no other part of the test sees.
	c.env = []string{"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", "HOME=" + person.HomeDir, binary + recorder,
		"RECORD_PROVIDER=" + provider, "RECORD_REAL=" + real, "RECORD_RAW=" + raw}
	// The raw traffic goes with the test's folder. A chat that failed takes no recording's place.
	t.Cleanup(func() {
		out := recording
		if t.Failed() {
			out = filepath.Join(os.TempDir(), "failed_"+filepath.Base(recording))
			t.Logf("what passed: %s", out)
		}
		if out, err := exec.Command(recorder, "scrub", provider, raw, out, version, scenario, c.folder).CombinedOutput(); err != nil {
			t.Errorf("scrub: %s", out)
		}
	})
	return c
}

// until waits for the stand-in as any test does, and as long as a model takes for the real one.
func (c chat) until(t *testing.T, what string, is func() bool) {
	t.Helper()
	if !c.real {
		until(t, what, is)
		return
	}
	for deadline := time.Now().Add(3 * time.Minute); !is(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within 3 minutes", what)
		}
	}
}

// recordingOf is a recording's path; a test that fails on it says which CLI it came from.
func recordingOf(t *testing.T, name string) string {
	t.Helper()
	path, _ := filepath.Abs(filepath.Join("../plugins/agents/test/recordings", name+".ndjson"))
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Logf("no recording %s: %v", name, err)
			return
		}
		first, _, _ := strings.Cut(string(data), "\n")
		var header struct{ Provider, Version string }
		_ = json.Unmarshal([]byte(first), &header)
		t.Logf("replayed %s, recorded from %s %s", name, header.Provider, header.Version)
	})
	return path
}
