package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Hub stories are the seam tests of the hub (docs/SPEC-HOUSE-MODEL.md, #226): given data
// seeded through the hub's data routes, when real RPC calls over HTTP, then answers and
// stored state read back through the routes. One in-memory hub serves one file's stories.
//
// They run on plug-ins that ship: the real Browser program answers the browser routes.

type storySeed struct {
	plugin string
	key    string
	value  any
}

type storyRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type syncLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *syncLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *syncLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type storyHub struct {
	run    *Running
	repo   string
	log    *syncLog
	tokens map[string]string
}

func newStoryHub(t *testing.T) *storyHub {
	t.Helper()
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	plugins := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, src := range map[string]string{
		"browser": filepath.Join(repo, "plugins/browser"),
		"files":   filepath.Join(repo, "plugins/files"),
	} {
		if err := os.Symlink(src, filepath.Join(plugins, id)); err != nil {
			t.Fatal(err)
		}
	}
	writePlugin := func(id string, manifest map[string]any) {
		t.Helper()
		dir := filepath.Join(plugins, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The code plug-in below uses the providers route set.
	standInAgents(t, filepath.Join(plugins, "providers"))
	// A plug-in granted threads.write, one with no permissions, and one refused for
	// reaching the browser's routes without browser.read. Its code set is the repo's own
	// routes.json, so the Browser plug-in's uses (code.prefill) are met without a
	// second copy of them; the program behind it is never started.
	writePlugin("code", map[string]any{
		"name": "Code", "version": "0.1.0",
		"provides":    []string{"code@0"},
		"uses":        map[string]any{"routes": []string{"providers@0"}},
		"programs":    map[string]any{"routes": map[string]any{"command": []string{"/usr/bin/true"}}},
		"permissions": []string{"threads.read", "threads.write"},
	})
	routes, err := os.ReadFile(filepath.Join(repo, "plugins/code/routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugins, "code", "routes.json"), routes, 0o644); err != nil {
		t.Fatal(err)
	}
	writePlugin("other", map[string]any{"name": "Other", "version": "0.1.0"})
	writePlugin("nobody", map[string]any{"name": "Nobody", "version": "0.1.0"})

	home := t.TempDir()
	log := &syncLog{}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      log,
		Env: map[string][]string{
			"": {"HOME=" + home},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)

	h := &storyHub{run: run, repo: repo, log: log, tokens: map[string]string{"person": run.Person}}
	return h
}

func (h *storyHub) token(t *testing.T, role string) string {
	t.Helper()
	if role == "" {
		role = "person"
	}
	if token, ok := h.tokens[role]; ok {
		return token
	}
	body := `{"agent":true}`
	switch role {
	case "agent":
	case "browser-agent":
		body = `{"browser":true}`
	default:
		token, err := h.run.book.Issue(role)
		if err != nil {
			t.Fatal(err)
		}
		h.tokens[role] = token
		return token
	}
	req, _ := http.NewRequest(http.MethodPost, h.run.URL+"/mcp/token", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var answer struct {
		Token string         `json:"token"`
		Error *storyRPCError `json:"error"`
	}
	raw, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(raw, &answer); err != nil || answer.Token == "" {
		t.Fatalf("token for %s: %v (%s)", role, err, raw)
	}
	h.tokens[role] = answer.Token
	return answer.Token
}

func (h *storyHub) call(t *testing.T, role, method string, params any) (json.RawMessage, *storyRPCError) {
	t.Helper()
	if role == "" {
		role = "person"
	}
	if params == nil {
		params = map[string]any{}
	}
	paramsRaw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":1,"method":` + fmt.Sprintf("%q", method) + `,"params":` + string(paramsRaw) + `}`
	req, _ := http.NewRequest(http.MethodPost, h.run.URL+"/rpc", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.token(t, role))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, paramsRaw, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, paramsRaw, err)
	}
	var answer struct {
		Result json.RawMessage `json:"result"`
		Error  *storyRPCError  `json:"error"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatalf("%s %s: unreadable answer %q: %v", method, paramsRaw, raw, err)
	}
	return answer.Result, answer.Error
}

type storyStep struct {
	as      string
	method  string
	params  any
	wantErr string
	code    int
	check   func(t *testing.T, result json.RawMessage)
}

type hubStory struct {
	name  string
	given []storySeed
	when  []storyStep
	then  []storyStep
	after func(t *testing.T, h *storyHub)
}

func (h *storyHub) play(t *testing.T, story hubStory) {
	t.Helper()
	for _, seed := range story.given {
		if _, rerr := h.call(t, "person", "data.set", map[string]any{"plugin": seed.plugin, "key": seed.key, "value": seed.value}); rerr != nil {
			t.Fatalf("given %s/%s: %+v", seed.plugin, seed.key, rerr)
		}
	}
	for _, group := range []struct {
		label string
		steps []storyStep
	}{{"when", story.when}, {"then", story.then}} {
		for i, step := range group.steps {
			paramsRaw, _ := json.Marshal(step.params)
			if step.params == nil {
				paramsRaw = []byte("{}")
			}
			result, rerr := h.call(t, step.as, step.method, step.params)
			where := fmt.Sprintf("%s[%d] %s %s", group.label, i, step.method, paramsRaw)
			if step.wantErr == "" {
				if rerr != nil {
					t.Fatalf("%s: %+v", where, rerr)
				}
			} else {
				if rerr == nil {
					t.Fatalf("%s: answered %s, want error containing %q", where, result, step.wantErr)
				}
				if !strings.Contains(rerr.Message, step.wantErr) {
					t.Fatalf("%s: error %q, want containing %q", where, rerr.Message, step.wantErr)
				}
				if step.code != 0 && rerr.Code != step.code {
					t.Fatalf("%s: error code %d, want %d (%s)", where, rerr.Code, step.code, rerr.Message)
				}
			}
			if step.check != nil {
				step.check(t, result)
			}
		}
	}
	if story.after != nil {
		story.after(t, h)
	}
}

func decodeStory(t *testing.T, raw json.RawMessage, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
}

func expectHas(parts ...string) func(*testing.T, json.RawMessage) {
	return func(t *testing.T, raw json.RawMessage) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(string(raw), part) {
				t.Fatalf("answer %s lacks %q", raw, part)
			}
		}
	}
}

func expectLacks(parts ...string) func(*testing.T, json.RawMessage) {
	return func(t *testing.T, raw json.RawMessage) {
		t.Helper()
		for _, part := range parts {
			if strings.Contains(string(raw), part) {
				t.Fatalf("answer %s unexpectedly contains %q", raw, part)
			}
		}
	}
}

func dataStories() []hubStory {
	return []hubStory{
		{
			name: "browser.folder-open keeps a bookmark folder's open state in the browser's own data and refuses an empty id",
			when: []storyStep{
				{as: "person", method: "browser.folder-open", params: map[string]any{"folderId": "design", "open": true}, check: expectHas(`"folderId":"design"`, `"open":true`)},
				{as: "person", method: "browser.folder-open", params: map[string]any{"folderId": "design", "open": false}, check: expectHas(`"open":false`)},
				{as: "person", method: "browser.folder-open", params: map[string]any{"folderId": "  ", "open": true}, wantErr: "folderId is empty", code: -32602},
			},
			then: []storyStep{
				{as: "person", method: "data.get", params: map[string]any{"plugin": "browser", "key": "folders/design"}, check: func(t *testing.T, raw json.RawMessage) {
					t.Helper()
					var out struct {
						Value struct {
							Open bool `json:"open"`
						} `json:"value"`
					}
					decodeStory(t, raw, &out)
					if out.Value.Open {
						t.Fatalf("stored folder state = %s, want closed", raw)
					}
				}},
				{as: "person", method: "data.get", params: map[string]any{"plugin": "browser", "key": "folders/missing"}, check: expectHas(`"value":null`)},
			},
		},
	}
}

func permissionStories() []hubStory {
	return []hubStory{
		{
			name: "a permission refusal is logged once per holder, route and permission, naming no token",
			when: []storyStep{
				{as: "nobody", method: "browser.bookmark-tree", params: map[string]any{}, wantErr: "needs browser.read", code: forbidden},
				{as: "nobody", method: "browser.bookmark-tree", params: map[string]any{}, wantErr: "needs browser.read", code: forbidden},
				{as: "nobody", method: "browser.bookmark-tree", params: map[string]any{}, wantErr: "needs browser.read", code: forbidden},
				{as: "nobody", method: "theme.set", params: map[string]any{}, wantErr: "needs theme.write", code: forbidden},
			},
			after: func(t *testing.T, h *storyHub) {
				t.Helper()
				// A hub in a process of its own logs over a pipe, which its answers don't wait for.
				until(t, "the last refusal is logged", func() bool { return strings.Contains(h.log.String(), "nobody theme.set") })
				logged := h.log.String()
				for _, want := range []string{
					"hub: refused nobody browser.bookmark-tree: needs browser.read\n",
					"hub: refused nobody theme.set: needs theme.write\n",
				} {
					if count := strings.Count(logged, want); count != 1 {
						t.Fatalf("refusal %q logged %d times in:\n%s", strings.TrimSpace(want), count, logged)
					}
				}
				token := h.token(t, "nobody")
				if strings.Contains(logged, token[len(token)-6:]) {
					t.Fatalf("the hub log carries the token: %s", logged)
				}
			},
		},
		{
			name: "an agent token reaches routes marked for agents and none of the hub's, data or storage routes",
			when: []storyStep{
				{as: "agent", method: "theme.get", params: map[string]any{}},
				{as: "agent", method: "program.attach", params: map[string]any{}, wantErr: "agents may not call it", code: forbidden},
				{as: "agent", method: "data.set", params: map[string]any{"key": "k", "value": 1}, wantErr: "agents may not call it", code: forbidden},
				{as: "agent", method: "storage.write", params: map[string]any{"area": "logins", "key": "k", "value": "v"}, wantErr: "agents may not call it", code: forbidden},
			},
		},
		{
			name: "a plug-in granted threads.write calls threads.pin as itself; other plug-ins, agents and threads.pinned are refused",
			when: []storyStep{
				{as: "code", method: "threads.pin", params: map[string]any{"threadId": "story-thread", "pinned": true}, check: expectHas(`"threadId":"story-thread"`, `"pinned":true`, `"story-thread"`)},
				{as: "code", method: "threads.pinned", params: map[string]any{}, wantErr: "only the person's token may", code: forbidden},
				{as: "other", method: "threads.pin", params: map[string]any{"threadId": "story-thread", "pinned": true}, wantErr: "not granted", code: forbidden},
				{as: "agent", method: "threads.pin", params: map[string]any{"threadId": "story-thread", "pinned": false}, wantErr: "agents may not call it", code: forbidden},
				{as: "person", method: "threads.pin", params: map[string]any{"threadId": "story-thread", "pinned": false}, check: expectHas(`"pinned":false`)},
			},
			then: []storyStep{
				{as: "person", method: "threads.pinned", params: map[string]any{}, check: expectLacks(`"story-thread"`)},
			},
		},
	}
}

func TestHubStories(t *testing.T) {
	t.Parallel()
	h := newStoryHub(t)
	groups := []struct {
		name    string
		stories []hubStory
	}{
		{"permission stories", permissionStories()},
		{"data stories", dataStories()},
	}
	for _, group := range groups {
		t.Run(group.name, func(t *testing.T) {
			for _, story := range group.stories {
				t.Run(story.name, func(t *testing.T) {
					h.play(t, story)
				})
			}
		})
	}
}
