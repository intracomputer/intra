package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type stubDownload struct {
	Id          string `json:"id"`
	Name        string `json:"name"`
	Url         string `json:"url"`
	Path        string `json:"path"`
	State       string `json:"state"`
	StartedAtMs int64  `json:"startedAtMs"`
	// What it came by, told only to a call that asks: its own address where a test says nothing.
	By []string `json:"-"`
}

func (s *stubShell) serveDownloads(w http.ResponseWriter, env envelope) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loads == nil || !strings.HasPrefix(env.Method, "browser.download") {
		return false
	}
	var in struct {
		Id     string
		CameBy bool
	}
	_ = json.Unmarshal(env.Params, &in)
	type told struct {
		stubDownload
		CameBy []string `json:"cameBy,omitempty"`
	}
	rows := []told{}
	for _, one := range s.loads {
		row := told{stubDownload: one}
		if row.By == nil {
			row.By = []string{one.Url}
		}
		if in.CameBy {
			row.CameBy = row.By
		}
		rows = append(rows, row)
	}
	var result any = map[string]any{"downloads": rows}
	if env.Method != "browser.downloads" {
		from, to := "", ""
		switch env.Method {
		case "browser.download-pause":
			from, to = "progressing", "paused"
		case "browser.download-resume":
			from, to = "paused", "progressing"
		case "browser.download-cancel":
			from, to = "progressing", "cancelled"
		case "browser.download-retry":
			from, to = "cancelled", "progressing"
		case "browser.download-reveal":
			from, to = "completed", "completed"
		}
		at := slices.IndexFunc(s.loads, func(one stubDownload) bool { return one.Id == in.Id && one.State == from })
		if at >= 0 {
			s.loads[at].State = to
		}
		result = map[string]bool{"done": at >= 0}
	}
	raw, _ := json.Marshal(result)
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, env.ID, raw)
	return true
}

func (s *stubShell) visits() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.visited = []stubPage{
		{Url: "https://food.example/tart", Title: "Lemon tart", VisitedAtMs: 4000, Visits: 2},
		{Url: "https://www.chase.com/home", Title: "My bank", VisitedAtMs: 3000, Visits: 9},
		{Url: "https://food.example/rye", Title: "Rye bread", VisitedAtMs: 2000, Visits: 1},
		{Url: "https://sea.example/", Title: "Tides", VisitedAtMs: 1000, Visits: 1},
	}
}

// Nothing of the history is told before the person's yes, which holds for that chat and no other.
func TestAScriptReadsHistoryOnlyAfterThePersonsYes(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.visits()
	one, other := run.book.IssueThreadAgent("chat-1"), run.book.IssueThreadAgent("chat-2")
	const search = `(await browser.history.search("food")).map((p) => p.title).join()`

	done := asking(t, run, one, search)
	if step := answerAsk(t, run, "chat:chat-1", "takeOver"); !strings.Contains(step, "see your history and downloads") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || strings.Contains(text, "tart") || stub.saw("history-query") {
		t.Errorf("after a no: %s", text)
	}
	done = asking(t, run, one, search)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Lemon tart,Rye bread") || !strings.Contains(text, "Looked at your browsing history") {
		t.Errorf("after a yes: %s", text)
	}
	if text, failed := runScript(t, run, one, `(await browser.history.search("", { before: 4000, limit: 1 })).map((p) => p.title).join()`); failed || !strings.Contains(text, "Rye bread") {
		t.Errorf("the second look in the chat: %s", text)
	}
	done = asking(t, run, other, search)
	answerAsk(t, run, "chat:chat-2", "takeOver")
	if text := <-done; !strings.Contains(text, "the person said no") {
		t.Errorf("another chat: %s", text)
	}
}

