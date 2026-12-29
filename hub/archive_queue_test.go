package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

// A message that waits when its chat goes to the archive, alone or with its project, waits there still when the chat is
// brought back: held, never sent by itself, and sent once the person lets it go on.
func TestAWaitingMessageComesBackWithItsChat(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	project := tempFolder(t)
	stopped := func(words string) string {
		t.Helper()
		chat := startedIn(t, h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"text":"/stream 200"}`, project)))
		h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":%q,"queue":true}`, chat, "/say "+words))
		h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, chat))
		until(t, "the chat stops", func() bool { return isIdle(t, h, chat) })
		return chat
	}
	type stands struct {
		Thread struct {
			QueueHeld bool                    `json:"queueHeld"`
			Queue     []struct{ Text string } `json:"queue"`
		} `json:"thread"`
	}
	waits := func(when, chat, words string) {
		t.Helper()
		var now stands
		raw := h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, chat))
		if err := json.Unmarshal(raw, &now); err != nil {
			t.Fatal(err)
		}
		if !now.Thread.QueueHeld || len(now.Thread.Queue) != 1 || now.Thread.Queue[0].Text != "/say "+words {
			t.Errorf("%s, what waits: %+v", when, now.Thread)
		}
	}

	alone, along := stopped("one"), stopped("two")
	waits("stopped", alone, "one")
	h.must("threads.archive", fmt.Sprintf(`{"threadId":%q,"archived":true}`, alone))
	waits("in the archive", alone, "one")

	var listed struct{ Projects []struct{ ID string } }
	if err := json.Unmarshal(h.must("projects.list", `{}`), &listed); err != nil || len(listed.Projects) != 1 {
		t.Fatalf("projects.list: %+v (%v)", listed, err)
	}
	h.must("projects.remove", fmt.Sprintf(`{"commandId":"remove","projectId":%q,"threadIds":[%q]}`, listed.Projects[0].ID, along))

	for chat, words := range map[string]string{alone: "one", along: "two"} {
		h.must("threads.archive", fmt.Sprintf(`{"threadId":%q,"archived":false}`, chat))
		waits("brought back", chat, words)
		h.must("threads.resume", fmt.Sprintf(`{"threadId":%q}`, chat))
		until(t, "it is answered", func() bool {
			rows := standsAt(t, h, chat).Rows
			return isIdle(t, h, chat) && len(rows) > 0 && rows[len(rows)-1].Text == words
		})
	}
}
