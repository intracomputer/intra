package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func hubAt(t *testing.T, sets []catalogue, answer func(heard) (int, string)) (*standIn, string) {
	t.Helper()
	hub := newHub(sets, answer)
	t.Cleanup(hub.Close)
	folder := root(&address{hub.URL, "person-token"})
	t.Cleanup(func() { os.RemoveAll(folder) })
	return hub, folder
}

// The token is the address file's, sent as a bearer and printed nowhere.
func TestACallCarriesTheFilesTokenAndPrintsNone(t *testing.T) {
	hub, folder := hubAt(t, nil, func(h heard) (int, string) {
		return 200, `{"jsonrpc":"2.0","id":1,"error":{"code":-32003,"message":"state.get: not now"}}`
	})
	stdout, stderr, code := intra(folder, "", "state")
	if code != 1 || stdout != "" || stderr != "intra state: state.get: not now (-32003)\n" {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
	hub.answer = func(heard) (int, string) { return 403, "no" }
	stdout, stderr, code = intra(folder, "", "state")
	if code != 1 || !strings.Contains(stderr, "403") || strings.Contains(stdout+stderr, "person-token") {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
	for _, h := range hub.at("/rpc") {
		if h.Auth != "Bearer person-token" {
			t.Fatalf("the hub heard %+v", h)
		}
	}
}

// An answer is printed as the hub wrote it, only indented; a stream's events come first, a line each.
func TestAnswersAndEvents(t *testing.T) {
	_, folder := hubAt(t, nil, func(heard) (int, string) {
		return 200, `{"jsonrpc":"2.0","method":"event","params":{"call":1,"event":"changed","data":{"n":1}}}` + "\n" +
			`{"jsonrpc":"2.0","id":1,"result":{"big":12345678901234567890,"text":"a<b> \u00e9","none":{},"list":[1,2]}}` + "\n"
	})
	stdout, stderr, code := intra(folder, "", "browser", "list", "--watch")
	want := `{"event":"changed","data":{"n":1}}` + "\n{\n  \"big\": 12345678901234567890,\n  \"text\": \"a<b> \\u00e9\",\n  \"none\": {},\n  \"list\": [\n    1,\n    2\n  ]\n}\n"
	if code != 0 || stdout != want {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
}

func TestClosed(t *testing.T) {
	folder := root(nil)
	defer os.RemoveAll(folder)
	for _, args := range [][]string{{"state"}, {"pair", "devices"}, {"browser", "list"}} {
		if _, stderr, code := intra(folder, "", args...); code != 1 || !strings.Contains(stderr, "Intra is not open") {
			t.Errorf("%v: %d %q", args, code, stderr)
		}
	}
	if stdout, _, code := intra(folder, ""); code != 0 || !strings.Contains(stdout, "\n  theme ") {
		t.Errorf("the sets with Intra closed: %d %q", code, stdout)
	}
}

func TestHelpAndRefusals(t *testing.T) {
	folder := root(nil)
	defer os.RemoveAll(folder)
	for _, c := range []struct {
		args, says string
		code       int
	}{
		{"theme", "intra theme get", 0},
		{"providers threads.follow --help", "--threadId <string>", 0},
		{"browser open --help", "folder-open <folderId> --open|--close", 0},
		{"nope", `no set "nope"`, 2},
		{"theme nope", `theme has no route "nope"`, 2},
		{"providers threads.follow threadId", "unexpected argument threadId", 2},
		{"providers threads.follow --threadId", "--threadId needs a value", 2},
		{"providers threads.follow --json []", "--json", 2},
		{"browser goto --tab 1", "an address is needed", 1},
		{"browser space open", `unknown space verb "open"`, 1},
	} {
		stdout, stderr, code := intra(folder, "", strings.Fields(c.args)...)
		if code != c.code || !strings.Contains(stdout+stderr, c.says) {
			t.Errorf("intra %s: %d %q", c.args, code, stdout+stderr)
		}
	}
}

func TestBrowserVerbs(t *testing.T) {
	hub, folder := hubAt(t, nil, result(`{"text":"said"}`))
	for _, c := range []struct{ args, stdin, method, params string }{
		{"list --watch", "", "browser.tabs", `{"watch":true}`},
		{"snapshot 7 --json", "", "browser.snapshot", `{"tab":"7"}`},
		{"open https://a.b --newTab --beside 3", "", "browser.open", `{"url":"https://a.b","background":false,"newTab":true,"beside":"3"}`},
		{"open https://a.b --space s --isolated --keep-data", "", "browser.open", `{"url":"https://a.b","background":true,"space":"s","isolated":true,"keepData":true}`},
		{"space list", "", "browser.space-list", `{}`},
		{"space close s", "", "browser.space-close", `{"name":"s"}`},
		{"goto 7 https://a.b", "", "browser.navigate", `{"tab":"7","kind":"url","url":"https://a.b"}`},
		{"goto --tab 7 --back", "", "browser.navigate", `{"tab":"7","kind":"back"}`},
		{"run await page.text()", "", "browser.run", `{"script":"await page.text()"}`},
		{"run -", "await\npage", "browser.run", `{"script":"await\npage"}`},
		{"find --tab 7 word --prev", "", "browser.find", `{"tab":"7","text":"word","forward":false}`},
		{"find 7 --stop", "", "browser.find", `{"tab":"7","stop":true}`},
		{"ask https://a.b --title T --text -", "words\n", "browser.ask", `{"url":"https://a.b","title":"T","text":"words"}`},
		{"pin 7", "", "browser.pin", `{"tabs":["7"]}`},
		{"unpin --tab 7", "", "browser.unpin", `{"tabs":["7"]}`},
		{"folder-open f --close", "", "browser.folder-open", `{"folderId":"f","open":false}`},
		{"selection --tab 7", "", "browser.selection", `{"tab":"7"}`},
		{"close 7 8", "", "browser.close", `{"tabs":["7","8"]}`},
	} {
		before := len(hub.at("/rpc"))
		stdout, stderr, code := intra(folder, c.stdin, append([]string{"browser"}, strings.Fields(c.args)...)...)
		all := hub.at("/rpc")
		if code != 0 || len(all) != before+1 || !strings.Contains(stdout, "said") {
			t.Errorf("browser %s: %d %q %q", c.args, code, stdout, stderr)
			continue
		}
		var sent struct {
			Method string
			Params any
		}
		var want any
		_ = json.Unmarshal([]byte(all[before].Body), &sent)
		_ = json.Unmarshal([]byte(c.params), &want)
		if sent.Method != c.method || !reflect.DeepEqual(sent.Params, want) {
			t.Errorf("browser %s sent %s", c.args, all[before].Body)
		}
	}
	hub.answer = result(`{"text":"it broke","error":{"message":"x"}}`)
	if stdout, _, code := intra(folder, "", "browser", "run", "x"); code != 1 || stdout != "it broke\n" {
		t.Errorf("a script that failed: %d %q", code, stdout)
	}
}

// client speaks to a running `intra mcp`.
type client struct {
	t   *testing.T
	in  io.WriteCloser
	out *bufio.Reader
	end func()
}

func startMCP(t *testing.T, folder string, env ...string) *client {
	cmd := command(folder, "mcp")
	cmd.Env = append(cmd.Env, env...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	c := &client{t: t, in: in, out: bufio.NewReader(out)}
	c.end = func() {
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("intra mcp ended with %v", err)
		}
		stop.Stop()
	}
	return c
}

func (c *client) hear() string {
	c.t.Helper()
	line, err := c.out.ReadString('\n')
	if err != nil {
		c.t.Fatalf("intra mcp said nothing: %v", err)
	}
	return strings.TrimSpace(line)
}

func (c *client) ask(line string) string {
	c.t.Helper()
	_, _ = io.WriteString(c.in, line+"\n")
	return c.hear()
}

// Only an agent's token reaches the door. It is minted again when the hub forgot it, and taken back at the end.
func TestMCPSpeaksAsAnAgent(t *testing.T) {
	forgot := true
	hub, folder := hubAt(t, nil, func(h heard) (int, string) {
		if h.Path == "/mcp" && strings.Contains(h.Body, "tools/call") && forgot {
			forgot = false
			return 401, ""
		}
		return doorAnswers(h)
	})
	c := startMCP(t, folder)
	if said := c.ask(`{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"2025-03-26"}}`); !strings.Contains(said, `"protocolVersion":"2025-03-26"`) || !strings.Contains(said, "Read this.") || !strings.Contains(said, `"id":"a"`) {
		t.Errorf("initialize: %s", said)
	}
	if said := c.ask(`{"jsonrpc":"2.0","id":2,"method":"ping"}`); !strings.Contains(said, `"result":{}`) {
		t.Errorf("ping: %s", said)
	}
	if said := c.ask("nonsense"); !strings.Contains(said, "-32700") {
		t.Errorf("nonsense: %s", said)
	}
	if said := c.ask(`{"jsonrpc":"2.0","id":3,"method":"prompts/list"}`); !strings.Contains(said, "-32601") {
		t.Errorf("an unknown method: %s", said)
	}
	call := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"_meta":{"progressToken":1},"name":"notes_add","arguments":{"title":"a < b"}}}`
	if said := c.ask(call); !strings.Contains(said, `"id":4`) {
		t.Errorf("a tool call: %s", said)
	}
	c.end()
	door := hub.at("/mcp")
	for _, h := range door {
		if h.Auth != "Bearer agent-token" {
			t.Errorf("the door heard %+v", h)
		}
	}
	if last := door[len(door)-1]; last.Body != call {
		t.Errorf("the call became %s", last.Body)
	}
	tokens := hub.at("/mcp/token")
	if len(tokens) != 3 || tokens[0].Body != `{"agent":true}` || tokens[2].Method != "DELETE" || tokens[2].Body != `{"token":"agent-token"}` {
		t.Errorf("tokens: %+v", tokens)
	}
	for _, h := range tokens {
		if h.Auth != "Bearer person-token" {
			t.Errorf("minted by %q", h.Auth)
		}
	}
}

// What it asks for is what its starter says: a chat, the browser, or neither.
func TestMCPAsksForWhatItIsStartedFor(t *testing.T) {
	for env, want := range map[string]string{
		"INTRA_MCP_BROWSER=1": `{"browser":true}`, "INTRA_MCP_BROWSER=0": `{"agent":true}`, "INTRA_MCP_THREAD=t_1": `{"thread":"t_1"}`,
	} {
		hub, folder := hubAt(t, nil, doorAnswers)
		c := startMCP(t, folder, env)
		c.ask(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		c.end()
		if got := hub.at("/mcp/token"); len(got) == 0 || got[0].Body != want {
			t.Errorf("%s minted %+v", env, got)
		}
	}
}

// In a chat every command is the agent's: the person's token only mints an agent's, and nothing goes to the door the person's calls go to.
func TestInAChatTheCommandIsTheAgents(t *testing.T) {
	sets := []catalogue{{Set: "notes", Routes: []route{{Name: "notes.add", Agents: true, Permission: "allow"}, {Name: "notes.wipe", Permission: "allow"}}}}
	for env, want := range map[string]string{"INTRA_MCP_BROWSER=1": `{"browser":true}`, "INTRA_MCP_THREAD=t_1": `{"thread":"t_1"}`} {
		hub, folder := hubAt(t, sets, func(h heard) (int, string) {
			if h.Path == "/mcp" {
				return 200, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"kept\":1}"}]}}`
			}
			return doorAnswers(h)
		})
		say := func(args ...string) (string, string, int) {
			cmd := command(folder, args...)
			cmd.Env = append(cmd.Env, env)
			var out, bad strings.Builder
			cmd.Stdout, cmd.Stderr = &out, &bad
			_ = cmd.Run()
			return out.String(), bad.String(), cmd.ProcessState.ExitCode()
		}
		if out, bad, code := say("notes", "add", "--json", `{"title":"a"}`); code != 0 || !strings.Contains(out, `"kept": 1`) {
			t.Errorf("%s: %d %q %q", env, code, out, bad)
		}
		door := hub.at("/mcp")
		if len(door) == 0 || !strings.Contains(door[len(door)-1].Body, `"name":"notes_add"`) || door[len(door)-1].Auth != "Bearer agent-token" {
			t.Errorf("%s: the door heard %+v", env, door)
		}
		tokens := hub.at("/mcp/token")
		// It ends with its connection, so it is not handed back.
		if len(tokens) != 1 || tokens[0].Body != want || !strings.Contains(tokens[0].App, `"X-Intra-Token":["connection"]`) {
			t.Errorf("%s: tokens %+v", env, tokens)
		}
		if out, _, _ := say("notes", "--help"); !strings.Contains(out, "add") || strings.Contains(out, "wipe") {
			t.Errorf("%s: it is told of %q", env, out)
		}
		for _, args := range [][]string{{"state"}, {"pair", "devices"}, {"pair", "unpair", "device-1"}} {
			_, _, _ = say(args...)
		}
		if _, bad, code := say("pair", "devices"); code == 0 || !strings.Contains(bad, "the person's alone") {
			t.Errorf("%s: the phones: %q", env, bad)
		}
		for _, h := range hub.heard {
			if h.Auth == "Bearer person-token" && h.Path != "/mcp/token" {
				t.Errorf("%s: the person's token went to %s", env, h.Path)
			}
		}
	}
}

