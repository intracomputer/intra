package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A pull or a rebase during a turn brings files the turn did not write: its checkpoint lists only
// what was changed here, committed or not.
func TestACheckpointLeavesOutWhatAPullBrought(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"--no-rebase", "--rebase"} {
		t.Run(strings.TrimLeft(how, "-"), func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			theirs, ours := filepath.Join(base, "theirs"), filepath.Join(base, "ours")
			save := func(dir, name string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			commit := func(dir, name string) {
				save(dir, name)
				gitRun(t, dir, "add", name)
				gitRun(t, dir, "-c", "user.name=A", "-c", "user.email=a@b.c", "-c", "commit.gpgsign=false", "commit", "-qm", name)
			}
			gitRun(t, base, "init", "-q", "-b", "main", theirs)
			commit(theirs, "first.txt")
			gitRun(t, base, "clone", "-q", theirs, ours)

			root, log := t.TempDir(), filepath.Join(t.TempDir(), "opencode.log")
			h := openCodeHub{startEngineHubAt(t, root, map[string][]string{"agents": openCodeEnv(log)}), log}
			h.settled(t)
			var started struct {
				Thread struct{ ID string } `json:"thread"`
			}
			raw := h.must("threads.start", fmt.Sprintf(`{"provider":"opencode","cwd":%q,"text":"wait"}`, ours))
			if err := json.Unmarshal(raw, &started); err != nil {
				t.Fatal(err)
			}
			thread := started.Thread.ID
			until(t, "OpenCode works", func() bool { return len(standsAt(t, h.engineHub, thread).Rows) > 1 })
			commit(theirs, "pulled.txt")
			commit(ours, "committed.txt")
			gitRun(t, ours, "-c", "user.name=A", "-c", "user.email=a@b.c", "-c", "commit.gpgsign=false", "pull", "-q", "--no-edit", how)
			save(ours, "written.txt")
			h.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"go on"}`, thread))

			// No screen shows a checkpoint's files yet: they are read where the program keeps them.
			var files string
			until(t, "the checkpoint is kept", func() bool {
				files = checkpointFiles(root, thread)
				return files != ""
			})
			if files != "committed.txt written.txt" {
				t.Errorf("the checkpoint lists %q", files)
			}
		})
	}
}

// checkpointFiles is the names a thread's last checkpoint lists, or "" while it has none.
func checkpointFiles(root, thread string) string {
	var store string
	_ = filepath.WalkDir(root, func(path string, _ fs.DirEntry, _ error) error {
		if filepath.Base(path) == "threads.sqlite" {
			store = path
		}
		return nil
	})
	out, _ := exec.Command("/usr/bin/sqlite3", "-readonly", store, fmt.Sprintf(
		`SELECT group_concat(json_extract(value, '$.path'), ' ') FROM orchestration_v2_projection_checkpoints, json_each(payload_json, '$.files') WHERE thread_id = '%s' AND ordinal_within_scope = 1`, thread)).Output()
	return strings.TrimSpace(string(out))
}