// A page of a locked site is not told of, and not deleted; nor is anything said of whether it is there.
func TestAScriptNeverSeesALockedPageInHistory(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.visits()
	agent := run.book.IssueThreadAgent("chat-1")
	done := asking(t, run, agent, `JSON.stringify([await browser.history.search(), await browser.history.search("bank"), JSON.parse(__step("history-search", "{}"))])`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Tides") || strings.Contains(text, "bank") || strings.Contains(text, "chase") {
		t.Errorf("the history: %s", text)
	}
	if text, failed := runScript(t, run, agent, `await browser.history.remove("https://www.chase.com/home")`); !failed || !strings.Contains(text, "no page") || stub.saw("history-delete") {
		t.Errorf("a locked page is deleted: %s", text)
	}
	if text, failed := runScript(t, run, agent, `__step("history-forget", `+"`"+`{"range":"all"}`+"`"+`)`); !failed && !strings.Contains(text, "no step") {
		t.Errorf("a script clears it all: %s", text)
	}
}

func TestAScriptDeletesHistoryOnlyWhenThePersonSaysSo(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.visits()
	agent := run.book.IssueThreadAgent("chat-1")
	const who, two = "chat:chat-1", `await browser.history.remove(["https://food.example/tart", "https://sea.example/"])`
	done := asking(t, run, agent, two)
	answerAsk(t, run, who, "approve") // The look, asked once.
	if step := answerAsk(t, run, who, "takeOver"); !strings.Contains(step, "delete 2 pages from your history for good: “Lemon tart”, “Tides”") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || stub.saw("history-delete") {
		t.Errorf("a refused deletion: %s", text)
	}
	done = asking(t, run, agent, two)
	answerAsk(t, run, who, "approve")
	if text := <-done; !strings.Contains(text, "Deleted 2 pages from your history") || stub.count("history-delete") != 1 {
		t.Errorf("an approved deletion: %s", text)
	}
}

