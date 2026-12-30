package main

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A chat's agent controls the last tab it reached for as long as its turn runs, however quiet it is. It lets go
// when the turn ends, however it ends, when the person takes the tab, and when the tab closes.
func TestAnAgentControlsItsTabUntilItsTurnEnds(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	env := map[string][]string{"browser": {"INTRA_AGENT_ACTIVITY_MS=300"}}
	h := startEngineHubAt(t, root, env, "plugins/browser", "plugins/code")
	attachStubShell(t, h.run, false)
	waitForRoute(t, h.run, "browser.agent-activity")

	tabs := func() string {
		t.Helper()
		all := string(h.must("browser.agent-activity", `{}`))
		return all[:strings.Index(all, "]")+1]
	}
	const held, none = `{"tabs":["7"]`, `{"tabs":[]`
	still := func(why string) {
		t.Helper()
		time.Sleep(500 * time.Millisecond)
		if now := tabs(); now != held {
			t.Fatalf("%s: %s", why, now)
		}
	}
	letsGo := func(why string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); tabs() != none; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s, and the agent still has %s", why, tabs())
			}
		}
	}
	reach := func(chat, tab string) {
		t.Helper()
		if _, rerr := browserCall(t, h.run, chatToken(t, h, chat), "browser.snapshot", fmt.Sprintf(`{"tab":%q}`, tab)); rerr != "" {
			t.Fatalf("snapshot: %s", rerr)
		}
	}
	working := func() string {
		t.Helper()
		chat := startedIn(t, h.must("threads.start", `{"provider":"mock","cwd":null,"text":"/wait"}`))
		reach(chat, "7")
		return chat
	}
	stop := func(chat string) { h.must("threads.stop", fmt.Sprintf(`{"threadId":%q}`, chat)) }

	chat := working()
	if now := string(h.must("browser.agent-activity", `{}`)); !strings.Contains(now, `"acts":true`) {
		t.Fatalf("an agent is not at work in the tab it just read: %s", now)
	}
	still("a quiet agent whose turn runs let go")
	time.Sleep(200 * time.Millisecond) // past the time it is at work there after a step
	if now := string(h.must("browser.agent-activity", `{}`)); !strings.Contains(now, `"acts":false`) {
		t.Fatalf("an agent that does other things is still at work in its tab: %s", now)
	}
	stop(chat)
	letsGo("the turn was stopped")
	time.Sleep(600 * time.Millisecond) // twice as long as a tab shows what an agent did in it
	reach(chat, "7")
	letsGo("a call came long after its turn ended")
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/wait"}`, chat))
	for end := time.Now().Add(5 * time.Second); ; {
		reach(chat, "7")
		time.Sleep(400 * time.Millisecond) // past the time a call shows that holds nothing
		if tabs() == held {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the chat's next turn began, and its agent holds nothing")
		}
	}
	still("a quiet agent whose next turn runs let go")
	stop(chat)
	letsGo("the next turn was stopped")

	chat = working()
	h.must("browser.agent-control", `{"tab":"7","action":"takeOver"}`)
	h.must("browser.agent-control", `{"tab":"7","action":"handBack"}`)
	letsGo("the person had the tab, and nothing was done in it since")
	stop(chat)

	chat = working()
	h.must("browser.close", `{"tabs":["7"]}`)
	if now := tabs(); now != none {
		t.Fatalf("the tab is closed and the agent still has %s", now)
	}
	stop(chat)

	working()
	still("a quiet agent whose turn runs let go")
	pid := h.run.Programs.Program("agents", "routes").PID()
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	recoverWaitUp(t, h.run, "agents", "routes")
	letsGo("the program that ran the turn is gone")
}

// Only the program that runs the agents says that a turn began or ended, and only the hub tells the browser.
func TestNobodyElseSaysThatATurnChanged(t *testing.T) {
	t.Parallel()
	run, _ := startBrowserPackageStubEnv(t, nil)
	for who, token := range map[string]string{"the person": run.Person, "an agent": run.book.IssueThreadAgent("chat-1")} {
		for _, route := range []string{"threads.turn-changed", "browser.turn-changed"} {
			if got, rerr := browserCall(t, run, token, route, `{"threadId":"chat-1","running":false}`); !strings.Contains(rerr, "-32003") {
				t.Errorf("%s called %s: %s %s", who, route, got, rerr)
			}
		}
	}
}
