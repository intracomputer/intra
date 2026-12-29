package main

import "testing"

// A call the contract refuses says so, and a chat in a folder without git has no changes to tell.
func TestAForkNeedsAChatAndADiffNeedsGit(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	if code, said := h.mustErr("threads.fork", `{}`); code != -32602 {
		t.Errorf("threads.fork without a thread: %d %q", code, said)
	}
	thread := h.thread(t.TempDir())
	if out := string(h.must("threads.diff", `{"threadId":"`+thread+`"}`)); out != `{"kept":false,"files":[],"replies":[]}` {
		t.Errorf("threads.diff: %s", out)
	}
	h.must("threads.send", `{"threadId":"`+thread+`","text":"/edit"}`)
	followUntilIdle(t, h, thread)
	if out := string(h.must("threads.diff", `{"threadId":"`+thread+`"}`)); out != `{"kept":false,"edited":true,"files":[],"replies":[]}` {
		t.Errorf("threads.diff after an edit: %s", out)
	}
}
