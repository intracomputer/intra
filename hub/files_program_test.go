package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// files@0 as a screen sees it: the real hub, the real files program and a temp folder. Threads
// come from a scripted program that only answers threads.list, so no engine is started.

const scriptedThreads = `import http from "node:http";
import { appendFileSync, readFileSync } from "node:fs";
const at = (name) => new URL(name, import.meta.url);
const version = JSON.parse(readFileSync(at("version.json"), "utf8"));
http.createServer((request, response) => {
  let body = "";
  request.on("data", (chunk) => (body += chunk));
  request.on("end", () => {
    const call = JSON.parse(body);
    // One who follows the list is told of each change, and asks again when this one, which tells none, ends: no question.
    appendFileSync(at("asked.txt"), call.method + (call.params?.watch ? " watch" : "") + "\n");
    const result =
      call.method === "program.routes"
        ? { sets: [{ set: "providers", version, routes: ["threads.list", "threads.archive", "threads.delete", "threads.stop"] }] }
        : call.method === "threads.delete" ? { deleted: true, threadIds: [call.params.threadId] }
        : call.method !== "threads.list" ? {} : { sequence: 1, threads: JSON.parse(readFileSync(at("threads.json"), "utf8")) };
    response.end(JSON.stringify({ jsonrpc: "2.0", id: call.id, result }));
  });
}).listen(process.env.INTRA_SOCKET);
`

type filesHub struct {
	t       *testing.T
	run     *Running
	threads string
	folders []string
}

// standInAgents writes a plug-in in `folder` that stands in for Agents: it serves providers@0 with the chats of its threads.json, none at first.
func standInAgents(t *testing.T, folder string) {
	t.Helper()
	repo, _ := filepath.Abs("..")
	var catalogue struct {
		Version string `json:"version"`
	}
	raw, err := os.ReadFile(filepath.Join(repo, "contract/generated/providers/catalogue.json"))
	if err != nil || json.Unmarshal(raw, &catalogue) != nil {
		t.Fatalf("providers catalogue: %v", err)
	}
	version, _ := json.Marshal(catalogue.Version)
	writeTree(t, folder, map[string]string{
		"plugin.json":  `{"name":"Threads","version":"0.1.0","provides":["providers@0"],"programs":{"routes":{"command":["node","program.mjs"]}}}`,
		"program.mjs":  scriptedThreads,
		"version.json": string(version),
		"threads.json": "[]",
	})
}

func startFilesHub(t *testing.T, env map[string][]string) *filesHub {
	t.Helper()
	repo, _ := filepath.Abs("..")
	plugins := filepath.Join(t.TempDir(), "plugins")
	threads := filepath.Join(plugins, "threads")
	standInAgents(t, threads)
	if err := os.Symlink(filepath.Join(repo, "plugins/files"), filepath.Join(plugins, "files")); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      lineLog{t},
		Env:      env,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return &filesHub{t: t, run: run, threads: filepath.Join(threads, "threads.json")}
}

// thread gives the folder a thread of its own and returns its id.
func (h *filesHub) thread(cwd string) string {
	h.t.Helper()
	h.folders = append(h.folders, cwd)
	rows := []map[string]any{}
	for i, folder := range h.folders {
		rows = append(rows, map[string]any{
			"id": fmt.Sprintf("thread-%d", i), "title": "Files", "provider": "mock", "model": "mock",
			"cwd": folder, "status": "idle", "latestRunId": nil, "archived": false,
			"createdAt": "2026-01-01T00:00:00Z", "updatedAt": "2026-01-01T00:00:00Z",
		})
	}
	raw, _ := json.Marshal(rows)
	if err := os.WriteFile(h.threads, raw, 0o644); err != nil {
		h.t.Fatal(err)
	}
	return fmt.Sprintf("thread-%d", len(h.folders)-1)
}

type rpcFailure = struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (h *filesHub) raw(method, params string) (json.RawMessage, *rpcFailure) {
	h.t.Helper()
	return contractCaller(h.t, h.run)(h.run.Person, method, params)
}

