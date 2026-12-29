package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
		if _, why := h.mustErr("providers.install", pressed(id)); !strings.Contains(why, "already on this Mac") {
			t.Fatalf("%s again: %s", id, why)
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
