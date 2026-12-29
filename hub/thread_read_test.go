package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type threadReadItem struct {
	ID    string          `json:"id"`
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

type threadReadPage struct {
	Thread string           `json:"thread"`
	Items  []threadReadItem `json:"items"`
	Next   *string          `json:"next"`
}

// doorPost sends one JSON body to the hub and decodes its JSON-RPC answer.
func doorPost(t *testing.T, url, token, body string) map[string]json.RawMessage {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var answer map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	return answer
}

// agentToken mints an agent's token at the hub's door: it may call every route marked for agents.
func agentToken(t *testing.T, h *engineHub) string {
	t.Helper()
	minted := doorPost(t, h.run.URL+"/mcp/token", h.run.Person, `{"agent":true}`)
	var agent struct{ Token string }
	_ = json.Unmarshal(minted["token"], &agent.Token)
	if agent.Token == "" {
		t.Fatalf("no agent token: %v", minted)
	}
	return agent.Token
}

// mcpTool calls one tool through the MCP door and decodes its structured answer into out.
func mcpTool(t *testing.T, h *engineHub, token, name string, args map[string]any, out any) {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
	answer := doorPost(t, h.run.URL+"/mcp", token,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+string(params)+`}`)
	if raw := answer["error"]; len(raw) > 0 {
		t.Fatalf("%s: %s", name, raw)
	}
	var result struct {
		StructuredContent json.RawMessage `json:"structuredContent"`
	}
	if err := json.Unmarshal(answer["result"], &result); err != nil || len(result.StructuredContent) == 0 {
		t.Fatalf("%s: no structured answer: %s", name, answer["result"])
	}
	if err := json.Unmarshal(result.StructuredContent, out); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// A chat with a long command output, a changed file and a picture comes back item by item through
// the MCP door, in T3's own turn items: every item whole, paged, and fetchable by id.
func TestThreadReadReturnsEveryItemWholeAndPages(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	const screen = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	started := h.must("threads.start", fmt.Sprintf(`{"provider":"mock","cwd":%q,"text":"/output 5000","attachments":[{"name":"screen.png","type":"image/png","data":%q}]}`, t.TempDir(), screen))
	var start struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(started, &start); err != nil || start.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", started, err)
	}
	thread := start.Thread.ID
	followUntilIdle(t, h, thread)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"/edit a.rs"}`, thread))
	followUntilIdle(t, h, thread)
	token := agentToken(t, h)

	// Pages come newest first; walk back with each page's next until the thread's start.
	var items []threadReadItem
	before := ""
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("paging never reached the thread's start")
		}
		args := map[string]any{"thread": thread, "limit": 2}
		if before != "" {
			args["before"] = before
		}
		var page threadReadPage
		mcpTool(t, h, token, "threads_read", args, &page)
		if page.Thread != thread || len(page.Items) > 2 {
			t.Fatalf("page of %q with %d items, want %q with at most 2", page.Thread, len(page.Items), thread)
		}
		items = append(page.Items, items...)
		if page.Next == nil || *page.Next == "" {
			break
		}
		before = *page.Next
	}
	var kinds []string
	byKind := map[string]map[string]any{}
	at := map[string]string{}
	for _, item := range items {
		t.Logf("item %s %s %.400s", item.ID, item.Event, item.Data)
		var data map[string]any
		if err := json.Unmarshal(item.Data, &data); err != nil || item.ID == "" {
			t.Fatalf("%q: %v", item.ID, err)
		}
		if strings.Contains(string(item.Data), screen) {
			t.Fatalf("%s inlines image bytes", item.ID)
		}
		kind := fmt.Sprint(data["type"])
		kinds = append(kinds, kind)
		if byKind[kind] == nil {
			byKind[kind], at[kind] = data, item.ID
		}
	}
	if got := strings.Join(kinds, " "); got != "user_message command_execution user_message file_change assistant_message" {
		t.Fatalf("items: %s", got)
	}
	if carried, _ := json.Marshal(byKind["user_message"]["attachments"]); !strings.Contains(string(carried), `"name":"screen.png"`) || !strings.Contains(string(carried), `"mimeType":"image/png"`) {
		t.Fatalf("attachments = %s, want a reference to screen.png", carried)
	}
	output := fmt.Sprint(byKind["command_execution"]["output"])
	if !strings.HasPrefix(output, "1\n2\n") || !strings.HasSuffix(output, "\n5000\n") || strings.Count(output, "\n") != 5000 {
		t.Fatalf("the command's output was not whole: %d characters", len(output))
	}
	edit := byKind["file_change"]
	if edit["fileName"] != "a.rs" || edit["oldStr"] != "before\n" || edit["newStr"] != "after\n" {
		t.Fatalf("edit = %v", edit)
	}

	// By id: exactly the item asked for, with the same whole output.
	var one struct {
		Items []threadReadItem `json:"items"`
	}
	mcpTool(t, h, token, "threads_read", map[string]any{"thread": thread, "ids": []string{at["command_execution"]}}, &one)
	if len(one.Items) != 1 || one.Items[0].ID != at["command_execution"] || !strings.Contains(string(one.Items[0].Data), "4999\\n5000") {
		t.Fatalf("ids read = %v, want just the command", one.Items)
	}
}
