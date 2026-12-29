package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// sent is a request the page makes after every agent of the test came, as the browser tells it.
func sent(id, url, page string) string { return sentAt(time.Now().Add(time.Hour), id, url, page) }

func sentAt(at time.Time, id, url, page string) string {
	return fmt.Sprintf(`{"method":"Network.requestWillBeSent","params":{"requestId":%q,"documentURL":%q,"type":"Fetch","timestamp":10,"wallTime":%.3f,"request":{"method":"POST","url":%q,"hasPostData":true,"headers":{"authorization":"[hidden]"}}}}`,
		id, page, float64(at.UnixMilli())/1000, url)
}

func got(id string, status int) string {
	return fmt.Sprintf(`{"method":"Network.responseReceived","params":{"requestId":%q,"response":{"status":%d,"mimeType":"application/json","headers":{"content-type":"application/json","set-cookie":"[hidden]"}}}}`, id, status)
}

func (s *stubShell) ask(body string, holdsPassword bool, events ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devtools, s.body, s.holdsPassword = true, body, holdsPassword
	s.asked = append(s.asked, events...)
}

func TestAScriptReadsWhatThePageAskedFor(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	const shop = "https://example.com/"
	stub.ask(`{"body":"{\"error\":\"no such order\"}","cut":false}`, false,
		sent("1", shop+"api/order", shop), got("1", 404),
		`{"method":"Network.loadingFinished","params":{"requestId":"1","timestamp":10.25,"encodedDataLength":31}}`,
		sent("2", shop+"api/rate", shop),
		`{"method":"Network.loadingFailed","params":{"requestId":"2","timestamp":11,"errorText":"net::ERR_CONNECTION_REFUSED"}}`,
		sent("3", shop+"old", shop),
		strings.Replace(sent("3", shop+"new", shop), `"params":{`, `"params":{"redirectResponse":{"status":302},`, 1),
		`{"method":"Network.requestWillBeSent","params":{"requestId":"4","withheld":true}}`)

	text, failed := runScript(t, run, agent, `await open("https://example.com/"); JSON.stringify(await page.requests())`)
	for _, want := range []string{
		`"id":"1","method":"POST","url":"https://example.com/api/order","type":"fetch","status":404`, `"ms":250,"bytes":31`, `"sentBody":true`,
		`"failed":"net::ERR_CONNECTION_REFUSED"`, `"id":"3.hop1"`, `"status":302`, `{"id":"4","withheld":"made while the page held a password, or by a site locked from agents"}`,
	} {
		if failed || !strings.Contains(text, want) {
			t.Errorf("page.requests() does not say %s: %s", want, text)
		}
	}
	if !strings.Contains(stub.callWith("browser.open"), `"requests":true`) {
		t.Errorf("the page's first requests are not kept: %v", stub.calls)
	}
	text, failed = runScript(t, run, agent, `const one = await page.response("1"); JSON.stringify(one)`)
	if failed || !strings.Contains(text, `"body":"{\"error\":\"no such order\"}"`) || !strings.Contains(text, `"set-cookie":"[hidden]"`) {
		t.Errorf("page.response: %s", text)
	}
	if text, failed = runScript(t, run, agent, `await page.response("4")`); !failed || !strings.Contains(text, "held a password") {
		t.Errorf("a withheld request was read: %s", text)
	}
	if text, failed = runScript(t, run, agent, `await page.response("99")`); !failed || !strings.Contains(text, "no request") {
		t.Errorf("a request nobody knows: %s", text)
	}

	stub.ask("null", false)
	text, failed = runScript(t, run, agent, `const saved = page.waitForResponse("**/api/save"); saved.then; await sleep(0); let r; try { r = await page.waitForResponse("**/api/save", { timeout: 150 }) } catch (e) { r = e.message } r`)
	if failed || !strings.Contains(text, "no such response came") {
		t.Errorf("a response that never comes: %s", text)
	}
	stub.ask("null", false, sent("5", shop+"api/save", shop))
	go func() {
		time.Sleep(200 * time.Millisecond)
		stub.ask("null", false, got("5", 201))
	}()
	if text, failed = runScript(t, run, agent, `(await saved).status`); failed || !strings.Contains(text, "201") {
		t.Errorf("a response that comes: %s", text)
	}
}