// With Intra closed it serves no tool and says why; when the hub appears it tells the client.
func TestMCPFollowsTheHub(t *testing.T) {
	folder := root(nil)
	defer os.RemoveAll(folder)
	c := startMCP(t, folder)
	if said := c.ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); !strings.Contains(said, `"instructions":""`) {
		t.Errorf("initialize: %s", said)
	}
	_, _ = io.WriteString(c.in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	if said := c.ask(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(said, `"tools":[]`) {
		t.Errorf("tools: %s", said)
	}
	if said := c.ask(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"x","arguments":{}}}`); !strings.Contains(said, "Intra is not open") || !strings.Contains(said, `"isError":true`) {
		t.Errorf("a call: %s", said)
	}
	hub := newHub(nil, func(h heard) (int, string) {
		if h.Path == "/mcp" {
			return 200, `{"jsonrpc":"2.0","id":0,"result":{"tools":[{"name":"x"}]}}`
		}
		return doorAnswers(h)
	})
	defer hub.Close()
	writeAddress(folder, address{hub.URL, "person-token"})
	if said := c.hear(); !strings.Contains(said, "notifications/tools/list_changed") {
		t.Errorf("the hub appeared: %s", said)
	}
	c.end()
}

// A token is only for a hub of this Mac.
func TestATokenStaysOnThisMac(t *testing.T) {
	for _, url := range []string{"https://127.0.0.1:1", "http://hub.invalid:80", "http://127.0.0.1:80@hub.invalid", "http://127.0.0.1", ""} {
		folder := root(&address{url, "person-token"})
		if _, stderr, code := intra(folder, "", "state"); code != 1 || !strings.Contains(stderr, "is not a hub address") || strings.Contains(stderr, "person-token") {
			t.Errorf("%q: %d %q", url, code, stderr)
		}
		os.RemoveAll(folder)
	}
}