func TestAScriptWorksThePersonsDownloads(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	stub.loads = []stubDownload{
		{Id: "a", Name: "tart.pdf", Url: "https://food.example/tart.pdf", Path: "/tmp/tart.pdf", State: "completed", StartedAtMs: 1000},
		{Id: "b", Name: "statement.pdf", Url: "https://chase.com/statement.pdf", Path: "/tmp/statement.pdf", State: "progressing", StartedAtMs: 2000},
		{Id: "c", Name: "song.wav", Url: "https://music.example/song.wav", Path: "/tmp/song.wav", State: "progressing", StartedAtMs: 3000},
	}
	agent := run.book.IssueThreadAgent("chat-1")
	// Before the yes: none is told of, by the list or by an id, there or not.
	for _, call := range []string{`list()`, `show("a")`, `show("b")`, `cancel("nothing")`} {
		done := asking(t, run, agent, `JSON.stringify(await browser.downloads.`+call+`)`)
		if step := answerAsk(t, run, "chat:chat-1", "takeOver"); !strings.Contains(step, "see your history and downloads") {
			t.Errorf("%s asks %s", call, step)
		}
		if text := <-done; !strings.Contains(text, "the person said no") || strings.Contains(text, "tart") || stub.saw("browser.download-") {
			t.Errorf("%s after a no: %s", call, text)
		}
	}
	// What came since the chat began is its own.
	stub.mu.Lock()
	stub.loads = append(stub.loads, stubDownload{Id: "mine", Name: "visitors.csv", Url: "https://example.com/visitors.csv", State: "completed", StartedAtMs: time.Now().Add(time.Hour).UnixMilli()})
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, `const all = await downloads(); await browser.downloads.show(all[0]); all.length`); failed || !strings.Contains(text, "showed “visitors.csv” in Finder") {
		t.Errorf("the chat's own: %s", text)
	}
	// A locked site's, a file of this Mac and one that names no site are not, whenever they came; what a page of the web made is.
	later := time.Now().Add(time.Hour).UnixMilli()
	stub.mu.Lock()
	stub.loads = append(stub.loads,
		stubDownload{Id: "bank", Name: "new-statement.pdf", Url: "https://chase.com/new-statement.pdf", State: "completed", StartedAtMs: later},
		stubDownload{Id: "file", Name: "notes.html", Url: "file:///Users/someone/notes.html", State: "completed", StartedAtMs: later},
		stubDownload{Id: "inner", Name: "policy.txt", Url: "chrome://policy/policy.txt", State: "completed", StartedAtMs: later},
		stubDownload{Id: "bank blob", Name: "made-there.pdf", Url: "blob:https://chase.com/1", State: "completed", StartedAtMs: later},
		stubDownload{Id: "data", Name: "table.csv", Url: "data:text/csv,a", State: "completed", StartedAtMs: later},
		stubDownload{Id: "blob", Name: "drawn.png", Url: "blob:https://example.com/1", State: "completed", StartedAtMs: later})
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, `(await downloads()).map((one) => one.name).join()`); failed || !strings.Contains(text, "visitors.csv,drawn.png") {
		t.Errorf("the chat's own, with others beside it: %s", text)
	}
	// A file of the web that came by a page no agent may see, or by one nobody knows, is not either; nor is a script told what it came by.
	stub.mu.Lock()
	stub.loads = append(stub.loads[:len(stub.loads)-1],
		stubDownload{Id: "sent", Name: "sent-elsewhere.pdf", Url: "https://files.example/1.pdf", State: "completed", StartedAtMs: later, By: []string{"https://chase.com/", "https://files.example/1.pdf"}},
		stubDownload{Id: "passed", Name: "passed-on.pdf", Url: "https://files.example/2.pdf", State: "completed", StartedAtMs: later, By: []string{"https://example.com/", "https://chase.com/2", "https://files.example/2.pdf"}},
		stubDownload{Id: "from file", Name: "from-a-file.csv", Url: "https://files.example/3.csv", State: "completed", StartedAtMs: later, By: []string{"file:///Users/someone/notes.html", "https://files.example/3.csv"}},
		stubDownload{Id: "unknown", Name: "unknown.csv", Url: "https://files.example/4.csv", State: "completed", StartedAtMs: later, By: []string{}},
		stubDownload{Id: "blob", Name: "drawn.png", Url: "blob:https://example.com/1", State: "completed", StartedAtMs: later, By: []string{"https://example.com/table", "blob:https://example.com/1"}})
	stub.mu.Unlock()
	if text, failed := runScript(t, run, agent, `const all = await downloads(); all.map((one) => one.name).join() + " " + all.some((one) => "cameBy" in one)`); failed || !strings.Contains(text, "visitors.csv,drawn.png false") {
		t.Errorf("the chat's own, by the pages they came by: %s", text)
	}
	if rows, rerr := browserCall(t, run, run.Person, "browser.downloads", `{"cameBy":true}`); rerr != "" || strings.Contains(rows, "cameBy") || !strings.Contains(rows, "sent-elsewhere") {
		t.Errorf("the person's own list: %s %s", rows, rerr)
	}
	stub.mu.Lock()
	stub.loads = stub.loads[:3]
	stub.mu.Unlock()
	// One yes is for both.
	done := asking(t, run, agent, `await browser.history.search()`)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Looked at your browsing history") {
		t.Fatal(text)
	}
	for _, one := range []struct{ script, says, did string }{
		{`(await browser.downloads.list()).map((d) => d.name + " " + d.state).join()`, "tart.pdf completed,song.wav progressing", "Looked at your downloads"},
		{`await browser.downloads.show("a")`, "", "Showed “tart.pdf” in Finder"},
		{`await browser.downloads.pause("c")`, "", "Paused the download “song.wav”"},
		{`await browser.downloads.resume("c")`, "", "Went on with the download “song.wav”"},
		{`await browser.downloads.retry("c")`, "", "Started the download “song.wav” again"},
	} {
		if strings.Contains(one.script, "retry") {
			cancelAsked(t, run, stub, agent)
		}
		if text, failed := runScript(t, run, agent, one.script); failed || !strings.Contains(text, one.says) || !strings.Contains(text, one.did) {
			t.Errorf("%s: %s", one.script, text)
		}
	}
	// An agent's retry is the package's call to the browser, never the person's press, so Chrome's own limit still counts it.
	if by := callerOf(t, stub, "browser.download-retry"); by != (Caller{Kind: CallerPlugin, ID: "browser"}) {
		t.Errorf("an agent's retry reaches the browser as %+v", by)
	}
	// A locked site's file is in no list and by no id.
	calls := stub.count("browser.download-")
	for _, does := range []string{"show", "pause", "resume", "cancel", "retry"} {
		if text, failed := runScript(t, run, agent, fmt.Sprintf(`await browser.downloads.%s("b")`, does)); !failed || !strings.Contains(text, "no download") {
			t.Errorf("%s on a locked site's: %s", does, text)
		}
	}
	if text, _ := runScript(t, run, agent, `JSON.stringify(await browser.downloads.list())`); strings.Contains(text, "statement") || stub.count("browser.download-") != calls {
		t.Errorf("a locked site's download: %s", text)
	}
	// A pause is taken back.
	if text, failed := runScript(t, run, agent, `await browser.downloads.pause("c")`); failed {
		t.Fatal(text)
	}
	if rerr := undo(t, run, "chat:chat-1"); rerr != "" || stub.loads[2].State != "progressing" {
		t.Errorf("after the undo: %q, %s", rerr, stub.loads[2].State)
	}
}

