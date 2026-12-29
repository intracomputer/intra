package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type replyDiff struct {
	Kept    bool
	Replies []struct {
		RunID, EndedAt string
		Number         int
	}
	Files []struct {
		Path, Diff     string
		Added, Removed int
		Truncated      bool
	}
}

func (d replyDiff) paths() string {
	var all []string
	for _, file := range d.Files {
		all = append(all, file.Path)
	}
	return strings.Join(all, " ")
}

// A chat whose replies change its folder: each one waits until the test has changed the files.
type diffChat struct {
	openCodeHub
	t       *testing.T
	thread  string
	dir     string
	replies []string
}

func diffChatIn(t *testing.T, dir string) *diffChat {
	t.Helper()
	c := &diffChat{openCodeHub: startOpenCodeHub(t), t: t, dir: dir}
	c.settled(t)
	return c
}

func (c *diffChat) reply(change func()) {
	c.t.Helper()
	method, params := "threads.send", fmt.Sprintf(`{"threadId":%q,"text":"wait"}`, c.thread)
	if c.thread == "" {
		method, params = "threads.start", fmt.Sprintf(`{"provider":"opencode","cwd":%q,"text":"wait"}`, c.dir)
	}
	var said struct {
		RunID  string `json:"runId"`
		Thread struct{ ID string }
	}
	if err := json.Unmarshal(c.must(method, params), &said); err != nil {
		c.t.Fatal(err)
	}
	if c.thread == "" {
		c.thread = said.Thread.ID
	}
	before := len(c.replies)
	c.replies = append(c.replies, said.RunID)
	until(c.t, "the reply waits for the test", func() bool {
		raw := string(c.must("threads.read", fmt.Sprintf(`{"thread":%q}`, c.thread)))
		return strings.Count(raw, "Waiting.") > before
	})
	change()
	c.must("threads.steer", fmt.Sprintf(`{"threadId":%q,"text":"go on"}`, c.thread))
	// No pause after it: a diff asked for as the reply ends waits for its checkpoint.
	c.must("threads.wait", fmt.Sprintf(`{"threadId":%q,"timeoutMs":10000}`, c.thread))
}

func (c *diffChat) diff(reply string) replyDiff {
	c.t.Helper()
	params := map[string]string{"threadId": c.thread}
	if reply != "" {
		params["runId"] = reply
	}
	raw, _ := json.Marshal(params)
	var out replyDiff
	if err := json.Unmarshal(c.must("threads.diff", string(raw)), &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

func repositoryOf(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, files)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "-c", "user.name=A", "-c", "user.email=a@b.c", "-c", "commit.gpgsign=false", "commit", "-qm", "first")
	return dir
}

