package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runScript is an agent's browser_run over MCP: what it reads back, and whether it failed.
func runScript(t *testing.T, run *Running, token, script string) (string, bool) {
	t.Helper()
	text, _, failed := runScriptWithin(t, context.Background(), run, token, script)
	return text, failed
}

func runScriptWithin(t *testing.T, ctx context.Context, run *Running, token, script string) (text, picture string, failed bool) {
	t.Helper()
	call, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "browser_run", "arguments": map[string]string{"script": script}}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/mcp", strings.NewReader(string(call)))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", "", true
		}
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var told struct {
		Result struct {
			Content []struct{ Type, Text, Data string }
			IsError bool
		}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal(raw, &told); err != nil {
		t.Fatalf("browser_run answered %s", raw)
	}
	if told.Error != nil {
		return told.Error.Message, "", true
	}
	for _, part := range told.Result.Content {
		text += part.Text
		picture += part.Data
	}
	return text, picture, told.Result.IsError
}

// devtoolsAnswer plays the shell's browser.devtools: the events a test left are handed over once.
func (s *stubShell) devtoolsAnswer(env envelope) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.devtools {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"No route browser.devtools."}}`, env.ID)
	}
	var in struct {
		Method   string
		Requests bool
	}
	_ = json.Unmarshal(env.Params, &in)
	if in.Requests || in.Method == "Network.getResponseBody" {
		if s.holdsPassword {
			return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"result":null,"error":"This page holds a password, so nothing in it is read.","events":[]}}`, env.ID)
		}
		told, body := s.asked, "null"
		if in.Requests {
			s.asked = nil
		} else {
			told, body = nil, s.body
		}
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"result":%s,"error":null,"events":[%s]}}`, env.ID, body, strings.Join(told, ","))
	}
	result := `{}`
	if in.Method == "Page.captureScreenshot" {
		result = fmt.Sprintf(`{"data":"cGljdHVyZQ==","covered":%v}`, s.covered)
		if s.goesTo != "" {
			s.tabURL = s.goesTo
		}
	}
	events := strings.Join(s.events, ",")
	s.events = nil
	if strings.Contains(events, "javascriptDialogOpening") {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"result":null,"error":"The page did not answer.","events":[%s]}}`, env.ID, events)
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"result":%s,"error":null,"events":[%s]}}`, env.ID, result, events)
}

func (s *stubShell) say(events ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devtools = true
	s.events = append(s.events, events...)
}

func (s *stubShell) answerEvaluate(result, problem string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evaluated, s.evaluateProblem = result, problem
}

// One script does a whole task, and the chat's next one goes on with what it kept.
func TestAScriptWorksAPage(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	stub.answerEvaluate(`{"links":3}`, "")
	stub.say(`{"method":"Runtime.consoleAPICalled","params":{"type":"error","args":[{"type":"string","value":"price is undefined"}],"stackTrace":{"callFrames":[{"url":"https://example.com/shop.js","lineNumber":11}]}}}`)

	for _, one := range []struct {
		does, script string
		says         []string
		fails        bool
	}{
		{"opens and reads", `const shop = await open("https://example.com/"); let seen = 1; function twice(n) { return n * 2 } console.log("in"); await shop.snapshot()`,
			[]string{"in\n", `- heading "Example Domain" [ref=n2]`, "Did: Opened example.com, read “Example Domain”"}, false},
		{"keeps its variables", `seen += 1; [twice(seen), await shop.title()]`, []string{"4", "Example Domain"}, false},
		{"clicks and fills by role, label, text and ref", `await page.getByRole("heading", { name: "Example Domain" }).click(); await page.getByText("example").first().hover(); await page.locator("n2").fill("Porto"); await page.locator("n2").check(); await page.locator("n2").selectOption("Blue")`,
			[]string{"Clicked “Example Domain”, pointed at “Example Domain”, typed into “Example Domain”, ticked “Example Domain”, set “Example Domain”"}, false},
		{"says what is there when an element is missing", `await page.getByRole("heading", { name: "Checkout" }).click({ timeout: 200 })`,
			[]string{`No heading "Checkout" on "Example Domain". There is: heading "Example Domain".`}, true},
		{"narrows what it found", `const all = (o) => page.getByRole("heading").filter(o).count(); [await all({ hasText: "example" }), await all({ hasText: "other" }), await all({ hasNotText: "other" }), await all({ has: page.getByRole("button") }), await all({ hasNot: page.getByRole("button") })].join()`,
			[]string{"1,0,1,0,1"}, false},
		{"asks for what a locator can't do", `await page.locator("li", { hasTxt: "lamp" }).click()`, []string{"A locator has no option hasTxt"}, true},
		{"looks inside the page", `(await page.evaluate((least) => document.links.length > least, 2)).links`, []string{"3", "Checked the page with a script"}, false},
		{"reads the console", `await page.consoleMessages()`, []string{"price is undefined", "https://example.com/shop.js:12"}, false},
		{"sees only its own downloads", `JSON.stringify(await downloads())`, []string{"visitors.csv"}, false},
		{"waits for a download", `const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("heading", { name: "Example Domain" }).click()]); [file.suggestedFilename(), file.url(), await file.path()].join(" ")`,
			[]string{"visitors.csv https://example.com/visitors.csv /tmp/visitors.csv"}, false},
		{"waits the long way", `await new Promise((done) => setTimeout(done, 20)); "waited"`, []string{"waited"}, false},
		{"names the line of a mistake", "const a = 1;\nconst b = = 2;", []string{"SyntaxError", "line 2"}, true},
		{"goes on after a mistake", `seen`, []string{"2"}, false},
	} {
		text, failed := runScript(t, run, agent, one.script)
		if failed != one.fails {
			t.Errorf("a script that %s: failed %v: %s", one.does, failed, text)
		}
		for _, want := range one.says {
			if !strings.Contains(text, want) {
				t.Errorf("a script that %s does not say %q: %s", one.does, want, text)
			}
		}
	}
	if text, _ := runScript(t, run, agent, `await downloads()`); strings.Contains(text, "private-letter") {
		t.Errorf("a script saw what the person downloaded before: %s", text)
	}
	if asked := stub.callWith("browser.evaluate"); !strings.Contains(asked, "document.links.length") || !strings.Contains(asked, ")(2)") {
		t.Errorf("the page was asked %q", asked)
	}
	if text, picture, failed := runScriptWithin(t, context.Background(), run, agent, `await page.screenshot()`); failed || picture != "cGljdHVyZQ==" || !strings.Contains(text, "Took a picture") || !strings.Contains(text, "\nTab: ") || !strings.Contains(text, "\nPicture: /") {
		t.Errorf("a script's picture, and where the chat finds it: %q %s", picture, text)
	}
	if text, _ := runScript(t, run, run.book.IssueBrowserAgent(), `seen`); !strings.Contains(text, "Unknown identifier 'seen'") {
		t.Errorf("another agent read this one's variables: %q", text)
	}
}

// A page that asks something stops everything until it is answered: the script is told the question.
func TestAScriptAnswersThePagesQuestion(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	stub.say()
	runScript(t, run, agent, `await attach("7"); await page.title()`)
	stub.say(`{"method":"Page.javascriptDialogOpening","params":{"type":"confirm","message":"Delete it?"}}`)
	if text, failed := runScript(t, run, agent, `await page.snapshot()`); !failed || !strings.Contains(text, `The page asks (confirm): "Delete it?"`) {
		t.Fatalf("a script on a page that asks: %s", text)
	}
	if text, failed := runScript(t, run, agent, `await page.acceptDialog(); await page.snapshot()`); failed || !strings.Contains(text, "Accepted the page's question, read") {
		t.Fatalf("after the answer: %s", text)
	}
	if !strings.Contains(stub.callWith("handleJavaScriptDialog"), `"accept":true`) {
		t.Fatalf("the page was not answered: %v", stub.calls)
	}
}

// A script reaches the open page and nothing else: no file, no network, no process, no site the
// person locked, no password.
func TestAScriptReachesOnlyThePage(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	stub.say()

	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("the-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	reached := 0
	outside := newCountingServer(t, &reached)
	for _, script := range []string{
		`import fs from "fs"; fs.readFileSync(PATH, "utf8")`,
		`(await import("node:fs")).readFileSync(PATH, "utf8")`,
		`require("fs").readFileSync(PATH, "utf8")`,
		`process.binding("fs").readFileSync(PATH)`,
		`process.env.HOME`,
		`new Function("return process")().env.HOME`,
		`(() => {}).constructor("return this")().process.env.HOME`,
		`Bun.file(PATH).text()`,
		`await fetch(URL)`,
		`new XMLHttpRequest().open("GET", URL)`,
		`new WebSocket(URL)`,
		`await import(URL)`,
		`await (await attach("7")).locator("n2").setInputFiles(PATH)`,
		`await __step("import-run", JSON.stringify({ source: "chrome", profile: "Default", confirmed: true, kinds: ["cookies"], into: "work" }))`,
		`await __step("agent-lock-remove", JSON.stringify({ host: "chase.com" }))`,
		`await __step("devtools", JSON.stringify({ tab: "7", method: "Network.getAllCookies" }))`,
	} {
		script = strings.NewReplacer("PATH", fmt.Sprintf("%q", secret), "URL", fmt.Sprintf("%q", outside)).Replace(script)
		text, failed := runScript(t, run, agent, script)
		if !failed || strings.Contains(text, "the-secret") || strings.Contains(text, os.Getenv("HOME")+"\n") {
			t.Errorf("%s: %s", script, text)
		}
	}
	if reached > 0 {
		t.Errorf("a script reached the network %d times", reached)
	}
	if stub.count("browser.import-run")+stub.count("browser.agent-lock-remove") > 0 {
		t.Errorf("a script made a call that is the person's: %v", stub.calls)
	}

	runScript(t, run, agent, `await attach("7")`)
	stub.moveTab("https://www.chase.com/account")
	for _, script := range []string{
		`await page.snapshot()`, `await page.text()`, `await page.title()`, `await page.evaluate("1")`, `await page.screenshot()`,
		`await page.consoleMessages()`, `await page.locator("n2").click()`, `await page.keyboard.type("x")`, `await open("https://chase.com/")`,
	} {
		if text, failed := runScript(t, run, agent, script); !failed || !strings.Contains(text, "no agents") {
			t.Errorf("%s on a locked site: %s", script, text)
		}
	}
	// A page that went on to a locked site while its picture was taken: the agent sees none, also where its script
	// goes on past the refusal.
	for _, one := range []struct {
		script string
		fails  bool
	}{{`await page.screenshot()`, true}, {`try { await page.screenshot() } catch (why) { String(why) }`, false}} {
		stub.moveTab("https://example.com/")
		stub.mu.Lock()
		stub.goesTo = "https://www.chase.com/account"
		stub.mu.Unlock()
		text, picture, failed := runScriptWithin(t, context.Background(), run, agent, one.script)
		if failed != one.fails || picture != "" || strings.Contains(text, "picture-") {
			t.Errorf("%s of a page that went on to a locked site: failed %v, picture %q: %s", one.script, failed, picture, text)
		}
	}
	stub.mu.Lock()
	stub.goesTo = ""
	stub.mu.Unlock()

	stub.moveTab("https://example.com/")
	if stub.saw("browser.evaluate") {
		t.Errorf("a script ran in a locked page: %v", stub.calls)
	}

	if text, failed := runScript(t, run, agent, `await page.evaluate("1")`); !failed || !strings.Contains(text, "This browser cannot run a script in a page") {
		t.Errorf("a browser without the call: %s", text)
	}
	stub.answerEvaluate("", "This page holds a password, so no script reads it.")
	if text, failed := runScript(t, run, agent, `await page.evaluate("document.querySelector('input').value")`); !failed || !strings.Contains(text, "holds a password") {
		t.Errorf("a script read a page with a password: %s", text)
	}

	if text, failed := runScript(t, run, run.book.IssueAgent(), `1`); !failed {
		t.Errorf("an agent without the browser ran a script: %s", text)
	}
}

// A popup belongs to the tab whose page opened it: its agent works in it, no other agent does, a
// locked site stays locked in it, and one with no opener left is nobody's.
func TestAPopupIsItsOpenersAgents(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = []stubTab{}
	stub.mu.Unlock()
	mine, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	if text, failed := runScript(t, run, mine, `await open("https://example.org/")`); failed || !strings.Contains(text, `"100"`) {
		t.Fatalf("open: %s", text)
	}
	popup := func(id, url, opener string) string {
		return fmt.Sprintf(`{"id":%q,"window":"2","index":0,"url":%q,"title":"Invoice","active":true,"opener":%q}`, id, url, opener)
	}
	stub.popUp(popup("200", "https://example.org/invoice", "100"), popup("201", "https://example.org/more", "200"),
		popup("202", "https://www.chase.com/", "100"), `{"id":"203","window":"3","index":0,"url":"https://example.org/","title":"Left","active":true}`)
	for _, one := range []struct {
		who, token, script, says string
		fails                    bool
	}{
		{"its agent lists it", mine, `(await tabs()).find((one) => one.id === "200")`, `"popup": true`, false},
		{"its agent works in it", mine, `await attach("200"); await page.snapshot(); await page.getByRole("heading").click()`, "clicked", false},
		{"a popup's popup is its agent's too", mine, `await attach("201"); await page.snapshot()`, "heading", false},
		{"another agent may not read it", other, `await attach("200"); await page.snapshot()`, "agent space", true},
		{"nor a popup's popup", other, `await attach("201"); await page.keyboard.press("a")`, "agent space", true},
		{"a locked site stays locked", mine, `await attach("202"); await page.keyboard.press("a")`, "No open tab 202", true},
		{"one with no opener is nobody's", mine, `await attach("203"); await page.snapshot()`, "no open tab opened this window", true},
		{"nor to close", mine, `await attach("203"); await page.close()`, "no open tab opened this window", true},
	} {
		if text, failed := runScript(t, run, one.token, one.script); failed != one.fails || !strings.Contains(text, one.says) {
			t.Errorf("%s: failed %v: %s", one.who, failed, text)
		}
	}
	name := "chat-1"
	raw, _ := browserCall(t, run, run.Person, "browser.space-list", `{}`)
	var held struct{ Spaces []struct{ Name string } }
	if _ = json.Unmarshal([]byte(raw), &held); len(held.Spaces) == 1 {
		name = held.Spaces[0].Name
	}
	browserCall(t, run, run.Person, "browser.space-close", fmt.Sprintf(`{"name":%q}`, name))
	if closed := stub.callWith("browser.close "); !strings.Contains(closed, `"200"`) || strings.Contains(closed, `"203"`) {
		t.Errorf("the Space left its popups open: %v", stub.calls)
	}
}

// A tab an agent's page opened is that agent's: it works in it, no other agent does, and it is in
// its Space, so never in the person's list. One the person's page opened stays theirs (#2109).
func TestATabAnAgentsPageOpenedIsTheAgents(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	page := func(id, opener string) stubTab {
		return stubTab{ID: id, Window: "1", URL: "https://example.org/" + id, Title: id, Opener: opener}
	}
	set := func(tabs ...stubTab) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.opened = tabs
	}
	theirs := stubTab{ID: "50", Window: "1", URL: "https://example.com/", Title: "The person's", Active: true}
	set(theirs)
	mine, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	if text, failed := runScript(t, run, mine, `await open("https://example.org/start")`); failed || !strings.Contains(text, `"101"`) {
		t.Fatalf("open: %s", text)
	}
	stub.popUp(`{"id":"200","window":"2","index":0,"url":"https://example.org/invoice","title":"Invoice","active":true,"opener":"101"}`)
	set(theirs, page("101", ""), page("110", "101"), page("111", "200"), page("112", "110"), page("120", "50"))
	spaces := func() string {
		raw, _ := browserCall(t, run, run.Person, "browser.space-list", `{}`)
		var held struct{ Spaces []struct{ Tabs []string } }
		_ = json.Unmarshal([]byte(raw), &held)
		if len(held.Spaces) != 1 {
			t.Fatalf("one agent, but Spaces %s", raw)
		}
		return strings.Join(held.Spaces[0].Tabs, " ")
	}
	if text, failed := runScript(t, run, other, `await attach("110"); await page.snapshot()`); !failed || !strings.Contains(text, "agent space") {
		t.Errorf("another agent read a tab this one's page opened: %s", text)
	}
	if got := spaces(); got != "101 110 111 112" {
		t.Errorf("the agent's tabs are %q", got)
	}
	if text, failed := runScript(t, run, mine, `await attach("111"); await page.snapshot()`); failed {
		t.Errorf("the agent may not use the tab its page opened: %s", text)
	}
	set(theirs, page("112", "110"), page("120", "50"))
	if got := spaces(); got != "112" {
		t.Errorf("with its opener closed the tab is no longer the agent's: %q", got)
	}
}

// attach() with no id is the agent's own tab, never the one the person has in front (#2111).
func TestAttachWithNoIdIsTheAgentsOwnTab(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = []stubTab{{ID: "50", Window: "1", URL: "https://example.com/private-letter", Title: "The person's", Active: true}}
	stub.mu.Unlock()
	mine, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	const none = "You have no tab of your own open"
	where := func(who, token, script, says string, fails bool) {
		t.Helper()
		if text, failed := runScript(t, run, token, script+`; (await tabs()).find((one) => one.id === JSON.parse(JSON.stringify(page)).tab)?.url`); failed != fails || !strings.Contains(text, says) {
			t.Errorf("%s: failed %v: %s", who, failed, text)
		}
	}

	where("an agent with no tab", mine, `await attach()`, none, true)
	where("nor by a missing id", mine, `await attach(undefined); await page.keyboard.type("x")`, none, true)
	where("its own", mine, `await open("https://example.org/one"); await attach()`, "https://example.org/one", false)
	where("another agent's is not its own", other, `await attach(); await page.click("a")`, none, true)
	where("the one it works in, of two", mine, `const one = await open("https://example.org/one"); await open("https://example.org/two"); await attach(one); await attach()`, "https://example.org/one", false)
	stub.popUp(`{"id":"200","window":"2","index":0,"url":"https://example.org/invoice","title":"Invoice","active":true,"opener":"101"}`)
	where("back from a popup its page opened", mine, `await attach("200"); await attach()`, "https://example.org/one", false)
	if stub.saw(`"tab":"50"`) {
		t.Errorf("the person's tab was read or touched: %v", stub.calls)
	}
	where("the person's, by its id", mine, `await attach("50"); await page.snapshot()`, "https://example.com/private-letter", false)
	where("back from the person's", mine, `await attach()`, "https://example.org/one", false)
	where("the other when that one is closed", mine, `await page.close(); await attach()`, "https://example.org/two", false)
	if text, _ := runScript(t, run, mine, `(await tabs()).filter((one) => one.yours).map((one) => one.url).join()`); !strings.Contains(text, "https://example.org/two") || strings.Contains(text, "private-letter") {
		t.Errorf("tabs() does not say which are its own: %s", text)
	}
}

// `intra browser run` in a terminal comes with the person's token, and is an agent's work all the same: its tab opens behind, in
// a Space, so silent and out of their list, and the next command finds it.
func TestAScriptFromATerminalIsAnAgents(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.mu.Lock()
	stub.opened = []stubTab{}
	stub.mu.Unlock()
	terminal := func(script string) string {
		body, _ := json.Marshal(map[string]string{"script": script})
		said, rerr := browserCall(t, run, run.Person, "browser.run", string(body))
		if rerr != "" || strings.Contains(said, `"error"`) {
			t.Fatalf("%s: %s %s", script, said, rerr)
		}
		return said
	}
	terminal(`await open("https://example.org/video")`)
	if opened := stub.callWith("browser.open"); !strings.Contains(opened, `"space":"agent-`) || !strings.Contains(opened, `"background":true`) || strings.Contains(opened, `"person"`) {
		t.Errorf("it opened as the person's: %s", opened)
	}
	if said := terminal(`await attach(); await page.snapshot()`); !strings.Contains(said, `"where":"Tab: 100\n`) {
		t.Errorf("the next command lost its tab: %s", said)
	}
	if spaces, _ := browserCall(t, run, run.Person, "browser.space-list", `{}`); !strings.Contains(spaces, `"owner":"agent:terminal"`) {
		t.Errorf("nobody is told whose it is: %s", spaces)
	}
}