func (h *filesHub) must(method, params string) json.RawMessage {
	h.t.Helper()
	out, rerr := h.raw(method, params)
	if rerr != nil {
		h.t.Fatalf("%s %s: %+v", method, params, rerr)
	}
	return out
}

func (h *filesHub) mustErr(method, params string) (int, string) {
	h.t.Helper()
	out, rerr := h.raw(method, params)
	if rerr == nil {
		h.t.Fatalf("%s %s: want an error, got %s", method, params, out)
	}
	return rerr.Code, rerr.Message
}

func args(pairs ...any) string {
	m := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i].(string)] = pairs[i+1]
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

type filesPage struct {
	CheckoutId           string `json:"checkoutId"`
	MutationCapabilities struct {
		MoveEntry   bool `json:"moveEntry"`
		DeleteEntry bool `json:"deleteEntry"`
		CreateEntry bool `json:"createEntry"`
	} `json:"mutationCapabilities"`
	Entries []struct {
		MutationRevision string `json:"mutationRevision"`
		Path             string `json:"path"`
		Name             string `json:"name"`
		Kind             string `json:"kind"`
		Size             int64  `json:"size"`
		Ignored          bool   `json:"ignored"`
		ReadOnly         bool   `json:"readOnly"`
	} `json:"entries"`
	Truncated bool `json:"truncated"`
}

func listFiles(t *testing.T, h *filesHub, threadID, dir string, includeIgnored bool) filesPage {
	t.Helper()
	params, _ := json.Marshal(map[string]any{
		"threadId": threadID, "path": dir, "includeIgnored": includeIgnored,
	})
	out := h.must("files.list", string(params))
	var page filesPage
	if err := json.Unmarshal(out, &page); err != nil {
		t.Fatalf("files.list: %s (%v)", out, err)
	}
	return page
}