func remove(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// One reply tells its own changes, and the thread those of all, each by kind of change.
func TestAReplyTellsWhatItChanged(t *testing.T) {
	t.Parallel()
	long := "one\ntwo\nthree\nfour\nfive\nsix\n"
	dir := repositoryOf(t, map[string]string{"edited.txt": "old\n", "gone.txt": "x\ny\n", "old name.txt": long, "picture": "a\x00b"})
	// The person's own, from before the chat.
	writeTree(t, dir, map[string]string{"mine.txt": "mine\n"})
	c := diffChatIn(t, dir)
	c.reply(func() {
		writeTree(t, dir, map[string]string{"edited.txt": "new\n", "added.txt": "a\nb\n", "é name.txt": long + "seven\n", "picture": "a\x00c"})
		remove(t, dir, "gone.txt")
		remove(t, dir, "old name.txt")
	})
	c.reply(func() { writeTree(t, dir, map[string]string{"edited.txt": "newer\n", "later.txt": "z\n"}) })

	first := c.diff(c.replies[0])
	if !first.Kept || first.paths() != "added.txt edited.txt gone.txt picture é name.txt" {
		t.Fatalf("the first reply: %+v", first)
	}
	for i, want := range []struct {
		added, removed int
		says           []string
	}{
		{2, 0, []string{"new file mode", "+a\n+b"}},
		{1, 1, []string{"-old\n+new\n"}},
		{0, 2, []string{"deleted file mode", "-x\n-y"}},
		{0, 0, nil},
		{1, 0, []string{"rename from old name.txt", "+seven"}},
	} {
		file := first.Files[i]
		if file.Added != want.added || file.Removed != want.removed || file.Truncated || (want.says == nil) != (file.Diff == "") {
			t.Errorf("%s: %+v", file.Path, file)
		}
		for _, words := range want.says {
			if !strings.Contains(file.Diff, words) {
				t.Errorf("%s does not say %q: %s", file.Path, words, file.Diff)
			}
		}
	}
	if second := c.diff(c.replies[1]); !second.Kept || second.paths() != "edited.txt later.txt" || !strings.Contains(second.Files[0].Diff, "-new\n+newer\n") {
		t.Errorf("the second reply: %+v", second)
	}
	whole := c.diff("")
	if !whole.Kept || whole.paths() != "added.txt edited.txt gone.txt later.txt picture é name.txt" || !strings.Contains(whole.Files[1].Diff, "-old\n+newer\n") {
		t.Errorf("the whole thread: %+v", whole)
	}
	// Whatever was asked for, it tells which replies there are, by the ids their rows have.
	ids := replyIDs(t, c.engineHub, c.thread)
	for _, told := range []replyDiff{first, whole} {
		if all := told.Replies; len(all) != 2 || all[0].RunID != ids[len(ids)-1] || all[0].Number != 2 || all[1].RunID != ids[0] || all[1].Number != 1 || all[0].EndedAt <= all[1].EndedAt {
			t.Errorf("the replies: %+v", all)
		}
	}
	if code, said := c.mustErr("threads.diff", fmt.Sprintf(`{"threadId":%q,"runId":"another"}`, c.thread)); code != -32602 {
		t.Errorf("a reply that is not there: %d %q", code, said)
	}
}

// Paths are told from the thread's folder, and a long change is cut after a line with its counts whole.
func TestAReplyInAFolderOfARepository(t *testing.T) {
	t.Parallel()
	top := repositoryOf(t, map[string]string{"app/a.txt": "a\n", "big.txt": "b\n"})
	c := diffChatIn(t, filepath.Join(top, "app"))
	c.reply(func() {
		writeTree(t, top, map[string]string{"app/a.txt": "b\n", "app/big.txt": strings.Repeat("a line of a long file\n", 10_000)})
	})
	got := c.diff("")
	if !got.Kept || got.paths() != "a.txt big.txt" {
		t.Fatalf("%v %s", got.Kept, got.paths())
	}
	if big := got.Files[1]; !big.Truncated || big.Added != 10_000 || len(big.Diff) > 65_536 || !strings.HasSuffix(big.Diff, "long file\n") {
		t.Errorf("the long file: %d lines, %d bytes, cut %v", big.Added, len(big.Diff), big.Truncated)
	}
}

// Without its checkpoints a reply says that they are missing, not that nothing changed.
func TestAReplyWithoutACheckpointSaysSo(t *testing.T) {
	t.Parallel()
	t.Run("no git", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		c := diffChatIn(t, dir)
		c.reply(func() { writeTree(t, dir, map[string]string{"a.txt": "a\n"}) })
		for _, reply := range []string{"", c.replies[0]} {
			if got := c.diff(reply); got.Kept || len(got.Files) != 0 || len(got.Replies) != 0 {
				t.Errorf("%q: %+v", reply, got)
			}
		}
	})
	t.Run("refs gone", func(t *testing.T) {
		t.Parallel()
		dir := repositoryOf(t, map[string]string{"a.txt": "a\n"})
		c := diffChatIn(t, dir)
		c.reply(func() { writeTree(t, dir, map[string]string{"a.txt": "b\n"}) })
		if got := c.diff(""); !got.Kept || got.paths() != "a.txt" {
			t.Fatalf("while they are there: %+v", got)
		}
		for _, ref := range strings.Fields(gitRun(t, dir, "for-each-ref", "--format=%(refname)", "refs/t3")) {
			gitRun(t, dir, "update-ref", "-d", ref)
		}
		if got := c.diff(""); got.Kept || len(got.Files) != 0 || len(got.Replies) != 1 {
			t.Errorf("%+v", got)
		}
	})
}