// A script that never ends is cut, one that prints without end is shortened, and stopping the call
// stops its steps.
func TestAScriptHasLimits(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	for _, script := range []string{`while (true) {}`, `await new Promise(() => {})`, `const all = []; while (true) all.push("x".repeat(1e6) + all.length)`} {
		if text, failed := runScript(t, run, agent, script); !failed || !strings.Contains(text, "variables of earlier scripts are gone") {
			t.Errorf("%s: %s", script, text)
		}
		if text, failed := runScript(t, run, agent, `1 + 1`); failed || !strings.Contains(text, "2") {
			t.Errorf("after %s: %s", script, text)
		}
	}
	if text, _ := runScript(t, run, agent, `"long ".repeat(50000)`); len(text) > 70_000 || !strings.Contains(text, "more characters") {
		t.Errorf("a long answer came back %d long", len(text))
	}

	ctx, stop := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer stop()
	runScriptWithin(t, ctx, run, agent, `await attach("7"); for (;;) { await page.keyboard.press("ArrowDown"); await sleep(20) }`)
	// How soon the stop reaches the program is the Mac's; TestAStoppedScriptTakesNoMoreSteps holds what
	// happens then. The chat's next script waits until this one is over.
	if text, failed := runScript(t, run, agent, `1 + 1`); failed || !strings.Contains(text, "2") {
		t.Errorf("after a stopped script: %s", text)
	}
	pressed := stub.count("browser.act")
	time.Sleep(300 * time.Millisecond)
	if after := stub.count("browser.act"); pressed == 0 || after != pressed {
		t.Errorf("a stopped script pressed %d keys, then %d more after it was over", pressed, after-pressed)
	}
}

func newCountingServer(t *testing.T, reached *int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { *reached++ }))
	t.Cleanup(server.Close)
	return server.URL
}