func TestFilesRoutes(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{
		".gitignore":   "build/\n*.log\n",
		"a.txt":        "one\n",
		"src/in.txt":   "needle here\nsecond needle\n",
		"build/out.js": "built\nignored needle\n",
		"debug.log":    "noisy\n",
		"crlf.txt":     "one\r\ntwo\r\n",
	})
	gitRun(t, folder, "init", "-q", "-b", "main")
	gitRun(t, folder, "config", "user.name", "Files Test")
	gitRun(t, folder, "config", "user.email", "files@test.local")
	gitRun(t, folder, "add", "-A")
	gitRun(t, folder, "commit", "-qm", "base")
	if err := os.WriteFile(filepath.Join(folder, "bin.dat"), []byte{1, 0, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	threadID := h.thread(folder)
	threadParam, _ := json.Marshal(threadID)

	// Listing: folders first, ignored left out unless asked, with mutation
	// metadata the create/move/delete routes need.
	page := listFiles(t, h, threadID, "", false)
	if page.CheckoutId == "" || !page.MutationCapabilities.MoveEntry || !page.MutationCapabilities.DeleteEntry || !page.MutationCapabilities.CreateEntry {
		t.Fatalf("files.list root: %+v", page)
	}
	names := map[string]bool{}
	for _, e := range page.Entries {
		names[e.Name] = true
		if !strings.Contains(e.Path, e.Name) || e.Kind == "" {
			t.Fatalf("entry without path/kind: %+v", e)
		}
	}
	if !names["src"] || !names["a.txt"] || !names[".gitignore"] || names["build"] || names["debug.log"] {
		t.Fatalf("files.list entries: %+v (want src, a.txt, .gitignore; no ignored entries)", page.Entries)
	}
	ignored := listFiles(t, h, threadID, "", true)
	ignoredNames := map[string]bool{}
	for _, e := range ignored.Entries {
		if e.Ignored {
			ignoredNames[e.Name] = true
		}
	}
	if !ignoredNames["build"] || !ignoredNames["debug.log"] {
		t.Fatalf("files.list includeIgnored: %+v", ignored.Entries)
	}
	sub := listFiles(t, h, threadID, "src", false)
	if len(sub.Entries) != 1 || sub.Entries[0].Path != "src/in.txt" {
		t.Fatalf("files.list src: %+v", sub.Entries)
	}
	if code, _ := h.mustErr("files.list", fmt.Sprintf(`{"threadId":%s,"path":"../x"}`, threadParam)); code != invalidParams {
		t.Fatalf("files.list escape: code %d, want %d", code, invalidParams)
	}

	// Reading gives the full file metadata, including encoding and line ending.
	out := h.must("files.read", fmt.Sprintf(`{"threadId":%s,"path":"a.txt"}`, threadParam))
	var readA struct {
		CheckoutId  string  `json:"checkoutId"`
		Path        string  `json:"path"`
		Text        *string `json:"text"`
		ContentHash string  `json:"contentHash"`
		Size        int64   `json:"size"`
		Encoding    string  `json:"encoding"`
		LineEnding  string  `json:"lineEnding"`
		ReadOnly    *string `json:"readOnlyReason"`
		Truncated   bool    `json:"truncated"`
	}
	if err := json.Unmarshal(out, &readA); err != nil {
		t.Fatalf("files.read: %s (%v)", out, err)
	}
	if readA.Text == nil || *readA.Text != "one\n" || readA.ContentHash == "" || readA.Encoding != "utf8" || readA.LineEnding != "lf" || readA.ReadOnly != nil || readA.CheckoutId == "" {
		t.Fatalf("files.read a.txt: %s", out)
	}
	crlfOut := h.must("files.read", fmt.Sprintf(`{"threadId":%s,"path":"crlf.txt"}`, threadParam))
	var readCRLF struct {
		Text        *string `json:"text"`
		ContentHash string  `json:"contentHash"`
		LineEnding  string  `json:"lineEnding"`
		Encoding    string  `json:"encoding"`
	}
	if err := json.Unmarshal(crlfOut, &readCRLF); err != nil || readCRLF.Text == nil || *readCRLF.Text != "one\ntwo\n" || readCRLF.LineEnding != "crlf" {
		t.Fatalf("files.read crlf: %s (%v)", crlfOut, err)
	}
	binOut := h.must("files.read", fmt.Sprintf(`{"threadId":%s,"path":"bin.dat"}`, threadParam))
	var readBin struct {
		Text     *string `json:"text"`
		Encoding string  `json:"encoding"`
		ReadOnly *string `json:"readOnlyReason"`
	}
	if err := json.Unmarshal(binOut, &readBin); err != nil || readBin.Text != nil || readBin.Encoding != "binary" || readBin.ReadOnly == nil || *readBin.ReadOnly != "binary" {
		t.Fatalf("files.read binary: %s (%v)", binOut, err)
	}

	// Saving is hash-checked and keeps the file's encoding and line ending.
	writeParams, _ := json.Marshal(map[string]any{
		"threadId": threadID, "path": "crlf.txt", "text": "one\ntwo\nthree\n",
		"expectedContentHash": readCRLF.ContentHash, "expectedCheckoutId": readA.CheckoutId,
		"encoding": "utf8", "lineEnding": "crlf",
	})
	writtenOut := h.must("files.write", string(writeParams))
	var written struct {
		Status string `json:"status"`
		File   struct {
			Path        string `json:"path"`
			ContentHash string `json:"contentHash"`
			Size        int64  `json:"size"`
		} `json:"file"`
	}
	if err := json.Unmarshal(writtenOut, &written); err != nil || written.Status != "written" || written.File.ContentHash == "" {
		t.Fatalf("files.write: %s (%v)", writtenOut, err)
	}
	onDisk, _ := os.ReadFile(filepath.Join(folder, "crlf.txt"))
	if string(onDisk) != "one\r\ntwo\r\nthree\r\n" {
		t.Fatalf("crlf file after save: %q", onDisk)
	}

	// A stale hash conflicts; a deleted file reports deleted instead of overwriting.
	writeParams, _ = json.Marshal(map[string]any{
		"threadId": threadID, "path": "a.txt", "text": "mine\n",
		"expectedContentHash": readA.ContentHash, "expectedCheckoutId": readA.CheckoutId,
	})
	if err := os.WriteFile(filepath.Join(folder, "a.txt"), []byte("disk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflictOut := h.must("files.write", string(writeParams))
	var conflict struct {
		Status             string `json:"status"`
		Reason             string `json:"reason"`
		CurrentContentHash string `json:"currentContentHash"`
	}
	if err := json.Unmarshal(conflictOut, &conflict); err != nil || conflict.Status != "conflict" || conflict.Reason != "changed" || conflict.CurrentContentHash == "" {
		t.Fatalf("files.write conflict: %s (%v)", conflictOut, err)
	}
	if err := os.Remove(filepath.Join(folder, "a.txt")); err != nil {
		t.Fatal(err)
	}
	deletedOut := h.must("files.write", string(writeParams))
	var deleted struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(deletedOut, &deleted); err != nil || deleted.Status != "conflict" || deleted.Reason != "deleted" {
		t.Fatalf("files.write deleted: %s (%v)", deletedOut, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("a deleted file was recreated by a conflict: %v", err)
	}

	// Creating, moving and deleting are revision-checked.
	create := func(path, kind string) map[string]any {
		params, _ := json.Marshal(map[string]any{
			"threadId": threadID, "path": path, "kind": kind, "expectedCheckoutId": readA.CheckoutId,
		})
		var out struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		}
		raw := h.must("files.create", string(params))
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("files.create: %s (%v)", raw, err)
		}
		if out.Status != "applied" {
			t.Fatalf("files.create %s: %s", path, raw)
		}
		return map[string]any{}
	}
	create("made.txt", "file")
	create("newdir", "directory")
	existsParams, _ := json.Marshal(map[string]any{
		"threadId": threadID, "path": "made.txt", "kind": "file", "expectedCheckoutId": page.CheckoutId,
	})
	var existsOut struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(h.must("files.create", string(existsParams)), &existsOut); err != nil || existsOut.Status != "rejected" || existsOut.Reason != "destinationExists" {
		t.Fatalf("files.create existing: %+v (%v)", existsOut, err)
	}
	page = listFiles(t, h, threadID, "", false)
	var madeRev string
	for _, e := range page.Entries {
		if e.Path == "made.txt" {
			madeRev = e.MutationRevision
		}
	}
	if madeRev == "" {
		t.Fatalf("made.txt has no mutation revision: %+v", page.Entries)
	}
	moveParams, _ := json.Marshal(map[string]any{
		"threadId": threadID, "sourcePath": "made.txt", "destinationPath": "newdir/moved.txt",
		"expectedCheckoutId": page.CheckoutId, "expectedSourceRevision": madeRev, "expectedKind": "file",
	})
	var moveOut struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(h.must("files.move", string(moveParams)), &moveOut); err != nil || moveOut.Status != "applied" {
		t.Fatalf("files.move: %+v (%v)", moveOut, err)
	}
	moved := listFiles(t, h, threadID, "newdir", false)
	if len(moved.Entries) != 1 || moved.Entries[0].Path != "newdir/moved.txt" {
		t.Fatalf("files.list newdir after move: %+v", moved.Entries)
	}
	deleteParams, _ := json.Marshal(map[string]any{
		"threadId": threadID, "path": "newdir/moved.txt", "expectedCheckoutId": page.CheckoutId,
		"expectedSourceRevision": moved.Entries[0].MutationRevision, "expectedKind": "file", "recursive": false,
	})
	var deleteOut struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(h.must("files.delete", string(deleteParams)), &deleteOut); err != nil || deleteOut.Status != "applied" {
		t.Fatalf("files.delete file: %+v (%v)", deleteOut, err)
	}
	dirPage := listFiles(t, h, threadID, "", false)
	var dirRev string
	for _, e := range dirPage.Entries {
		if e.Path == "newdir" {
			dirRev = e.MutationRevision
		}
	}
	deleteDir, _ := json.Marshal(map[string]any{
		"threadId": threadID, "path": "newdir", "expectedCheckoutId": dirPage.CheckoutId,
		"expectedSourceRevision": dirRev, "expectedKind": "directory", "recursive": true,
	})
	if err := json.Unmarshal(h.must("files.delete", string(deleteDir)), &deleteOut); err != nil || deleteOut.Status != "applied" {
		t.Fatalf("files.delete directory: %+v (%v)", deleteOut, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "newdir")); !os.IsNotExist(err) {
		t.Fatalf("newdir still exists: %v", err)
	}

	// Name search keeps to .gitignore.
	searchOut := []byte(searched(t, h, fmt.Sprintf(`{"threadId":%s,"query":"in.txt"}`, threadParam)))
	var search struct {
		Matches []struct {
			Path string `json:"path"`
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(searchOut, &search); err != nil {
		t.Fatalf("files.search: %s (%v)", searchOut, err)
	}
	foundIn := false
	for _, m := range search.Matches {
		if m.Path == "src/in.txt" {
			foundIn = true
		}
	}
	if !foundIn {
		t.Fatalf("files.search in.txt: %s", searchOut)
	}

	// Watching sends a baseline (resync) frame, then sequenced change frames.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 11, "method": "files.watch", "params": map[string]any{"threadId": threadID, "watch": true}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	type frame struct {
		Sequence       int64 `json:"sequence"`
		ResyncRequired bool  `json:"resyncRequired"`
		Changes        []struct {
			Kind string `json:"kind"`
			Path string `json:"path"`
		} `json:"changes"`
	}
	readEvent := func() (string, frame) {
		t.Helper()
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				t.Fatalf("files.watch read: %v", err)
			}
			t.Logf("watch line: %s", strings.TrimSpace(string(line)))
			var msg struct {
				Method string `json:"method"`
				Params struct {
					Event string          `json:"event"`
					Data  json.RawMessage `json:"data"`
				} `json:"params"`
			}
			if json.Unmarshal(line, &msg) == nil && msg.Method == "event" {
				var f frame
				if err := json.Unmarshal(msg.Params.Data, &f); err != nil {
					t.Fatalf("files.watch frame: %s (%v)", line, err)
				}
				return msg.Params.Event, f
			}
		}
	}
	event, first := readEvent()
	if event != "snapshot" || !first.ResyncRequired || first.Sequence < 0 {
		t.Fatalf("files.watch first event: %s %+v", event, first)
	}
	if err := os.WriteFile(filepath.Join(folder, "watched.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed := false
	var lastSeq int64 = first.Sequence
	for !changed {
		event, f := readEvent()
		if event != "files.changed" || f.Sequence <= lastSeq {
			t.Fatalf("files.watch change: %s %+v (last %d)", event, f, lastSeq)
		}
		lastSeq = f.Sequence
		for _, c := range f.Changes {
			if c.Path == "watched.txt" {
				changed = true
			}
		}
	}
}

func TestFilesWatchTellsOfACommitInAWorktree(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "one")
	folder := filepath.Join(t.TempDir(), "tree")
	gitRun(t, repo, "worktree", "add", "-q", folder)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "files.watch", "params": map[string]any{"threadId": h.thread(folder), "watch": true}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	frameOf := func(event string) {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("no %s frame: %v", event, err)
			}
			if strings.Contains(line, `"`+event+`"`) {
				return
			}
		}
	}
	frameOf("snapshot")
	time.Sleep(time.Second)
	gitRun(t, folder, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "two")
	frameOf("files.changed")
}

