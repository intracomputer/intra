package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type otherAgent struct {
	ID       string
	Name     string
	SignedIn *bool
	Message  string
	Models   []struct{ ID string }
}

// An agent of which only the protocol is known is a provider like any other: it says its models, it is told to
// use the sign-in it has, and it goes back to its own mode after a plan. A program that only has its name isn't listed.
func TestAnAgentKnownOnlyByTheProtocol(t *testing.T) {
	t.Parallel()
	folder, out := t.TempDir(), filepath.Join(t.TempDir(), "signed-out")
	grok, _ := filepath.Abs("../plugins/agents/test/others/grok")
	for _, err := range []error{
		os.Symlink(grok, filepath.Join(folder, "grok")),
		os.WriteFile(filepath.Join(folder, "gemini"), []byte("#!/bin/sh\necho no agent\n"), 0o755),
		os.WriteFile(out, nil, 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h := startEngineHubEnv(t, map[string][]string{"agents": {"INTRA_AGENTS_MOCK=", "INTRA_OTHER_AGENTS=" + folder, "GROK_FAKE_SIGNED_OUT=" + out}})
	seen := func() (found map[string]otherAgent) {
		var list struct{ Providers []otherAgent }
		if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
			t.Fatal(err)
		}
		found = map[string]otherAgent{}
		for _, one := range list.Providers {
			found[one.ID] = one
		}
		return found
	}
	var list struct {
		Absent []struct{ ID, Name, RunsOn, Site string }
	}
	if err := json.Unmarshal(h.must("providers.list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	absent := map[string]string{}
	for _, one := range list.Absent {
		absent[one.ID] = one.Name + ", " + one.RunsOn + ", " + one.Site
	}
	if got := absent["copilot"]; got != "GitHub Copilot, Your Copilot plan, " {
		t.Errorf("Copilot, which is not here, is told as %q", got)
	}
	if absent["grok"] != "" || absent["gemini"] != "" {
		t.Errorf("a program that is here is told as absent: %v", absent)
	}
	until(t, "Grok Build to be signed out", func() bool {
		one := seen()["grok"]
		return one.SignedIn != nil && !*one.SignedIn && strings.Contains(one.Message, "grok login")
	})
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	// A chat asks again, whatever was said before.
	var started struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(h.must("threads.start", fmt.Sprintf(`{"provider":"grok","model":"grok-composer-2.5-fast","cwd":%q,"text":"Plan it","permission":"plan"}`, t.TempDir())), &started); err != nil {
		t.Fatal(err)
	}
	said := func() string {
		followUntilIdle(t, h, started.Thread.ID)
		rows := claudeRowsNow(t, h, started.Thread.ID)
		return rows[len(rows)-1].Text
	}
	if got := said(); got != "grok-composer-2.5-fast in plan" {
		t.Errorf("a plan was answered by %q", got)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Do it","permission":"full","model":"grok-build"}`, started.Thread.ID))
	if got := said(); got != "grok-build in normal" {
		t.Errorf("after the plan it was answered by %q", got)
	}
	all := seen()
	if one := all["grok"]; one.Name != "Grok Build" || one.SignedIn == nil || !*one.SignedIn || len(one.Models) != 2 || one.Models[0].ID != "grok-build" {
		t.Errorf("Grok Build is listed as %+v", one)
	}
	if one, listed := all["gemini"]; listed {
		t.Errorf("a program that is no agent is listed: %+v", one)
	}
}

// Copilot says in session/new a model that it does not run, so the model that was picked is written even when it is
// the one said: once for a chat's process, not before each message.
func TestCopilotIsToldTheModelItSaysItHas(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	stand, _ := filepath.Abs("../plugins/agents/test/others/grok")
	if err := os.Symlink(stand, filepath.Join(folder, "copilot")); err != nil {
		t.Fatal(err)
	}
	h := startEngineHubEnv(t, map[string][]string{"agents": {"INTRA_AGENTS_MOCK=", "INTRA_OTHER_AGENTS=" + folder}})
	var started struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(h.must("threads.start", fmt.Sprintf(`{"provider":"copilot","model":"grok-build","cwd":%q,"text":"Hi","permission":"full"}`, t.TempDir())), &started); err != nil {
		t.Fatal(err)
	}
	said := func() string {
		followUntilIdle(t, h, started.Thread.ID)
		rows := claudeRowsNow(t, h, started.Thread.ID)
		return rows[len(rows)-1].Text
	}
	if got := said(); got != "grok-build in normal, told 1" {
		t.Errorf("the first message was answered by %q", got)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Again","permission":"full"}`, started.Thread.ID))
	if got := said(); got != "grok-build in normal, told 1" {
		t.Errorf("the second message was answered by %q", got)
	}
}

// The list says what to type to sign in to such an agent, for as long as nobody is. Once that has run it is looked at when
// asked, and not only when its last answer is old.
func TestAnAgentSignedInToInATerminalIsLookedAtAgain(t *testing.T) {
	t.Parallel()
	folder, out := t.TempDir(), filepath.Join(t.TempDir(), "signed-out")
	stand, _ := filepath.Abs("../plugins/agents/test/others/grok")
	if err := os.Symlink(stand, filepath.Join(folder, "grok")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := startEngineHubEnv(t, map[string][]string{"agents": {"INTRA_AGENTS_MOCK=", "INTRA_OTHER_AGENTS=" + folder, "GROK_FAKE_SIGNED_OUT=" + out}})
	check := func() string { return string(h.must("providers.check", `{"provider":"grok"}`)) }
	until(t, "Grok Build to be signed out", func() bool { return strings.Contains(check(), `"signInLine":"grok login"`) })
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	if got := check(); !strings.Contains(got, `"signedIn":true`) || strings.Contains(got, "signInLine") {
		t.Errorf("after the sign-in it is told as %s", got)
	}
}
