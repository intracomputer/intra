package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openAccountsHub(t *testing.T, home, root string, env ...string) *engineHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	test := filepath.Join(repo, "plugins/agents/test")
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: root, Plugins: pluginsFolder(t, repo), Log: lineLog{t},
		Env: map[string][]string{"agents": append([]string{
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", "HOME=" + home, "CLAUDE_CONFIG_DIR=", "CLAUDE_ACCOUNTS=1",
			"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"),
			"CLAUDE_RECORDING=" + recordingOf(t, "t3code/multi_turn/claude_transcript"),
		}, env...)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &engineHub{t: t, run: run}
}

// Each run of the CLI for a chat: the folder it ran in and the session it went on with.
func claudeRuns(t *testing.T, log string) []string {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var runs []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var entry struct {
			Argv   []string
			Folder *string
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Folder == nil {
			continue
		}
		run := "new"
		for _, word := range entry.Argv {
			if strings.HasPrefix(word, "--resume") {
				run = "resumed"
			}
		}
		runs = append(runs, filepath.Base(*entry.Folder)+" "+run)
	}
	return runs
}

// Two accounts are two providers. Each chat runs in its own account's folder, after a restart too,
// and goes on in the other's when a message names it.
func TestEachClaudeAccountRunsItsOwnChats(t *testing.T) {
	t.Parallel()
	home, root, log := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "claude.log")
	writeTree(t, home, map[string]string{
		".claude.json": `{"email":"me@home.test"}`, ".claude-work/.claude.json": `{"email":"me@work.test"}`,
	})
	h := openAccountsHub(t, home, root, "CLAUDE_LOG="+log)
	until(t, "both accounts", func() bool {
		all := claudeListed(t, h).Accounts
		return len(all) == 2 && all[1].Email != ""
	})
	accounts := claudeListed(t, h).Accounts
	own, work := accounts[0], accounts[1]
	if fmt.Sprint(own) != "{claude-code Claude ~/.claude me@home.test Claude Max }" || work.Name != "Claude Work" || work.Folder != "~/.claude-work" || work.Email != "me@work.test" {
		t.Fatalf("the accounts: %+v", accounts)
	}
	start := func(provider string) string {
		t.Helper()
		var started struct{ Thread struct{ ID, Provider string } }
		raw := h.must("threads.start", fmt.Sprintf(`{"provider":%q,"cwd":%q,"text":"hello"}`, provider, t.TempDir()))
		if err := json.Unmarshal(raw, &started); err != nil || started.Thread.Provider != provider {
			t.Fatalf("a chat on %s: %s (%v)", provider, raw, err)
		}
		followUntilIdle(t, h, started.Thread.ID)
		return started.Thread.ID
	}
	send := func(thread, more string) {
		t.Helper()
		h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"and now?"%s}`, thread, more))
		followUntilIdle(t, h, thread)
	}
	ownChat, workChat := start(own.ID), start(work.ID)
	h.run.Close()
	h = openAccountsHub(t, home, root, "CLAUDE_LOG="+log)
	send(workChat, "")
	send(ownChat, fmt.Sprintf(`,"provider":%q`, work.ID))
	if now := standsAt(t, h, ownChat).Thread.Provider; now != work.ID {
		t.Fatalf("the chat moved to the other account runs on %q", now)
	}
	if got := strings.Join(claudeRuns(t, log), ", "); got != ". new, .claude-work new, .claude-work resumed, .claude-work new" {
		t.Fatalf("the runs: %s", got)
	}
}

// With no pick the default is Claude's own account, else the one used last. Signed in nowhere, the
// app says so, and sees the person sign in by itself.
func TestTheDefaultClaudeAccount(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".claude.json": "{}", ".claude-a/.claude.json": `{"email":"a@work.test"}`, ".claude-b/.claude.json": `{"email":"b@work.test"}`,
	})
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(home, ".claude-a/.claude.json"), past, past); err != nil {
		t.Fatal(err)
	}
	h := openAccountsHub(t, home, t.TempDir())
	until(t, "the two accounts", func() bool { return len(claudeListed(t, h).Accounts) == 2 })
	if now := claudeListed(t, h); now.Folder != "~/.claude-b" || !now.Ready {
		t.Fatalf("the default is %+v", now)
	}
	writeTree(t, home, map[string]string{".claude.json": `{"email":"me@home.test"}`})
	until(t, "Claude's own account comes first", func() bool { return claudeListed(t, h).Folder == "~/.claude" })

	home = t.TempDir()
	h = openAccountsHub(t, home, t.TempDir())
	until(t, "nobody is signed in", func() bool { return claudeListed(t, h).SignedIn == "false" })
	if now := claudeListed(t, h); now.Ready || len(now.Accounts) != 1 {
		t.Fatalf("with no account: %+v", now)
	}
	if _, said := h.mustErr("threads.start", fmt.Sprintf(`{"provider":"claude-code","cwd":%q,"text":"hi"}`, t.TempDir())); !strings.Contains(said, "Claude isn't signed in.") {
		t.Fatalf("a message while signed out: %s", said)
	}
	writeTree(t, home, map[string]string{".claude.json": `{"email":"me@home.test"}`})
	until(t, "the sign-in is seen", func() bool { return claudeListed(t, h).Ready })
}

// A folder found in the home is an account once somebody signed in there, and stays one signed out:
// a chat may be its own. Claude's own, never signed in, is listed only when nobody else is.
func TestAFolderNeverSignedInIsNoAccount(t *testing.T) {
	t.Parallel()
	home, root := t.TempDir(), t.TempDir()
	writeTree(t, home, map[string]string{
		".claude.json": "{}", ".claude-empty/.claude.json": "{}", ".claude-work/.claude.json": `{"email":"me@work.test"}`,
	})
	names := func(h *engineHub) string {
		var names []string
		for _, account := range claudeListed(t, h).Accounts {
			names = append(names, account.Name+" "+account.Email+account.Message)
		}
		return strings.Join(names, ", ")
	}
	h := openAccountsHub(t, home, root)
	until(t, "only the account signed in", func() bool { return names(h) == "Claude Work me@work.test" })
	writeTree(t, home, map[string]string{".claude-empty/.claude.json": `{"email":"me@new.test"}`})
	until(t, "a sign-in there makes it one", func() bool { return strings.Contains(names(h), "Claude Empty me@new.test") })

	h.run.Close()
	writeTree(t, home, map[string]string{".claude-work/.claude.json": "{}"})
	h = openAccountsHub(t, home, root)
	until(t, "the one signed out stays", func() bool {
		return names(h) == "Claude Empty me@new.test, Claude Work Claude Code is not signed in."
	})

	h.run.Close()
	writeTree(t, home, map[string]string{".claude.json": `{"email":"me@home.test"}`})
	h = openAccountsHub(t, home, root)
	until(t, "Claude's own", func() bool { return strings.HasPrefix(names(h), "Claude me@home.test") })
	h.run.Close()
	writeTree(t, home, map[string]string{".claude.json": "{}"})
	h = openAccountsHub(t, home, root)
	until(t, "Claude's own signed out stays too", func() bool { return strings.Contains(names(h), "Claude Claude Code is not signed in.") })
}