func TestFilesStayInTheThreadsOwnFolder(t *testing.T) {
	h := startFilesHub(t, nil)
	multi := t.TempDir()
	writeTree(t, multi, map[string]string{"api/a.txt": "a\n", "web/b.txt": "b\n"})
	for _, repo := range []string{"api", "web"} {
		gitRun(t, filepath.Join(multi, repo), "init", "-q")
	}
	threadID := h.thread(multi)
	page := listFiles(t, h, threadID, "", false)
	params, _ := json.Marshal(map[string]any{
		"threadId": threadID, "path": "plan.md", "kind": "file", "expectedCheckoutId": page.CheckoutId,
	})
	h.must("files.create", string(params))
	if _, err := os.Stat(filepath.Join(multi, "plan.md")); err != nil {
		t.Fatalf("a multi-repo thread saved elsewhere: %v", err)
	}

	gone := filepath.Join(t.TempDir(), "worktree")
	writeTree(t, gone, map[string]string{"a.txt": "a\n"})
	removed := h.thread(gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	listParams, _ := json.Marshal(map[string]any{"threadId": removed})
	_, message := h.mustErr("files.list", string(listParams))
	if !strings.Contains(message, "folder") {
		t.Fatalf("a removed worktree did not say why: %q", message)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatalf("the removed folder came back: %v", err)
	}
}

func TestFilesRefuseWhatLeavesTheThreadsFolder(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"other/x.txt": "needle outside\n", "sub/y.txt": "needle inside\n"})
	gitRun(t, repo, "init", "-q")
	sub := filepath.Join(repo, "sub")
	for link, to := range map[string]string{"out": filepath.Join(repo, "other"), "leak.txt": filepath.Join(repo, "other/x.txt")} {
		if err := os.Symlink(to, filepath.Join(sub, link)); err != nil {
			t.Fatal(err)
		}
	}
	id := h.thread(sub)

	page := listFiles(t, h, id, "", false)
	names := []string{}
	for _, e := range page.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "leak.txt,out,y.txt" {
		t.Fatalf("a thread in repo/sub listed %v, want its own folder only", names)
	}
	if out := string(h.must("files.read", args("threadId", id, "path", "y.txt"))); !strings.Contains(out, "needle inside") {
		t.Fatalf("files.read y.txt: %s", out)
	}
	for _, path := range []string{"../other/x.txt", filepath.Join(repo, "other/x.txt"), "out/x.txt", "leak.txt", ".git/config"} {
		code, message := h.mustErr("files.read", args("threadId", id, "path", path))
		if code != invalidParams {
			t.Fatalf("files.read %s: %d %s", path, code, message)
		}
	}
	for _, path := range []string{"..", "out", "../other"} {
		h.mustErr("files.list", args("threadId", id, "path", path))
	}
	create := args("threadId", id, "path", "out/made.txt", "kind", "file", "expectedCheckoutId", page.CheckoutId)
	if out := string(h.must("files.create", create)); !strings.Contains(out, "rejected") {
		t.Fatalf("files.create through a link: %s", out)
	}
	if _, err := os.Stat(filepath.Join(repo, "other/made.txt")); !os.IsNotExist(err) {
		t.Fatal("files.create wrote through a link")
	}
	listed := string(h.must("projects.files", args("cwd", sub, "query", "")))
	if !strings.Contains(listed, `"name":"y.txt"`) || strings.Contains(listed, "leak.txt") || strings.Contains(listed, `"name":"out"`) {
		t.Fatalf("projects.files: %s", listed)
	}
	stale := args("threadId", id, "path", "y.txt", "text", "z\n", "expectedContentHash", "0", "expectedCheckoutId", "folder-old")
	if _, message := h.mustErr("files.write", stale); !strings.Contains(message, "folder changed") {
		t.Fatalf("a save against another folder: %s", message)
	}
}

