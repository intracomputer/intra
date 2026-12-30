package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// installedApp is a folder with what the agents program of a build before Blood left: its database
// and files, the git folder its chats worked in, and Claude's own sessions.
type installedApp struct{ at string }

func (a installedApp) root() string { return filepath.Join(a.at, "root") }

// untouched is the title of the chat that nobody touched for a week.
const untouched = "Codex chat"

// installedThreads unpacks testdata/installed-4901ae671a98.tar.gz. The agents program of that build
// (22 December, the last in Rust) made it, with these stand-ins and invented text only. "closed" is
// what it left when the app quit, "killed" what lay there while it worked. %AT% stands for the folder.
func installedThreads(t *testing.T, state string) installedApp {
	t.Helper()
	at, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open("testdata/installed-4901ae671a98.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	for files := tar.NewReader(unzipped); ; {
		entry, err := files.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		name, wanted := strings.CutPrefix(entry.Name, state+"/")
		if !wanted {
			continue
		}
		body, err := io.ReadAll(files)
		if err != nil {
			t.Fatal(err)
		}
		writeTree(t, at, map[string]string{name: strings.ReplaceAll(string(body), "%AT%", at)})
	}
	if err := os.Mkdir(filepath.Join(at, "home"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := installedApp{at}
	app.sql(t, ".read "+filepath.Join(at, "threads.sql"))
	// They were used yesterday, whatever day it is, but for one that nobody touched for a week: the first start closes that one.
	app.sql(t, "UPDATE orchestration_v2_projection_threads SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', iif(title = '"+untouched+"', '-8 days', '-1 day'))")
	return app
}

func (a installedApp) database() string { return filepath.Join(a.root(), "agents/data/threads.sqlite") }

func (a installedApp) sql(t *testing.T, command string) string {
	t.Helper()
	return sqlOf(t, a.database(), command)
}

func sqlOf(t *testing.T, database, command string) string {
	t.Helper()
	out, err := exec.Command("sqlite3", database, command).CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3 %s: %v\n%s", command, err, out)
	}
	return strings.TrimSpace(string(out))
}

// The schema's steps, each with its number, its name and what it does to the database.
var schemaStep = regexp.MustCompile(`(?s)SchemaStep \{ id: (\d+), name: "(\w+)", sql: r"(.*?)" \}`)

// newSteps are the schema's steps since that build, whose last was 160, as the program has them. The first start takes them, and may
// write nothing else.
func newSteps(t *testing.T) string {
	t.Helper()
	schema, err := os.ReadFile("../plugins/agents/blood/store/schema_after.blood")
	if err != nil {
		t.Fatal(err)
	}
	var steps strings.Builder
	for _, step := range schemaStep.FindAllStringSubmatch(string(schema), -1) {
		if id, _ := strconv.Atoi(step[1]); id > 160 {
			fmt.Fprintf(&steps, "%s\nINSERT INTO effect_sql_migrations (migration_id, name) VALUES (%d, '%s');\n", step[3], id, step[2])
		}
	}
	if steps.Len() == 0 {
		t.Fatal("no step of the schema was found")
	}
	return steps.String()
}

// stepped is the dump of a copy of the database that has had newSteps and nothing else.
func (a installedApp) stepped(t *testing.T) string {
	t.Helper()
	copied := filepath.Join(t.TempDir(), "stepped.sqlite")
	a.sql(t, ".backup "+copied)
	sqlOf(t, copied, newSteps(t))
	return untimed(sqlOf(t, copied, ".dump"))
}

var stepTime = regexp.MustCompile(`(INTO effect_sql_migrations VALUES\(\d+,)'[^']*'`)

// untimed is a dump without the times its steps were taken.
func untimed(dump string) string { return stepTime.ReplaceAllString(dump, "$1''") }

func (a installedApp) open(t *testing.T) *engineHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	test := filepath.Join(repo, "plugins/agents/test")
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"),
		Root: a.root(), Plugins: pluginsFolder(t, repo), Log: lineLog{t},
		Env: map[string][]string{"agents": {
			"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", "HOME=" + filepath.Join(a.at, "home"),
			"CLAUDE_CONFIG_DIR=" + filepath.Join(a.at, "claude"),
			"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"),
			"CLAUDE_RECORDING=" + recordingOf(t, "t3code/multi_turn/claude_transcript"),
			"INTRA_CODEX_BINARY=" + filepath.Join(test, "codex.py"),
			"CODEX_RECORDING=" + recordingOf(t, "t3code/provider_thread_resume/codex_transcript"),
			"CODEX_FAKE_LOG=" + filepath.Join(a.at, "codex.log"),
			"INTRA_OPENCODE_BINARY=" + filepath.Join(test, "opencode.py"),
			"OPENCODE_FAKE_LOG=" + filepath.Join(a.at, "opencode.log"),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &engineHub{t: t, run: run}
}

// shown is the list of chats and every chat in it, as a screen gets them. Left out is what a start
// may set anew: the place in the log and the times of a change.
func (a installedApp) shown(t *testing.T, h *engineHub) map[string]any {
	t.Helper()
	read := func(raw json.RawMessage) (one map[string]any) {
		t.Helper()
		if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), a.at, "%AT%")), &one); err != nil {
			t.Fatal(err)
		}
		return one
	}
	list := read(h.must("threads.list", `{}`))["threads"].([]any)
	id := func(thread any) string { return thread.(map[string]any)["id"].(string) }
	slices.SortFunc(list, func(a, b any) int { return strings.Compare(id(a), id(b)) })
	all := map[string]any{"list": list}
	for _, thread := range list {
		all[id(thread)] = read(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, id(thread))))
	}
	return settled(all).(map[string]any)
}

