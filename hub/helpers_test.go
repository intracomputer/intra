package main

import (
	"os"
	"path/filepath"
	"slices"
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
	// Agents, Terminal, Files and Git serve providers@0, terminal@0, files@0 and git@0 for every Code delivery, and Code is
	// refused without Tasks: whoever asks for Code gets it.
	all := append([]string{"plugins/agents", "plugins/terminal", "plugins/files", "plugins/git"}, plugins...)
	if slices.Contains(plugins, "plugins/code") {
		all = append(all, "plugins/tasks")
	}
	slices.Sort(all)
	for _, plugin := range slices.Compact(all) {
		if err := os.Symlink(filepath.Join(repo, plugin), filepath.Join(dir, filepath.Base(plugin))); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