// Nothing of a page that holds a password, of a locked site, of another agent's tab, or from before
// the agent worked in the tab.
func TestAScriptReadsNoRequestItMayNot(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueThreadAgent("chat-1")
	const list = `JSON.stringify(await page.requests())`
	const bank = "https://www.chase.com/"

	stub.ask(`{"body":"b","cut":false}`, false,
		sent("bank", bank+"pay", bank), got("bank", 200),
		sent("frame", "https://cdn.example.com/f", bank), sent("own", "https://example.com/own", "https://example.com/"), got("own", 200),
		sentAt(time.Now().Add(-time.Hour), "old", "https://example.com/before", "https://example.com/"),
		`{"method":"Network.requestWillBeSentExtraInfo","params":{"requestId":"half","headers":{"accept":"*/*"}}}`,
		sent("hop", "https://example.com/go", "https://example.com/"),
		strings.Replace(sent("hop", "https://example.com/end", "https://example.com/"), `"params":{`, `"params":{"redirectResponse":{"status":302,"headers":{"location":"https://www.chase.com/hop"}},`, 1))
	text, failed := runScript(t, run, agent, `await attach("7"); `+list)
	if failed || !strings.Contains(text, "example.com/own") {
		t.Fatalf("page.requests(): %s", text)
	}
	for _, never := range []string{"chase", "cdn.example", "before", "half"} {
		if strings.Contains(text, never) {
			t.Errorf("a script saw %q: %s", never, text)
		}
	}
	refused := func(what, says string, calls ...string) {
		t.Helper()
		// One script for all: the hub waits longer between each call and the next.
		text, _ := runScript(t, run, agent, `const said = []; for (const read of [async () => `+strings.Join(calls, ", async () => ")+`]) { try { await read(); said.push("READ") } catch (e) { said.push(e.message) } } said.join("\n")`)
		if strings.Contains(text, "READ") || strings.Count(text, says) != len(calls) {
			t.Errorf("%s: %s", what, text)
		}
	}
	if text, failed := runScript(t, run, agent, `JSON.stringify(await page.response("hop.hop1"))`); failed || strings.Contains(text, "chase") || !strings.Contains(text, `"location":"[hidden]"`) {
		t.Errorf("a hop to a locked site: %s", text)
	}
	refused("a request it may not know of", "no request", `page.response("bank")`, `page.response("frame")`, `page.response("old")`)
	if stub.saw("Network.getResponseBody") {
		t.Errorf("a body was asked for: %v", stub.calls)
	}

	stub.ask("null", true)
	refused("a page with a password", "holds a password", `page.requests()`, `page.response("own")`, `page.waitForResponse("**")`)
	stub.ask("null", false)

	stub.moveTab(bank)
	refused("a locked site", "no agents", `page.requests()`, `page.response("own")`)
	stub.moveTab("https://example.com/")

	stub.mu.Lock()
	stub.tabProfile = "private"
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, list); !failed || strings.Contains(text, "example.com/own") {
		t.Errorf("the private window's requests: %s", text)
	}
	stub.mu.Lock()
	stub.tabProfile = ""
	stub.mu.Unlock()

	if text, failed := runScript(t, run, agent, `await open("https://example.com/", { newTab: true })`); failed {
		t.Fatalf("open: %s", text)
	}
	if text, failed := runScript(t, run, run.book.IssueThreadAgent("chat-2"), `await attach("7"); `+list); !failed || !strings.Contains(text, "agent space") {
		t.Errorf("another agent's tab: %s", text)
	}
}

// Two agents in one tab of the person's: the second hears nothing of the first one's time there.
func TestAnAgentReadsOnlyRequestsSinceItCame(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	first, second := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	const list = `await attach("7"); JSON.stringify(await page.requests())`
	stub.ask("null", false)
	if text, failed := runScript(t, run, first, list); failed {
		t.Fatalf("the first comes: %s", text)
	}
	time.Sleep(20 * time.Millisecond)
	stub.ask("null", false, sentAt(time.Now(), "1", "https://example.com/mine", "https://example.com/"))
	if text, failed := runScript(t, run, first, list); failed || !strings.Contains(text, "/mine") {
		t.Fatalf("the first: %s", text)
	}
	time.Sleep(20 * time.Millisecond)
	if text, failed := runScript(t, run, second, list); failed || strings.Contains(text, "/mine") {
		t.Errorf("the second read the first one's: %s", text)
	}
}

// What a page asks for while the person has the tab is theirs, in the agent's own tab too.
func TestAnAgentReadsNoRequestOfThePersons(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.ask("null", false)
	agent := run.book.IssueBrowserAgent()
	const page, list = "https://example.com/", `JSON.stringify(await page.requests())`
	control := func(action string) {
		t.Helper()
		if _, rerr := browserCall(t, run, run.Person, "browser.agent-control", `{"tab":"7","action":"`+action+`"}`); rerr != "" {
			t.Fatal(rerr)
		}
	}
	if text, failed := runScript(t, run, agent, `await open("https://example.com/", { newTab: true })`); failed {
		t.Fatalf("open: %s", text)
	}
	stub.ask("null", false, sentAt(time.Now(), "1", page+"mine", page))
	if text, failed := runScript(t, run, agent, list); failed || !strings.Contains(text, "/mine") {
		t.Fatalf("its own: %s", text)
	}
	control("takeOver")
	if text, failed := runScript(t, run, agent, list); !failed || !strings.Contains(text, "the person has this tab") {
		t.Errorf("while the person has it: %s", text)
	}
	for i := 0; i < 100 && !stub.saw("Network.disable"); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !stub.saw("Network.disable") {
		t.Errorf("the browser still listens: %v", stub.calls)
	}
	theirs := sentAt(time.Now(), "2", page+"theirs", page)
	time.Sleep(20 * time.Millisecond)
	control("handBack")
	time.Sleep(20 * time.Millisecond)
	stub.ask("null", false, theirs, sentAt(time.Now(), "3", page+"after", page))
	if text, failed := runScript(t, run, agent, list); failed || strings.Contains(text, "/mine") || strings.Contains(text, "/theirs") || !strings.Contains(text, "/after") {
		t.Errorf("once it is handed back: %s", text)
	}
}
