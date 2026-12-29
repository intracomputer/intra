package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Coverage against the REAL hub and the REAL programs (docs/ROADMAP s96coverage).
//
// Headless House tests answer from a mock hub: a call to a misspelled route, a wrong
// input shape, or a program answering a route the contract does not list all pass
// there, and break only against the hub itself (2026-12-11: a program listed a route
// before the contract did, the hub refused its whole set on program.routes, and every
// mock test stayed green). These tests close that hole:
//
//   - hub/lists: static, fast. Every route a screen names by hand exists in the route files;
//     every program manifest names real sets.
//   - TestRealHubCoverage: one real hub (Start) over a synthetic root/HOME serving
//     the real programs (Agents on its scripted provider,
//     never a real provider, Keychain, clipboard or browser profile), driven the way
//     the Houses drive it: Browser bookmarks/import/skills
//     (fake Chrome profile), Code thread start/send/follow/diff/files through the
//     mock provider. A program whose program.routes the hub refuses never comes up,
//     so its first call fails here naming the route the contract refused.
//
// `./dev check` runs these with the rest of the hub package on any hub, contract or
// plug-in program touch.

// --- the real hub --------------------------------------------------------------

type realHubEnv struct {
	home string
	run  *Running
	call func(token, method, params string) (json.RawMessage, *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	})
	code    string // Code House token, traded as the shell trades it
	project string // synthetic git folder with one committed file
	imports string // synthetic browser-profile home for browser.import-*
}

func realHubMust(t *testing.T, env *realHubEnv, token, method, params string) json.RawMessage {
	t.Helper()
	result, rpcErr := env.call(token, method, params)
	if rpcErr != nil {
		t.Fatalf("%s %s: %+v", method, params, rpcErr)
	}
	return result
}