func settled(value any) any {
	switch value := value.(type) {
	case []any:
		for i := range value {
			value[i] = settled(value[i])
		}
	case map[string]any:
		for name := range value {
			if name == "sequence" || name == "resultAt" || strings.HasSuffix(name, "edAt") {
				delete(value, name)
				continue
			}
			value[name] = settled(value[name])
		}
	}
	return value
}

// cutOff are the chats that were at work when the app was killed. The next start goes on with them.
var cutOff = []string{"Queue", "Child at work"}

// rested waits until no chat is at work: the start has settled what was cut off, and gone on with it.
func (a installedApp) rested(t *testing.T, h *engineHub, state string) {
	t.Helper()
	if state == "killed" {
		for _, title := range cutOff {
			id := a.titled(t)[title]
			until(t, title+" went on", func() bool {
				rows := claudeRowsNow(t, h, id)
				return len(rows) > 3 && rows[len(rows)-1].Kind == "assistant_message" && isIdle(t, h, id)
			})
		}
	}
	until(t, "the start has settled what was cut off", func() bool {
		list := string(h.must("threads.list", `{}`))
		return !strings.Contains(list, `"running"`) && !strings.Contains(list, `"waiting"`)
	})
}

// tookUp takes for granted, in what the build showed of chat id, what a restart does with a chat at work since then: it goes on
// by itself after what it had, where the build only said that the restart cut it off.
func tookUp(t *testing.T, got, want map[string]any, id string) {
	t.Helper()
	now, was := got[id].(map[string]any), want[id].(map[string]any)
	rows, had := now["rows"].([]any), was["rows"].([]any)
	had = had[:len(had)-1]
	if len(rows) < len(had)+2 || !reflect.DeepEqual(rows[:len(had)], had) {
		t.Errorf("%s lost what it had, or did not go on: %v", id, rows)
		return
	}
	told, last := rows[len(had)].(map[string]any), rows[len(rows)-1].(map[string]any)
	if told["kind"] != "notice" || told["text"] != "Intra restarted and went on with this reply" || last["kind"] != "assistant_message" || last["text"] == "" {
		t.Errorf("%s went on with %v", id, rows[len(had):])
	}
	was["rows"] = rows
	threads := func(shown map[string]any) []map[string]any {
		both := []map[string]any{shown[id].(map[string]any)["thread"].(map[string]any)}
		for _, one := range shown["list"].([]any) {
			if chat := one.(map[string]any); chat["id"] == id {
				both = append(both, chat)
			}
		}
		return both
	}
	news := threads(got)
	for i, old := range threads(want) {
		if run, _ := news[i]["latestRunId"].(string); !strings.HasPrefix(run, "message:restart-continuation:") {
			t.Errorf("%s ended with the run %q", id, run)
		}
		old["latestRunId"] = news[i]["latestRunId"]
		if context, ok := news[i]["context"]; ok {
			old["context"] = context
		}
	}
}

// titled is the id of each chat by its title.
func (a installedApp) titled(t *testing.T) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, line := range strings.Split(a.sql(t, "SELECT title, thread_id FROM orchestration_v2_projection_threads"), "\n") {
		title, id, _ := strings.Cut(line, "|")
		ids[title] = id
	}
	return ids
}

// checkpoints is what the OpenCode chat has in its folder's git, oldest first.
func (a installedApp) checkpoints(t *testing.T) string {
	t.Helper()
	scope := a.sql(t, "SELECT rtrim(json_extract(payload_json, '$.ref'), '0123456789') FROM orchestration_v2_projection_checkpoints WHERE thread_id = '"+a.titled(t)["OpenCode chat"]+"' LIMIT 1")
	refs := gitRun(t, filepath.Join(a.at, "work"), "for-each-ref", "--sort=version:refname", strings.TrimSuffix(scope, "/"))
	if strings.Count(refs, "\n") < 2 {
		t.Fatalf("the checkpoints under %s: %q", scope, refs)
	}
	return refs
}

