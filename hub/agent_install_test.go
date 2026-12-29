package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An agent is installed on the person's press alone and never over what is there, and one that comes
// while Intra runs is found without a restart. Nothing here reaches a maker.
func TestAnAgentIsInstalledByThePersonAndFoundAtOnce(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	fakes := filepath.Join(repo, "plugins/agents/test")
	home := t.TempDir()
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTree(t, home, map[string]string{".claude.json": `{"email":"me@home.test"}`})
	h := openAccountsHub(t, home, t.TempDir(), "INTRA_CLAUDE_BINARY="+filepath.Join(bin, "claude"),
		"INTRA_CODEX_BINARY="+filepath.Join(bin, "codex"), "CODEX_RECORDING="+recordingOf(t, "t3code/simple/codex_transcript"))
	listed := func(id string) (found struct {
		ID        string
		Installed bool
		SignedIn  *bool
	}) {
		t.Helper()
		var list struct{ Providers []json.RawMessage }
		if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
			t.Fatal(err)
		}
		for _, raw := range list.Providers {
			if json.Unmarshal(raw, &found) == nil && found.ID == id {
				return found
			}
			found.ID, found.Installed, found.SignedIn = "", false, nil
		}
		return found
	}
	pressed := func(id string) string { return fmt.Sprintf(`{"provider":%q,"confirmed":true}`, id) }

	if _, refused := contractCaller(t, h.run)(h.run.book.IssueThreadAgent("a-chat"), "providers.install", pressed("codex")); refused == nil {
		t.Fatal("an agent installed one")
	}
	for id, program := range map[string]string{"claude-code": "claude", "codex": "codex"} {
		until(t, id+" is listed as missing", func() bool { one := listed(id); return one.ID == id && !one.Installed })
		if _, why := h.mustErr("providers.install", fmt.Sprintf(`{"provider":%q}`, id)); !strings.Contains(why, "press") {
			t.Fatalf("%s without a press: %s", id, why)
		}
		place := filepath.Join(bin, program)
		if err := os.Symlink(filepath.Join(fakes, program+".py"), place); err != nil {
			t.Fatal(err)
		}
		until(t, id+" is found and signed in", func() bool { one := listed(id); return one.Installed && one.SignedIn != nil && *one.SignedIn })
		h.must("providers.install", pressed(id))
		if there, err := os.Readlink(place); err != nil || there != filepath.Join(fakes, program+".py") {
			t.Fatalf("a press on %s, already there, changed it: %s %v", id, there, err)
		}
	}
}

// Every agent Intra installs is found when it comes while Intra runs, whichever they are and however many at once: a link in
// ~/.local/bin, as Intra puts it. OpenCode was looked for at the start alone, and a link was no file to it: installed from the
// welcome, it stayed missing, and a second press was refused.
func TestEveryAgentIsFoundWhenItComes(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../plugins/agents/blood/installs/offers.blood")
	if err != nil {
		t.Fatal(err)
	}
	offers := regexp.MustCompile(`Offer \{ id: "([^"]+)".* command: "([^"]+)"`).FindAllStringSubmatch(string(source), -1)
	if len(offers) < 10 {
		t.Fatalf("%d agents in offers.blood", len(offers))
	}
	home := t.TempDir()
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	// The stand-ins need it, and the person's own agents, on the PATH beside it, stay out.
	tools := t.TempDir()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tools, "python3"), []byte("#!/bin/sh\nexec '"+python+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := openAccountsHub(t, home, t.TempDir(), "PATH="+bin+":"+tools+":/usr/bin:/bin", "INTRA_OTHER_AGENTS="+bin,
		"INTRA_OPENCODE_BINARY=opencode", "INTRA_ANTIGRAVITY_BINARY=agy", "INTRA_KIRO_BINARY=kiro-cli", "INTRA_MUSE_BINARY=muse")
	missing := func(want bool) string {
		var list struct {
			Providers []struct {
				ID        string
				Installed bool
			}
		}
		if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
			t.Fatal(err)
		}
		installed := map[string]bool{}
		for _, one := range list.Providers {
			installed[one.ID] = one.Installed
		}
		var wrong []string
		for _, one := range offers {
			if installed[one[1]] == want {
				wrong = append(wrong, one[1])
			}
		}
		return strings.Join(wrong, " ")
	}
	until(t, "every agent is missing at first", func() bool { return missing(true) == "" })
	grok, _ := filepath.Abs("../plugins/agents/test/others/grok")
	program := filepath.Join(tools, "agent")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexec '"+grok+"' agent stdio\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const other = "kimi"
	if err := os.WriteFile(filepath.Join(bin, other), []byte("#!/bin/sh\necho no agent\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, one := range offers {
		if one[2] == other {
			continue
		}
		if err := os.Symlink(program, filepath.Join(bin, one[2])); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if t.Failed() {
			t.Log("not found: " + missing(false))
		}
	}()
	for _, one := range offers {
		press := fmt.Sprintf(`{"provider":%q,"confirmed":true}`, one[1])
		if one[2] != other {
			h.must("providers.install", press)
		} else if _, why := h.mustErr("providers.install", press); !strings.Contains(why, "already a file") {
			t.Fatalf("over another program of its name: %s", why)
		}
	}
	until(t, "every agent is found", func() bool { return missing(false) == other })
	for _, one := range offers {
		if one[2] == other {
			continue
		}
		if there, err := os.Readlink(filepath.Join(bin, one[2])); err != nil || there != program {
			t.Fatalf("a press on %s, already there, changed it: %s %v", one[1], there, err)
		}
	}
}

// An agent that is not on this Mac either can be installed by Intra or names its maker's page: the button beside
// it could only fail otherwise.
func TestAMissingAgentCanBeGot(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	h := openAccountsHub(t, home, t.TempDir(), "INTRA_CLAUDE_BINARY=/nonexistent/claude", "INTRA_CODEX_BINARY=/nonexistent/codex")
	var list struct {
		Providers []struct {
			ID, Site  string
			Installed bool
		}
	}
	until(t, "every agent is listed as missing", func() bool {
		list.Providers = nil
		if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
			t.Fatal(err)
		}
		for _, one := range list.Providers {
			if one.Installed {
				return false
			}
		}
		return len(list.Providers) > 2
	})
	theirs := map[string]bool{"cursor": true, "fx": true, "pi": true}
	for _, one := range list.Providers {
		if theirs[one.ID] != strings.HasPrefix(one.Site, "https://") {
			t.Errorf("%s names the page %q: only what Intra can't install has one", one.ID, one.Site)
		}
	}
}
