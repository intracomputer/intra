package main

import (
	"strings"
	"testing"
	"time"
)

// A site that signs somebody in, a locked one too, sends the tab on with a code in its address: an agent hears
// of the page, and never of the code.
func TestAnAgentIsNotToldTheCodeInAnAddress(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueThreadAgent("chat-1")
	const code, short = "4%2F0AVMBsJh7xQpLw9dRk2", "829104"
	const at = "https://example.com/back?lang=pt&code=" + code + "&state=open#pin=" + short
	stub.moveTab(at)
	stub.mu.Lock()
	stub.closed = []string{`{"id":"c1","title":"example.com/back?code=` + code + `","url":"` + at + `"}`}
	stub.evaluated = `"` + at + ` and 4/0AVMBsJh7xQpLw9dRk2"`
	stub.mu.Unlock()
	never := func(what, text string) {
		t.Helper()
		for _, secret := range []string{code, "0AVMBsJh7xQpLw9dRk2", short} {
			if strings.Contains(text, secret) {
				t.Errorf("%s tells %q: %s", what, secret, text)
			}
		}
	}
	for what, script := range map[string]string{
		"the list of tabs":      `JSON.stringify(await tabs())`,
		"the page's address":    `const p = await attach("7"); await p.snapshot() + p.url()`,
		"a script in the page":  `const q = await attach("7"); await q.evaluate(() => location.href)`,
		"the person's tabs":     `JSON.stringify(await browser.tabs.list())`,
		"the tabs closed again": `JSON.stringify(await browser.tabs.closed())`,
	} {
		text, failed := runScript(t, run, agent, script)
		if failed || !strings.Contains(text, "example.com/back?lang=pt&code=[hidden]") && !strings.Contains(text, "back?code=[hidden]") {
			t.Errorf("%s: %s", what, text)
		}
		if what != "the tabs closed again" && !strings.Contains(text, "&state=open") {
			t.Errorf("%s hides more than a code: %s", what, text)
		}
		never(what, text)
	}
	for _, route := range []string{"browser.tabs", "browser.snapshot"} {
		answer, rerr := browserCall(t, run, agent, route, `{"tab":"7"}`)
		if rerr != "" {
			t.Errorf("%s: %s", route, rerr)
		}
		never(route, string(answer))
	}
	if answer, _ := browserCall(t, run, run.Person, "browser.tabs", `{}`); !strings.Contains(string(answer), short) {
		t.Errorf("the person's own list: %s", answer)
	}
}

// History is told without them too, and a page is deleted by the address it was told with.
func TestAPageOfHistoryGoesByTheAddressItWasToldWith(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	now := time.Now().UnixMilli()
	stub.mu.Lock()
	stub.visited = []stubPage{{"https://example.com/back?code=Zk81Pq77&n=1", "Signed in", now - 2000, 1}, {"https://example.com/back?lang=pt", "Back", now - 1000, 1}}
	stub.mu.Unlock()
	agent := run.book.IssueThreadAgent("chat-1")
	done := asking(t, run, agent, `const told = await browser.history.search("back"); told.map((p) => p.url).join(" ")`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; strings.Contains(text, "Zk81Pq77") || !strings.Contains(text, "code=[hidden]&n=1") {
		t.Errorf("the history: %s", text)
	}
	done = asking(t, run, agent, `(await browser.history.remove(told.find((p) => p.title === "Signed in"))).removed`)
	answerAsk(t, run, "chat:chat-1", "approve")
	text := <-done
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.visited) != 1 || stub.visited[0].Title != "Back" {
		t.Errorf("deleted by its told address: %s, left %v", text, stub.visited)
	}
}

// The browser hides what is long; a code of a few characters is told by its name alone.
func TestAShortSecretOfARequestIsNotTold(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	const shop = "https://example.com/"
	list := func(body string, events ...string) string {
		t.Helper()
		stub.ask(body, false, append(events, sent("1", shop+"api/reset/k7Pq2x", shop), got("1", 200), sent("2", shop+"api/orders/2024/list", shop), got("2", 200))...)
		text, failed := runScript(t, run, agent, `await open("https://example.com/"); JSON.stringify([await page.requests(), await page.response("1")])`)
		if failed {
			t.Fatal(text)
		}
		return text
	}
	text := list(`{"body":"{\"fields\":[{\"name\":\"otp\",\"value\":\"4821\"},{\"value\":77,\"name\":\"city\"}],\"pairs\":[[\"csrf\",\"a1b2\"]]}","cut":false}`)
	for _, want := range []string{"api/reset/[hidden]", "api/orders/2024/list", "city", "77", "otp"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q: %s", want, text)
		}
	}
	// The same cut off in the middle, and written in a page.
	text += list(`{"body":"[{\"value\":\"4821\",\"name\":\"otp\"},{\"name\":\"city\",\"value\":\"Rome\"},{\"na","cut":true}`)
	text += list(`{"body":"<input name=pin value='48 21'><script>x={key:\"csrf_token\", value: \"a1b2\"}</script><p>Rome</p>","cut":false}`)
	for _, never := range []string{"k7Pq2x", "4821", "48 21", "a1b2"} {
		if strings.Contains(text, never) {
			t.Errorf("a script saw %q: %s", never, text)
		}
	}
	if strings.Count(text, "Rome") < 2 {
		t.Errorf("more is hidden than the secrets: %s", text)
	}
}