// cancelAsked cancels the running song: a no leaves it running, a yes ends it.
func cancelAsked(t *testing.T, run *Running, stub *stubShell, agent string) {
	t.Helper()
	const cancel = `await browser.downloads.cancel("c")`
	done := asking(t, run, agent, cancel)
	if step := answerAsk(t, run, "chat:chat-1", "takeOver"); !strings.Contains(step, "cancel the download “song.wav”") {
		t.Errorf("the person reads %s", step)
	}
	if text := <-done; !strings.Contains(text, "the person said no") || stub.saw("browser.download-cancel") {
		t.Errorf("a refused cancel: %s", text)
	}
	done = asking(t, run, agent, cancel)
	answerAsk(t, run, "chat:chat-1", "approve")
	if text := <-done; !strings.Contains(text, "Cancelled the download “song.wav”") {
		t.Errorf("an approved cancel: %s", text)
	}
}

// The person may have started it while the chat ran, so a cancel asks for that too; and what they did while asked is judged.
func TestADownloadIsLookedUpAgainAfterTheQuestion(t *testing.T) {
	t.Parallel()
	for _, call := range []string{"cancel", "pause"} {
		t.Run(call, func(t *testing.T) {
			t.Parallel()
			run, stub := startBrowserPackageStub(t)
			began := int64(1000)
			if call == "cancel" {
				began = time.Now().Add(time.Hour).UnixMilli()
			}
			stub.loads = []stubDownload{{Id: "c", Name: "song.wav", Url: "https://music.example/song.wav", State: "progressing", StartedAtMs: began}}
			done := asking(t, run, run.book.IssueThreadAgent("chat-1"), `await browser.downloads.`+call+`("c")`)
			// The question is there before the site is locked.
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if said, _ := browserCall(t, run, run.Person, "browser.agent-activity", `{}`); strings.Contains(said, "gate") {
					break
				}
			}
			if _, rerr := browserCall(t, run, run.Person, "browser.agent-lock-add", `{"host":"music.example"}`); rerr != "" {
				t.Fatal(rerr)
			}
			answerAsk(t, run, "chat:chat-1", "approve")
			if text := <-done; !strings.Contains(text, "no download") || stub.saw("browser.download-") {
				t.Errorf("a site locked during the question: %s", text)
			}
		})
	}
}