// takeEndedWorkers takes the worker's chat out of the notices of chat id that a worker ended, once it
// is one of the chats shown and done.
func takeEndedWorkers(t *testing.T, shown map[string]any, id string) {
	t.Helper()
	chat, _ := shown[id].(map[string]any)
	rows, _ := chat["rows"].([]any)
	for _, one := range rows {
		row, _ := one.(map[string]any)
		worker, ok := row["delegation"].(map[string]any)
		if !ok || row["kind"] != "notice" {
			continue
		}
		at, _ := worker["threadId"].(string)
		if shown[at] == nil || worker["state"] != "done" || worker["title"] != row["text"] {
			t.Errorf("the notice of an ended worker names %v", worker)
		}
		delete(row, "delegation")
	}
}

// takeSenders takes who sent a message out of the rows of chat id, once it is what the build itself
// wrote down, and nothing is said of a message that the person sent.
func (a installedApp) takeSenders(t *testing.T, shown map[string]any, id string) {
	t.Helper()
	wrote := map[string]string{}
	for _, line := range strings.Split(a.sql(t, "SELECT json_extract(payload_json, '$.messageId'), json_extract(payload_json, '$.senderThreadId') FROM orchestration_v2_projection_turn_items WHERE thread_id = '"+id+"' AND json_extract(payload_json, '$.type') = 'user_message' AND json_extract(payload_json, '$.createdBy') = 'agent'"), "\n") {
		if message, sender, ok := strings.Cut(line, "|"); ok {
			wrote[message] = sender
		}
	}
	chat, _ := shown[id].(map[string]any)
	rows, _ := chat["rows"].([]any)
	told := map[string]string{}
	for _, one := range rows {
		row, _ := one.(map[string]any)
		if sender, ok := row["sender"].(map[string]any); ok {
			message, _ := row["id"].(string)
			told[message], _ = sender["threadId"].(string)
			delete(row, "sender")
		}
	}
	if !reflect.DeepEqual(told, wrote) {
		t.Errorf("%s names the senders %v, and the build wrote %v", id, told, wrote)
	}
}

// asPatches says what that build showed of a new file, its text, as an edit is shown now: the hunk that adds it.
func asPatches(chat any) {
	shown, _ := chat.(map[string]any)
	rows, _ := shown["rows"].([]any)
	for _, row := range rows {
		tool, _ := row.(map[string]any)["tool"].(map[string]any)
		diff, _ := tool["diff"].([]any)
		for _, one := range diff {
			change := one.(map[string]any)
			if text, ok := change["newText"].(string); ok && change["oldText"] == nil {
				lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
				change["patch"] = fmt.Sprintf("@@ -0,0 +1,%d @@\n+%s", len(lines), strings.Join(lines, "\n+"))
				delete(change, "newText")
			}
		}
	}
}

// Chats of the last build before Blood open whole. shown.json is what that build itself showed after
// the same start, but for two things that went with its Leads' workers (delegate_task took their
// place): a worker's chat has its Lead's as its parent, and no Lead is told of one the quit cut off.
// And these are new: the notice that a worker ended names its chat, so a press opens it, a
// message an agent sent names the chat it wrote from, and an edit shows its lines as a patch. Each chat says what its agent may do
// without asking, all of it as that build let it, and one the quit cut off goes on. The chat nobody touched for a week, and no other,
// is closed.
func TestThreadsOfTheInstalledAppOpenWhole(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"closed", "killed"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			app := installedThreads(t, state)
			raw, err := os.ReadFile(filepath.Join(app.at, "shown.json"))
			if err != nil {
				t.Fatal(err)
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), app.at, "%AT%")), &want); err != nil {
				t.Fatal(err)
			}
			byID := map[string]string{}
			for title, id := range app.titled(t) {
				byID[id] = title
			}
			closes := app.titled(t)[untouched]
			want[closes].(map[string]any)["thread"].(map[string]any)["closed"] = true
			for _, one := range want["list"].([]any) {
				chat := one.(map[string]any)
				may := "full"
				if chat["title"] == "Asks first" {
					may = "ask"
				}
				chat["permission"] = may
				want[chat["id"].(string)].(map[string]any)["thread"].(map[string]any)["permission"] = may
				if chat["id"] == closes {
					chat["closed"] = true
				}
			}
			stepped := app.stepped(t)
			h := app.open(t)
			app.rested(t, h, state)
			got := app.shown(t, h)
			if len(want) != 12 || len(got) != len(want) {
				t.Errorf("%d chats of %d are shown", len(got)-1, len(want)-1)
			}
			for id := range want {
				takeEndedWorkers(t, got, id)
				app.takeSenders(t, got, id)
				asPatches(want[id])
				if state == "killed" && slices.Contains(cutOff, byID[id]) {
					tookUp(t, got, want, id)
				}
			}
			for id := range want {
				if !reflect.DeepEqual(got[id], want[id]) {
					now, _ := json.Marshal(got[id])
					was, _ := json.Marshal(want[id])
					t.Errorf("%s is shown as\n%s\nand was\n%s", id, now, was)
				}
			}
			h.run.Close()
			if state == "killed" {
				// Those that went on had their provider's program again, and this start writes down that it is gone.
				app.open(t).run.Close()
			}
			first := app.sql(t, ".dump")
			if state == "closed" && untimed(first) != stepped {
				t.Error("opening chats that were closed well wrote more to the database than the schema's new steps")
			}
			app.open(t).run.Close()
			if app.sql(t, ".dump") != first {
				t.Error("the second start found something to repair")
			}
		})
	}
}

