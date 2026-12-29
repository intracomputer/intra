package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signInStep(t *testing.T, h *engineHub) string {
	t.Helper()
	var list struct {
		SignIn *struct{ Step, Provider, Message string }
	}
	if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	if list.SignIn == nil {
		return ""
	}
	return strings.TrimSpace(list.SignIn.Step + " " + list.SignIn.Provider + " " + list.SignIn.Message)
}

func addClaude(t *testing.T, h *engineHub, params string) string {
	t.Helper()
	var added struct{ Provider struct{ ID string } }
	if err := json.Unmarshal(h.must("providers.add", params), &added); err != nil || added.Provider.ID == "" {
		t.Fatalf("added: %+v (%v)", added, err)
	}
	return added.Provider.ID
}

// A person adds an account in the app: it is a provider of its own under the name they gave it, signed
// out until they allow it on Claude's own page, and there after a restart too.
func TestAClaudeAccountIsAddedInTheApp(t *testing.T) {
	t.Parallel()
	home, root := t.TempDir(), t.TempDir()
	writeTree(t, home, map[string]string{".claude.json": `{"email":"me@home.test"}`})
	h := openAccountsHub(t, home, root)
	until(t, "the first account", func() bool { return claudeListed(t, h).Accounts[0].Email != "" })
	id := addClaude(t, h, `{"provider":"claude-code","name":"Work","color":"prism.2"}`)
	signIn := func() string {
		t.Helper()
		var page struct{ URL string }
		if err := json.Unmarshal(h.must("providers.sign-in", fmt.Sprintf(`{"provider":%q}`, id)), &page); err != nil || !strings.HasPrefix(page.URL, "https://claude.ai/") {
			t.Fatalf("the page: %q (%v)", page.URL, err)
		}
		return page.URL
	}
	made := func() int {
		t.Helper()
		count := 0
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err == nil && entry.IsDir() && filepath.Base(filepath.Dir(path)) == "claude-accounts" {
				count++
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return count
	}
	if made() != 1 || len(claudeListed(t, h).Accounts) != 2 {
		t.Fatalf("added: %d folders", made())
	}

	page := signIn()
	if again := signIn(); again != page {
		t.Fatalf("asked again it is another page: %s, %s", page, again)
	}
	if _, said := h.mustErr("providers.sign-in", `{"provider":"claude-code"}`); !strings.Contains(said, "Another sign-in is under way") {
		t.Fatalf("a second sign-in: %s", said)
	}
	if step := signInStep(t, h); step != "waiting "+id {
		t.Fatalf("while it waits: %q", step)
	}
	h.must("providers.sign-in-cancel", `{}`)
	if step := signInStep(t, h); step != "" || made() != 1 {
		t.Fatalf("cancelled: %q, %d folders", step, made())
	}

	signIn()
	writeTree(t, home, map[string]string{"allows": "no"})
	until(t, "the refusal is told", func() bool { return strings.HasPrefix(signInStep(t, h), "failed") })
	signIn()
	writeTree(t, home, map[string]string{"allows": "me@work.test"})
	until(t, "the account joins", func() bool { return claudeListed(t, h).Accounts[1].Email != "" && signInStep(t, h) == "" })
	work := claudeListed(t, h).Accounts[1]
	if work.Name != "Work" || work.Email != "me@work.test" || work.Folder != "" || made() != 1 {
		t.Fatalf("the account added: %+v, %d folders", work, made())
	}
	h.must("providers.update", fmt.Sprintf(`{"provider":%q,"name":"Studio","color":"prism.4"}`, work.ID))
	h.run.Close()
	h = openAccountsHub(t, home, root)
	until(t, "both after a restart", func() bool {
		all := claudeListed(t, h).Accounts
		return len(all) == 2 && all[1].ID == work.ID && all[1].Name == "Studio"
	})
	if !strings.Contains(string(h.must("providers.list", `{}`)), `"color":"prism.4"`) {
		t.Fatal("the colour is lost")
	}
}

// An account that is signed out is signed in where it is.
func TestASignedOutClaudeAccountSignsInInTheApp(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	h := openAccountsHub(t, home, t.TempDir())
	until(t, "nobody is signed in", func() bool { return claudeListed(t, h).SignedIn == "false" })
	h.must("providers.sign-in", `{"provider":"claude-code"}`)
	if step := signInStep(t, h); step != "waiting claude-code" {
		t.Fatalf("while it waits: %q", step)
	}
	writeTree(t, home, map[string]string{"allows": "me@home.test"})
	until(t, "it is ready", func() bool { now := claudeListed(t, h); return now.Ready && now.Folder == "~/.claude" })
	if _, err := os.Stat(filepath.Join(home, ".claude.json")); err != nil {
		t.Fatal(err)
	}
}

// An account removed is gone from the list, after a restart too. One added in the app is signed out
// and its folder deleted; the person's own folder is not touched. Its chats stay and go on elsewhere.
func TestAClaudeAccountIsRemoved(t *testing.T) {
	t.Parallel()
	home, root := t.TempDir(), t.TempDir()
	writeTree(t, home, map[string]string{
		".claude.json": `{"email":"me@home.test"}`, ".claude-work/.claude.json": `{"email":"me@work.test"}`,
	})
	h := openAccountsHub(t, home, root)
	count := func(n int) func() bool {
		return func() bool { return len(claudeListed(t, h).Accounts) == n && claudeListed(t, h).Ready }
	}
	until(t, "both accounts", count(2))
	h.must("providers.sign-in", fmt.Sprintf(`{"provider":%q}`, addClaude(t, h, `{"provider":"claude-code","name":"Made"}`)))
	writeTree(t, home, map[string]string{"allows": "me@made.test"})
	until(t, "the third", func() bool { all := claudeListed(t, h).Accounts; return len(all) == 3 && all[2].Email != "" })
	ids := map[string]string{}
	for _, account := range claudeListed(t, h).Accounts {
		ids[account.Name] = account.ID
	}
	var started struct{ Thread struct{ ID string } }
	raw := h.must("threads.start", fmt.Sprintf(`{"provider":%q,"cwd":%q,"text":"hello"}`, ids["Made"], t.TempDir()))
	if err := json.Unmarshal(raw, &started); err != nil {
		t.Fatal(err)
	}
	chat := started.Thread.ID
	followUntilIdle(t, h, chat)
	remove := func(name string) string { return fmt.Sprintf(`{"provider":%q}`, ids[name]) }
	h.must("providers.remove", remove("Made"))
	h.must("providers.remove", remove("Claude Work"))
	if _, said := h.mustErr("providers.remove", remove("Claude")); !strings.Contains(said, "only account") {
		t.Fatalf("the last one: %s", said)
	}
	for _, again := range []bool{false, true} {
		if again {
			h.run.Close()
			h = openAccountsHub(t, home, root)
		}
		until(t, "one is left", count(1))
		if at := standsAt(t, h, chat).Thread.Provider; at != ids["Made"] {
			t.Fatalf("the chat's account: %q", at)
		}
		if _, said := h.mustErr("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"more"}`, chat)); !strings.Contains(said, "Made isn't signed in.") {
			t.Fatalf("a message on the account removed: %s", said)
		}
	}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && filepath.Base(filepath.Dir(path)) == "claude-accounts" {
			t.Errorf("left on disk: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(filepath.Join(home, ".claude-work/.claude.json")); err != nil || !strings.Contains(string(kept), "me@work.test") {
		t.Fatalf("the person's own folder: %s (%v)", kept, err)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"go on","provider":%q}`, chat, ids["Claude"]))
	followUntilIdle(t, h, chat)
}
