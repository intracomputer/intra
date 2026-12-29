package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A message sent while a reply runs waits behind it: until then it can be edited and withdrawn.
// Once it went out, both answer taken and the text stands.
func TestAWaitingMessageIsEditedAndWithdrawn(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	call := func(route, params string, out any) {
		t.Helper()
		raw := h.must(route, params)
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: %s (%v)", route, raw, err)
		}
	}
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	call("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"text":"/wait"}`, t.TempDir()), &started)
	thread := started.Thread.ID
	send := func(text string) string {
		t.Helper()
		var sent struct {
			RunID string `json:"runId"`
		}
		call("threads.send", fmt.Sprintf(`{"threadId":%q,"text":%q}`, thread, text), &sent)
		return sent.RunID
	}
	taken := func(route, run, more string) bool {
		t.Helper()
		var res struct {
			Taken *bool `json:"taken"`
		}
		call(route, fmt.Sprintf(`{"threadId":%q,"runId":%q%s}`, thread, run, more), &res)
		if res.Taken == nil {
			t.Fatalf("%s says nothing of taken", route)
		}
		return *res.Taken
	}

	withdrawn, kept := send("/say withdraw me"), send("/say as first written")
	if taken("threads.steer-cancel", withdrawn, "") {
		t.Fatal("cancel of a waiting message: want taken:false")
	}
	if !taken("threads.steer-cancel", withdrawn, "") || !taken("threads.steer-edit", withdrawn, `,"text":"late"`) {
		t.Fatal("a withdrawn message no longer waits: want taken:true")
	}
	if taken("threads.steer-edit", kept, `,"text":"/say as edited"`) {
		t.Fatal("edit of a waiting message: want taken:false")
	}

	h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, thread))
	h.must("threads.resume", fmt.Sprintf(`{"threadId":%q}`, thread))
	followUntilIdle(t, h, thread)
	if !taken("threads.steer-cancel", kept, "") || !taken("threads.steer-edit", kept, `,"text":"late"`) {
		t.Fatal("a message that went out stands: want taken:true")
	}
	var follow struct {
		Rows []struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		} `json:"rows"`
	}
	call("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread), &follow)
	var said []string
	for _, row := range follow.Rows {
		if row.Kind == "user_message" {
			said = append(said, row.Text)
		}
	}
	if got := strings.Join(said, " | "); got != "/wait | /say as edited" {
		t.Fatalf("the person's messages: %s", got)
	}
}