func TestFilesSayWhyAFileHasNoText(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{
		"long.txt":  strings.Repeat("a\n", 600_000),
		"huge.txt":  strings.Repeat("a\n", 4_200_000),
		"mixed.txt": "a\r\nb\n",
		"latin.txt": "caf\xe9\n",
	})
	id := h.thread(folder)
	for path, want := range map[string]string{
		"long.txt":  `"readOnlyReason":"tooLarge"`,
		"huge.txt":  `"truncated":true`,
		"mixed.txt": `"readOnlyReason":"mixedLineEndings"`,
		"latin.txt": `"readOnlyReason":"unsupportedEncoding"`,
	} {
		out := string(h.must("files.read", args("threadId", id, "path", path)))
		if !strings.Contains(out, want) {
			t.Fatalf("files.read %s: want %s in %.300s", path, want, out)
		}
	}
}

func TestFilesSearchFollowsTheDisk(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{"old/alpha.txt": "a\n"})
	gitRun(t, folder, "init", "-q")
	id := h.thread(folder)
	has := func(query, path string) bool {
		out := searched(t, h, args("threadId", id, "query", query))
		return strings.Contains(out, `"path":"`+path+`"`)
	}
	if !has("alpha", "old/alpha.txt") {
		t.Fatal("files.search did not find alpha")
	}
	writeTree(t, folder, map[string]string{"new/deep/beta.txt": "b\n"})
	eventually(t, "a new file is found", func() bool { return has("beta", "new/deep/beta.txt") })
	if err := os.Rename(filepath.Join(folder, "old"), filepath.Join(folder, "moved")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a moved folder is found where it went", func() bool {
		return has("alpha", "moved/alpha.txt") && !has("alpha", "old/alpha.txt")
	})
	writeTree(t, folder, map[string]string{".gitignore": "new/\n"})
	eventually(t, "a new ignore rule hides what it names", func() bool { return !has("beta", "new/deep/beta.txt") })
	all := searched(t, h, args("threadId", id, "query", "beta", "includeIgnored", true))
	if !strings.Contains(all, "new/deep/beta.txt") {
		t.Fatalf("includeIgnored: %s", all)
	}
}

