package main

import (
	"os"
	"path/filepath"

	"testing"
)

// pluginsFolder lays out a throwaway --plugins folder as the bundle does: the repo's plug-ins
// named by their repo paths. Agents serves only its scripted provider (TestMain).
func pluginsFolder(t *testing.T, repo string, plugins ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Agents, Terminal, Files and Git serve providers@0, terminal@0, files@0 and git@0 for every Code delivery.
	for _, always := range []string{"agents", "terminal", "files", "git"} {
		if err := os.Symlink(filepath.Join(repo, "plugins", always), filepath.Join(dir, always)); err != nil {
			t.Fatal(err)
		}
	}
	for _, plugin := range plugins {
		if plugin == "plugins/agents" || plugin == "plugins/terminal" || plugin == "plugins/files" || plugin == "plugins/git" {
			continue
		}
		if err := os.Symlink(filepath.Join(repo, plugin), filepath.Join(dir, filepath.Base(plugin))); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