// And each goes on: with its provider, from the message that waited, with its next checkpoint.
func TestThreadsOfTheInstalledAppGoOn(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"closed", "killed"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			app := installedThreads(t, state)
			ids, copies := app.titled(t), app.checkpoints(t)
			h := app.open(t)
			codexHub{h, ""}.settled(t)
			openCodeHub{h, ""}.settled(t)
			app.rested(t, h, state)
			// They all go on at once, each from the rows it had.
			said, before := map[string]string{}, map[string][]claudeRow{}
			goOn := func(title, text, route, more string) {
				t.Helper()
				said[title], before[title] = text, claudeRowsNow(t, h, ids[title])
				h.must(route, fmt.Sprintf(`{"threadId":%q%s}`, ids[title], more))
			}
			for _, title := range []string{"Claude chat", "Fork not used yet", "A clearer title", "Codex chat", "OpenCode chat", "Stopped chat", "Lead", "Finished child", "Child at work"} {
				goOn(title, "Go on", "threads.send", `,"text":"Go on"`)
			}
			goOn("Queue", "Queued message", "threads.resume", "")
			goOn("Asks first", "Then this one", "threads.resume", "")
			for title, had := range before {
				var rows []claudeRow
				until(t, title+" answers", func() bool {
					rows = claudeRowsNow(t, h, ids[title])
					return len(rows) > len(had)+1 && rows[len(rows)-1].Kind == "assistant_message" && isIdle(t, h, ids[title])
				})
				if !reflect.DeepEqual(rows[:len(had)], had) || rows[len(had)].Text != said[title] || rows[len(rows)-1].Text == "" {
					t.Errorf("%s went on from %+v to %+v", title, had, rows)
				}
			}

			// The fork that was never used is a copy of its chat up to where it was made.
			sessions, _ := filepath.Glob(filepath.Join(app.at, "claude/projects/work/*.jsonl"))
			copied := 0
			for _, session := range sessions {
				text, _ := os.ReadFile(session)
				if strings.Contains(string(text), "The first question") && strings.Contains(string(text), "Go on") && !strings.Contains(string(text), "second question") && !strings.Contains(string(text), "Asked in the fork") {
					copied++
				}
			}
			if len(sessions) != 3 || copied != 1 {
				t.Errorf("of %d Claude sessions %d are the unused fork's", len(sessions), copied)
			}

			until(t, "what follows a reply is done", func() bool {
				return app.sql(t, "SELECT count(*) FROM orchestration_v2_effect_outbox WHERE status IN ('pending', 'running')") == "0"
			})
			// The OpenCode chat's checkpoints stay in the folder's git, and the new reply's follows on the last one.
			left := app.checkpoints(t)
			if !strings.HasPrefix(left, copies+"\n") {
				t.Errorf("the checkpoints were\n%s\nand are\n%s", copies, left)
			}
			after := app.sql(t, "SELECT ordinal_within_scope, status, json_extract(payload_json, '$.parentCheckpointId') LIKE '%:name:2' FROM orchestration_v2_projection_checkpoints WHERE thread_id = '"+ids["OpenCode chat"]+"' ORDER BY ordinal_within_scope DESC LIMIT 1")
			if after != "3|ready|1" {
				t.Errorf("the checkpoint of the new reply: %s", after)
			}
			ended := app.shown(t, h)
			h.run.Close()
			// This start writes down that the providers' processes are gone, which changes no chat.
			h = app.open(t)
			if now := app.shown(t, h); !reflect.DeepEqual(now, ended) {
				t.Errorf("after a restart the chats are\n%v\nand were\n%v", now, ended)
			}
			h.run.Close()
			atRest := app.sql(t, ".dump")
			app.open(t).run.Close()
			if app.sql(t, ".dump") != atRest {
				t.Error("the start after found something to repair")
			}
		})
	}
}
