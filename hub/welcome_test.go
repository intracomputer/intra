package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The welcome is for a Mac where Intra has nothing of the person's: a person who had Intra before it
// had a welcome never meets it, whatever part of their data is there.
func TestTheWelcomeOpensOnlyWhereNothingWas(t *testing.T) {
	t.Parallel()
	bundle := t.TempDir()
	bundleFolder(t, bundle, "aaaaaaa", 1, map[string]string{"page": "A"})
	for name, one := range map[string]struct {
		files map[string]string
		at    string
	}{
		"nothing": {nil, "browser"},
		"what the app and a hub that never served leave": {map[string]string{"hub.log": "hub: serving\n", "hub.launched": "1\n"}, "browser"},
		"a window and years of chats": {map[string]string{
			"shell.json":                 `{"sidebarWidth":280,"sidebarCollapsed":false,"rightPanelWidth":420,"place":"code:t1"}`,
			"agents/data/threads.sqlite": "made up", "code/values/0a.json": `{"key":"sidebar","value":{}}`,
			"browser/data/history.json": "[]", "grants.json": "{}",
		}, ""},
		"chats, but no window kept": {map[string]string{"agents/data/threads.sqlite": "made up"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for file, text := range one.files {
				path := filepath.Join(root, file)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			h := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa")).waitUp()
			if at := h.must("shell.get", `{}`)["welcome"]; at != one.at {
				t.Errorf("the welcome is at %q, not %q", at, one.at)
			}
			// Left half way, it goes on there when the app starts again.
			if one.at == "" {
				return
			}
			h.must("shell.set", `{"sidebarWidth":264,"sidebarCollapsed":true,"rightPanelWidth":340,"welcome":"agents"}`)
			h.stop()
			if at := launchHub(t, hubProgram(t), root, filepath.Join(bundle, "aaaaaaa")).waitUp().must("shell.get", `{}`)["welcome"]; at != "agents" {
				t.Errorf("started again, the welcome is at %q", at)
			}
		})
	}
}