func TestFilesSearchHomeFindsFoldersByName(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		"Development/intra-home-search/.git/HEAD": "ref\n",
		"Library/intra-home-search/a":             "a\n",
		"node_modules/intra-home-search/a":        "a\n",
	})
	h := startFilesHub(t, map[string][]string{"files": {"HOME=" + home}})
	var out string
	eventually(t, "the home folders are walked", func() bool {
		out = string(h.must("files.search-home", `{"query":"intra-home-search"}`))
		return strings.Contains(out, `"indexing":false`)
	})
	want := `{"matches":[{"path":"` + home + `/Development/intra-home-search","relative":"Development/intra-home-search","isRepo":true}],"indexing":false}`
	if out != want {
		t.Fatalf("files.search-home: %s, want %s", out, want)
	}
}

// A save keeps what the file carried: its other names, its extended attributes and its mode. One that nobody may write
// opens as such and is refused.
func TestASaveKeepsWhatTheFileCarried(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{"linked.txt": "one long line\n", "marked.sh": "one\n", "locked.txt": "one\n"})
	at := func(name string) string { return filepath.Join(folder, name) }
	if err := os.Link(at("linked.txt"), at("other.txt")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("xattr", "-w", "com.example.mark", "kept", at("marked.sh")).CombinedOutput(); err != nil {
		t.Fatalf("xattr: %s", out)
	}
	if os.Chmod(at("marked.sh"), 0o755) != nil || os.Chmod(at("locked.txt"), 0o444) != nil {
		t.Fatal("chmod")
	}
	thread := h.thread(folder)
	save := func(name string) (string, string) {
		var read struct {
			CheckoutId, ContentHash string
			ReadOnlyReason          *string
		}
		if err := json.Unmarshal(h.must("files.read", args("threadId", thread, "path", name)), &read); err != nil {
			t.Fatal(err)
		}
		ask := args("threadId", thread, "path", name, "text", "two\n", "expectedContentHash", read.ContentHash, "expectedCheckoutId", read.CheckoutId)
		if read.ReadOnlyReason != nil {
			_, message := h.mustErr("files.write", ask)
			return *read.ReadOnlyReason, message
		}
		return "", string(h.must("files.write", ask))
	}
	for _, name := range []string{"linked.txt", "marked.sh"} {
		if why, said := save(name); why != "" || !strings.Contains(said, `"written"`) {
			t.Fatalf("saving %s: %s %s", name, why, said)
		}
	}
	if got, _ := os.ReadFile(at("other.txt")); string(got) != "two\n" {
		t.Errorf("the file's other name holds %q", got)
	}
	if got, err := exec.Command("xattr", "-p", "com.example.mark", at("marked.sh")).Output(); err != nil || strings.TrimSpace(string(got)) != "kept" {
		t.Errorf("the attribute after a save: %q %v", got, err)
	}
	if info, err := os.Stat(at("marked.sh")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the mode after a save: %v %v", info, err)
	}
	if why, said := save("locked.txt"); why != "permissionDenied" || !strings.Contains(said, "read-only") {
		t.Errorf("a file nobody may write: %q %q", why, said)
	}
	if got, _ := os.ReadFile(at("locked.txt")); string(got) != "one\n" {
		t.Errorf("a file nobody may write now holds %q", got)
	}
	if left, _ := filepath.Glob(at(".intra-save-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}