func realHubTrade(t *testing.T, run *Running, plugin string) string {
	t.Helper()
	token, err := run.book.Issue(plugin)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func realHubGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.WaitDelay = 5 * time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func startRealHubCoverage(t *testing.T) *realHubEnv {
	t.Helper()
	repo, _ := filepath.Abs("..")

	// The bundle's plug-in layout: the real Houses and programs, plus Agents
	// on its scripted provider (pluginsFolder), synthetic HOME/data.
	plugins := pluginsFolder(t, repo, "plugins/theme", "plugins/kit", "plugins/browser", "plugins/code")

	// The programs inherit a synthetic HOME through Config.Env: nothing of the
	// person's home is read or written, and the build above keeps its toolchain HOME.
	home := t.TempDir()

	// A fake Chrome profile for browser.import-*: two bookmarked pages, nothing else. It sits
	// under that HOME, where the Browser package's detection looks.
	imports := importHomeDir(home)
	profile := filepath.Join(imports, "Google/Chrome/Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	bookmarks := `{"roots":{"bookmark_bar":{"type":"folder","name":"Bookmarks bar","children":[
		{"type":"url","name":"Synthetic One","url":"https://one.invalid/"},
		{"type":"folder","name":"Design","children":[
		{"type":"url","name":"Synthetic Two","url":"https://two.invalid/"}]}]}}}`
	if err := os.WriteFile(filepath.Join(profile, "Bookmarks"), []byte(bookmarks), 0o600); err != nil {
		t.Fatal(err)
	}

	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      lineLog{t},
		Env: map[string][]string{
			"": {"HOME=" + home},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	// A stub shell serves the browser set: bookmarks (the one store now),
	// and the import's bookmark adds. The real browser has no place in a
	// headless hub test.
	shell := &stubShell{}
	set := run.Hub.Registry.Contract()["browser"]
	hello, _ := json.Marshal(map[string]any{"set": "browser", "version": set.Version, "routes": set.Routes})
	shell.set = hello
	shellServer := serveStub(t, run, shell)
	if _, rerr := contractCaller(t, run)(run.Person, "program.attach",
		fmt.Sprintf(`{"name":"shell","base":%q,"sets":["browser"]}`, shellServer.URL)); rerr != nil {
		t.Fatalf("attach stub shell: %v", rerr)
	}

	// The synthetic project Code works in: one committed file, one ignored folder.
	project := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(filepath.Join(project, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{".gitignore": "build/\n", "a.txt": "one\n", "build/out.js": "built\n"} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	realHubGit(t, project, "init", "-q")
	realHubGit(t, project, "config", "user.email", "test@intra.local")
	realHubGit(t, project, "config", "user.name", "Intra Test")
	realHubGit(t, project, "add", "-A")
	realHubGit(t, project, "commit", "-qm", "first")

	return &realHubEnv{
		home:    home,
		run:     run,
		call:    contractCaller(t, run),
		code:    realHubTrade(t, run, "code"),
		project: project,
		imports: imports,
	}
}

// followRow is a thread row as threads.follow answers it: only what these checks read.
type followRow struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Text   string `json:"text"`
	RunID  string `json:"runId"`
}

// realHubFollow drives threads.follow untilIdle through the hub and returns the
// rows of its final answer: the answer to a send must arrive here.
func realHubFollow(t *testing.T, env *realHubEnv, token, threadID string) (rows []followRow) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"threads.follow","params":{"threadId":%q,"watch":true,"untilIdle":true}}`, threadID)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, env.run.URL+"/rpc", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("threads.follow: %v", err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	for {
		line, rerr := reader.ReadBytes('\n')
		if len(line) > 0 {
			var msg struct {
				Result *struct {
					Thread struct {
						Status string `json:"status"`
					} `json:"thread"`
					Rows []followRow `json:"rows"`
				} `json:"result"`
				Params *struct {
					Event string          `json:"event"`
					Data  json.RawMessage `json:"data"`
				} `json:"params"`
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(line, &msg); err == nil && msg.Error == nil {
				if msg.Result != nil && len(msg.Result.Rows) > 0 {
					rows = msg.Result.Rows
				}
				if msg.Params != nil && msg.Params.Event == "snapshot" {
					var snap struct {
						Rows []followRow `json:"rows"`
					}
					if err := json.Unmarshal(msg.Params.Data, &snap); err == nil && len(snap.Rows) > 0 {
						rows = snap.Rows
					}
				}
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				t.Fatalf("threads.follow stream: %v", rerr)
			}
			break
		}
	}
	if len(rows) == 0 {
		t.Fatalf("threads.follow for %s answered no rows", threadID)
	}
	return rows
}

func realHubAssistantCount(rows []followRow) int {
	n := 0
	for _, row := range rows {
		if row.Kind == "assistant_message" && row.Status == "completed" {
			n++
		}
	}
	return n
}

// TestRealHubCoverage: end-to-end flows per House through one real hub serving the
// real programs. Each subtest fails on its real break (a refused program set, a
// route the hub will not answer, a shape the program rejects).
func TestRealHubCoverage(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	person := env.run.Person

	t.Run("browser bookmarks, import and skills", func(t *testing.T) {
		// The Browser House runs on the person's token in the Chromium host, and the
		// hub-set routes below are the person's own (wire.go) — so they are called
		// here as the person, through the real hub-local handlers and storage.
		out := realHubMust(t, env, person, "browser.bookmarks", `{}`)
		if !strings.Contains(string(out), `"folders":[]`) {
			t.Fatalf("browser.bookmarks initially: %s", out)
		}
		out = realHubMust(t, env, person, "browser.bookmark-add", `{"title":"Coverage","url":"https://coverage.invalid/"}`)
		var added struct {
			Bookmark struct {
				ID string `json:"id"`
			} `json:"bookmark"`
		}
		if err := json.Unmarshal(out, &added); err != nil || added.Bookmark.ID == "" {
			t.Fatalf("browser.bookmark-add: %s (%v)", out, err)
		}
		out = realHubMust(t, env, person, "browser.bookmarks", `{}`)
		if !strings.Contains(string(out), "https://coverage.invalid/") {
			t.Fatalf("browser.bookmarks after add: %s", out)
		}
		out = realHubMust(t, env, person, "browser.bookmark-remove", fmt.Sprintf(`{"bookmarkId":%q}`, added.Bookmark.ID))
		if !strings.Contains(string(out), `"removed":true`) {
			t.Fatalf("browser.bookmark-remove: %s", out)
		}

		// Import list from the fake profile: counts only, never a URL or title;
		// importing lands the bookmarks and leaves the source file untouched.
		source := filepath.Join(env.imports, "Google/Chrome/Default/Bookmarks")
		before := sha256.Sum256(mustRead(t, source))
		out = realHubMust(t, env, person, "browser.import-sources", `{}`)
		var sources struct {
			Profiles []struct {
				Source    string `json:"source"`
				Profile   string `json:"profile"`
				Bookmarks int64  `json:"bookmarks"`
			} `json:"profiles"`
		}
		if err := json.Unmarshal(out, &sources); err != nil || len(sources.Profiles) != 1 ||
			sources.Profiles[0].Source != "chrome" || sources.Profiles[0].Profile != "Default" || sources.Profiles[0].Bookmarks != 2 {
			t.Fatalf("browser.import-sources on the fake profile: %s (%v)", out, err)
		}
		if strings.Contains(string(out), "invalid") || strings.Contains(string(out), "Synthetic") {
			t.Fatalf("browser.import-sources leaked profile content: %s", out)
		}
		out = realHubMust(t, env, person, "browser.import-profile", `{"source":"chrome","profile":"Default"}`)
		if !strings.Contains(string(out), `"imported":2`) {
			t.Fatalf("browser.import-profile: %s", out)
		}
		out = realHubMust(t, env, person, "browser.bookmarks", `{}`)
		if !strings.Contains(string(out), "https://one.invalid/") || !strings.Contains(string(out), "https://two.invalid/") {
			t.Fatalf("browser.bookmarks after import: %s", out)
		}
		if after := sha256.Sum256(mustRead(t, source)); after != before {
			t.Fatal("browser.import-profile rewrote the source profile's Bookmarks")
		}
		out = realHubMust(t, env, person, "browser.extensions", `{}`)
		if !strings.Contains(string(out), `"extensions":[]`) {
			t.Fatalf("browser.extensions (none in the fake profile): %s", out)
		}
	})

	t.Run("code thread through the mock provider", func(t *testing.T) {
		out := realHubMust(t, env, env.code, "providers.list", `{}`)
		var providers struct {
			Providers []struct {
				ID     string `json:"id"`
				Models []struct {
					ID string `json:"id"`
				} `json:"models"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(out, &providers); err != nil || len(providers.Providers) == 0 || len(providers.Providers[0].Models) == 0 {
			t.Fatalf("providers.list as code: %s (%v)", out, err)
		}
		provider, model := providers.Providers[0].ID, providers.Providers[0].Models[0].ID

		start, _ := json.Marshal(map[string]any{
			"provider": provider, "model": model, "cwd": env.project,
			"title": "Coverage", "text": "Change the files.",
		})
		out = realHubMust(t, env, env.code, "threads.start", string(start))
		var started struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" || started.RunID == "" {
			t.Fatalf("threads.start: %s (%v)", out, err)
		}
		threadID, runID := started.Thread.ID, started.RunID

		rows := realHubFollow(t, env, env.code, threadID)
		if realHubAssistantCount(rows) < 1 {
			t.Fatalf("threads.follow after start: %d completed answers in %v", realHubAssistantCount(rows), rows)
		}
		userFound := false
		for _, row := range rows {
			userFound = userFound || row.Kind == "user_message" && row.RunID == runID && row.Text == "Change the files."
		}
		if !userFound {
			t.Fatalf("threads.follow rows carry no user_message for the first run: %v", rows)
		}

		// What the reply would have done.
		for name, content := range map[string]string{"a.txt": "two\n", "b.txt": "new\n"} {
			if err := os.WriteFile(filepath.Join(env.project, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out = realHubMust(t, env, env.code, "files.list", fmt.Sprintf(`{"threadId":%q}`, threadID))
		var listed struct {
			Entries []struct {
				Name string `json:"name"`
				Kind string `json:"kind"`
			} `json:"entries"`
		}
		_ = json.Unmarshal(out, &listed)
		names := map[string]bool{}
		for _, e := range listed.Entries {
			names[e.Name] = true
		}
		if !names["a.txt"] || !names["b.txt"] || !names[".gitignore"] || names["build"] {
			t.Fatalf("files.list: %+v (want a.txt, b.txt, .gitignore; no build/)", listed.Entries)
		}
		out = realHubMust(t, env, env.code, "files.read", fmt.Sprintf(`{"threadId":%q,"path":"a.txt"}`, threadID))
		if !strings.Contains(string(out), "two\\n") {
			t.Fatalf("files.read a.txt: %s", out)
		}

		out = realHubMust(t, env, env.code, "threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Say goodbye."}`, threadID))
		var sent struct {
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal(out, &sent); err != nil || sent.RunID == "" {
			t.Fatalf("threads.send: %s (%v)", out, err)
		}
		rows = realHubFollow(t, env, env.code, threadID)
		if realHubAssistantCount(rows) < 2 {
			t.Fatalf("threads.follow after send: %d completed answers, want at least 2 (%v)", realHubAssistantCount(rows), rows)
		}

		// The composer's effort pick rides the send and is stored on the thread:
		// threads.list reports the level the reply runs at.
		out = realHubMust(t, env, env.code, "threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Think hard.","reasoning":"high"}`, threadID))
		var effortSent struct {
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal(out, &effortSent); err != nil || effortSent.RunID == "" {
			t.Fatalf("threads.send with reasoning: %s (%v)", out, err)
		}
		_ = realHubFollow(t, env, env.code, threadID)
		// A thread started through code.start (the worktree path's door) carries
		// its pick the same way: the program forwards it to threads.start.
		viaCode, _ := json.Marshal(map[string]any{
			"provider": provider, "model": model, "cwd": env.project,
			"workspace": "local", "title": "Effort", "text": "Hi.", "reasoning": "high",
		})
		out = realHubMust(t, env, env.run.Person, "code.start", string(viaCode))
		var viaCodeStarted struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(out, &viaCodeStarted); err != nil || viaCodeStarted.Thread.ID == "" {
			t.Fatalf("code.start with reasoning: %s (%v)", out, err)
		}
		_ = realHubFollow(t, env, env.code, viaCodeStarted.Thread.ID)
		out = realHubMust(t, env, env.code, "threads.list", `{}`)
		var listedThreads struct {
			Threads []struct {
				ID        string `json:"id"`
				Reasoning string `json:"reasoning"`
			} `json:"threads"`
		}
		if err := json.Unmarshal(out, &listedThreads); err != nil {
			t.Fatalf("threads.list after effort picks: %s (%v)", out, err)
		}
		reasoningOf := map[string]string{}
		for _, th := range listedThreads.Threads {
			reasoningOf[th.ID] = th.Reasoning
		}
		if reasoningOf[threadID] != "high" || reasoningOf[viaCodeStarted.Thread.ID] != "high" {
			t.Fatalf("threads.list reasoning: send thread %q, code.start thread %q, want both high (%s)", reasoningOf[threadID], reasoningOf[viaCodeStarted.Thread.ID], out)
		}

		out = realHubMust(t, env, env.code, "threads.rename", fmt.Sprintf(`{"threadId":%q,"title":"Renamed Coverage"}`, threadID))
		if !strings.Contains(string(out), `"title":"Renamed Coverage"`) {
			t.Fatalf("threads.rename: %s", out)
		}
		out = realHubMust(t, env, env.code, "threads.list", `{}`)
		if !strings.Contains(string(out), threadID) || !strings.Contains(string(out), "Renamed Coverage") {
			t.Fatalf("threads.list after rename: %s", out)
		}

		// The new-thread page's prompts come from the project's own work, no model call: its
		// uncommitted diff, its first TODO and the last thread to pick up, in that order.
		if err := os.WriteFile(filepath.Join(env.project, "a.txt"), []byte("two\n// TODO: handle the empty list\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// The continue prompt is the most recently updated idle thread in the cwd; the
		// effort-picked thread is newer than the rename, so archive it away or the
		// choice between the two idle threads races their updatedAt stamps.
		realHubMust(t, env, env.code, "threads.archive", fmt.Sprintf(`{"threadId":%q,"archived":true}`, viaCodeStarted.Thread.ID))
		suggestArgs := fmt.Sprintf(`{"cwd":%q}`, env.project)
		out = realHubMust(t, env, person, "code.suggest", suggestArgs)
		var suggested struct {
			Prompts []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
				Text  string `json:"text"`
			} `json:"prompts"`
		}
		if err := json.Unmarshal(out, &suggested); err != nil {
			t.Fatalf("code.suggest: %s (%v)", out, err)
		}
		var labels []string
		for _, p := range suggested.Prompts {
			labels = append(labels, p.Label)
		}
		want := []string{"Review the diff", "Handle the empty list", "Renamed Coverage"}
		if strings.Join(labels, "|") != strings.Join(want, "|") {
			t.Fatalf("code.suggest labels %q, want %q (%s)", labels, want, out)
		}
		if !strings.Contains(suggested.Prompts[1].Text, "a.txt:2") {
			t.Fatalf("code.suggest TODO prompt names no place: %s", out)
		}
		if again := realHubMust(t, env, person, "code.suggest", suggestArgs); string(again) != string(out) {
			t.Fatalf("code.suggest is not deterministic: %s then %s", out, again)
		}

		// A thread with no folder archives and deletes cleanly through the hub.
		scratch, _ := json.Marshal(map[string]any{
			"provider": provider, "cwd": nil, "title": "Scratch", "text": "Hi.",
		})
		out = realHubMust(t, env, env.code, "threads.start", string(scratch))
		var scratchStarted struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(out, &scratchStarted); err != nil || scratchStarted.Thread.ID == "" {
			t.Fatalf("threads.start (scratch): %s (%v)", out, err)
		}
		_ = realHubFollow(t, env, env.code, scratchStarted.Thread.ID)
		out = realHubMust(t, env, env.code, "threads.archive",
			fmt.Sprintf(`{"threadId":%q,"archived":true}`, scratchStarted.Thread.ID))
		if !strings.Contains(string(out), `"archived":true`) {
			t.Fatalf("threads.archive: %s", out)
		}
		out = realHubMust(t, env, env.code, "threads.delete", fmt.Sprintf(`{"threadId":%q}`, scratchStarted.Thread.ID))
		if !strings.Contains(string(out), `"deleted":true`) {
			t.Fatalf("threads.delete: %s", out)
		}
	})

	// The project picker's Home search: the Files program walks the hub's synthetic HOME and
	// finds the folder by name, relative to home, with the indexing flag until it is done.
	t.Run("files home folder search", func(t *testing.T) {
		home := env.home
		if err := os.MkdirAll(filepath.Join(home, "Development", "intra-home-search"), 0o755); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(30 * time.Second)
		for {
			out := realHubMust(t, env, person, "files.search-home", `{"query":"intra-home-search"}`)
			var found struct {
				Matches []struct {
					Path     string `json:"path"`
					Relative string `json:"relative"`
					IsRepo   bool   `json:"isRepo"`
				} `json:"matches"`
				Indexing bool `json:"indexing"`
			}
			if err := json.Unmarshal(out, &found); err != nil {
				t.Fatal(err)
			}
			if found.Indexing {
				if time.Now().After(deadline) {
					t.Fatalf("the home index never finished: %s", out)
				}
				time.Sleep(50 * time.Millisecond)
				continue
			}
			if len(found.Matches) != 1 || found.Matches[0].Relative != "Development/intra-home-search" {
				t.Fatalf("files.search-home: %s, want only Development/intra-home-search", out)
			}
			if !strings.HasSuffix(found.Matches[0].Path, "/Development/intra-home-search") {
				t.Fatalf("files.search-home path %q is not the folder under home", found.Matches[0].Path)
			}
			return
		}
	})

	// Last, with every flow above served: each real program must be up with no
	// restarts and no refused routes. A program.routes the hub refused upstream
	// restarts forever and never reads Up; its
	// first call above has already failed naming the route.
	cleanUp := func(t *testing.T, want map[string]bool) {
		for _, s := range env.run.Programs.Stats() {
			key := s.Plugin + "/" + s.Kind
			if _, ok := want[key]; ok {
				want[key] = true
				if !s.Up || s.Restarts != 0 {
					t.Errorf("%s: up=%v restarts=%d, want up with no restarts (its program.routes was refused?)", key, s.Up, s.Restarts)
				}
				if refused := env.run.Programs.Program(s.Plugin, s.Kind).Refused(); len(refused) != 0 {
					t.Errorf("%s: refused routes %v", key, refused)
				}
			}
		}
		for key, seen := range want {
			if !seen {
				t.Errorf("program %s never started", key)
			}
		}
	}
	t.Run("programs come up clean", func(t *testing.T) {
		cleanUp(t, map[string]bool{"agents/routes": false, "browser/routes": false, "code/routes": false, "files/routes": false})
	})
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// realHubOpen is the Code House's own thread read: threads.follow with watch and the page
// limit the House always sends (reads.ts ROWS_PAGE). It returns the snapshot's thread id,
// its rows, and how long the hub took to send the first snapshot, and fails on an error
// line or a stream that ends before one.
func realHubOpen(t *testing.T, env *realHubEnv, token, threadID string) (string, []followRow, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"threads.follow","params":{"threadId":%q,"watch":true,"limit":100}}`, threadID)
	start := time.Now()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, env.run.URL+"/rpc", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("threads.follow %s: %v", threadID, err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	for {
		line, rerr := reader.ReadBytes('\n')
		if line = []byte(strings.TrimSpace(string(line))); len(line) > 0 {
			var msg struct {
				Result *struct {
					Thread struct {
						ID string `json:"id"`
					} `json:"thread"`
					Rows []followRow `json:"rows"`
				} `json:"result"`
				Params *struct {
					Event string          `json:"event"`
					Data  json.RawMessage `json:"data"`
				} `json:"params"`
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(line, &msg); err == nil {
				if msg.Error != nil {
					t.Fatalf("threads.follow %s: %s", threadID, msg.Error)
				}
				if msg.Params != nil && msg.Params.Event == "snapshot" {
					var snap struct {
						Thread struct {
							ID string `json:"id"`
						} `json:"thread"`
						Rows []followRow `json:"rows"`
					}
					if err := json.Unmarshal(msg.Params.Data, &snap); err == nil {
						return snap.Thread.ID, snap.Rows, time.Since(start)
					}
				}
				if msg.Result != nil {
					return msg.Result.Thread.ID, msg.Result.Rows, time.Since(start)
				}
			}
		}
		if rerr != nil {
			t.Fatalf("threads.follow %s ended before a snapshot: %v", threadID, rerr)
		}
	}
}

// TestCodeThreadOpen: opening a Code thread the way the Code House does (threads.follow
// with its page limit) answers through the real hub, code-program and providers journal
// under the route's 300 ms budget - for a thread just started, one started before, and
// after a send. The model is plugins/agents' mock: nothing leaves this machine, no token
// is spent, and the whole check runs in seconds.
func TestCodeThreadOpen(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	out := realHubMust(t, env, env.code, "providers.list", `{}`)
	var providers struct {
		Providers []struct {
			ID string `json:"id"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(out, &providers); err != nil || len(providers.Providers) == 0 {
		t.Fatalf("providers.list as code: %s (%v)", out, err)
	}
	provider := providers.Providers[0].ID

	start := func(text string) string {
		t.Helper()
		out := realHubMust(t, env, env.code, "threads.start",
			fmt.Sprintf(`{"provider":%q,"cwd":%q,"text":%q}`, provider, env.project, text))
		var started struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(out, &started); err != nil || started.Thread.ID == "" {
			t.Fatalf("threads.start: %s (%v)", out, err)
		}
		return started.Thread.ID
	}
	hasUser := func(rows []followRow, text string) bool {
		for _, row := range rows {
			if row.Kind == "user_message" && row.Text == text {
				return true
			}
		}
		return false
	}
	const budget = 300 * time.Millisecond

	open := func(what, threadID string, since time.Time) {
		t.Helper()
		got, rows, took := realHubOpen(t, env, env.code, threadID)
		t.Logf("open %s: %s (from call %s, %d rows)", what, took, time.Since(since), len(rows))
		if got != threadID {
			t.Errorf("open %s answered thread %q, want %q", what, got, threadID)
		}
		if took > budget {
			t.Errorf("open %s took %s, budget %s", what, took, budget)
		}
	}

	// A thread just started: opening it is the first thing the House does after a send.
	// Its first snapshot may arrive before the run has written the message, so only the
	// open is timed here; the rows are checked once the run is in.
	fresh := start("Fresh thread.")
	open("a new thread", fresh, time.Now())
	if rows := realHubFollow(t, env, env.code, fresh); !hasUser(rows, "Fresh thread.") {
		t.Fatalf("the started thread's rows carry no user_message: %v", rows)
	}

	// A thread started before (the list already holds it): reopening answers with its rows.
	_ = start("Older thread.")
	got, rows, took := realHubOpen(t, env, env.code, fresh)
	t.Logf("open an existing thread: %s (%d rows)", took, len(rows))
	if got != fresh || took > budget || !hasUser(rows, "Fresh thread.") {
		t.Errorf("reopen of an existing thread: thread %q in %s, rows %v (budget %s)", got, took, rows, budget)
	}

	// After a send, the thread is readable at once and the send's message follows in it.
	realHubMust(t, env, env.code, "threads.send", fmt.Sprintf(`{"threadId":%q,"text":"Sent again."}`, fresh))
	sentAt := time.Now()
	open("after send", fresh, sentAt)
	if rows := realHubFollow(t, env, env.code, fresh); !hasUser(rows, "Sent again.") {
		t.Fatalf("after send, the rows carry no user_message: %v", rows)
	}
}
