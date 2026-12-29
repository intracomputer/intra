package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filesWith lists the files under a folder that hold the word, the SQLite log and shared memory included.
func filesWith(root, word string) (found []string) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return nil
		}
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), word) {
			found = append(found, strings.TrimPrefix(path, root))
		}
		return nil
	})
	return found
}

// A deleted chat leaves no word, picture or folder behind. What a fork still shows goes with the last fork.
func TestADeletedChatIsGoneFromDisk(t *testing.T) {
	t.Parallel()
	const word, picture = "quokkaberry", "marsupialpixels"
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "CLAUDE_CONFIG_DIR="+t.TempDir())
	root := h.run.root
	gone := func(what string) {
		t.Helper()
		var left []string
		defer func() {
			if t.Failed() {
				t.Logf("%s: still in %v", what, left)
			}
		}()
		eventually(t, what, func() bool {
			left = append(filesWith(root, word), filesWith(root, picture)...)
			scratch, _ := filepath.Glob(filepath.Join(root, "plugins/agents/data/scratch/*"))
			left = append(left, scratch...)
			return len(left) == 0
		})
	}
	start := func() string {
		t.Helper()
		var out struct{ Thread struct{ ID, Cwd string } }
		raw := h.must("threads.start", fmt.Sprintf(`{"provider":"claude-code","cwd":null,"title":%q,"text":%q,"attachments":[{"name":"a.txt","type":"text/plain","data":%q}]}`,
			"About "+word, "Say "+word, base64.StdEncoding.EncodeToString([]byte(picture))))
		if err := json.Unmarshal(raw, &out); err != nil || out.Thread.ID == "" {
			t.Fatalf("threads.start: %s (%v)", raw, err)
		}
		followUntilIdle(t, h, out.Thread.ID)
		if len(filesWith(root, word)) == 0 || len(filesWith(root, picture)) == 0 {
			t.Fatal("nothing was kept, so this proves nothing")
		}
		return out.Thread.ID
	}
	remove := func(id string) { t.Helper(); h.must("threads.delete", fmt.Sprintf(`{"threadId":%q}`, id)) }

	remove(start())
	gone("a deleted chat to leave the disk")

	source := start()
	h.must("threads.fork", fmt.Sprintf(`{"threadId":%q,"id":"fork-a"}`, source))
	h.must("threads.send", `{"threadId":"fork-a","text":"Go on"}`)
	followUntilIdle(t, h, "fork-a")
	h.must("threads.fork", `{"threadId":"fork-a","id":"fork-b"}`)
	remove(source)
	remove("fork-a")
	// Another chat's delete purges whatever can go, which must not be what fork-b shows.
	other := startClaude(t, h, "Something else")
	followUntilIdle(t, h, other)
	remove(other)
	eventually(t, "the other chat to go", func() bool { return len(filesWith(root, "Something else")) == 0 })
	followUntilIdle(t, h, "fork-b")
	if rows, _ := json.Marshal(claudeRowsNow(t, h, "fork-b")); !strings.Contains(string(rows), word) {
		t.Fatalf("the fork lost what it was forked from: %s", rows)
	}
	if len(filesWith(root, picture)) == 0 {
		t.Fatal("the fork lost its picture")
	}
	remove("fork-b")
	gone("a chat to go with its last fork")
}
