package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A plug-in's files as a page gets them, over a real connection: whole, in part, not again when it has them, and never
// from outside the plug-in's folder.
func TestAPluginsFilesOverHTTP(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins, ui := t.TempDir(), ""
	folder := filepath.Join(plugins, "demo")
	ui = filepath.Join(folder, "ui")
	// Larger than any socket's buffer, and no part of it like another.
	large := make([]byte, 5<<20+17)
	for i := range large {
		large[i] = byte(i ^ i>>8 ^ i>>16)
	}
	for name, body := range map[string][]byte{
		"plugin.json": []byte(`{"name":"Demo","version":"0.1.0","pages":{"Demo":"ui/index.html"}}`), "secret.txt": []byte("secret"),
		"ui/index.html": []byte("<!doctype html><head></head>demo"), "ui/film.mp4": large, "ui/empty.css": nil,
	} {
		at := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(folder, "secret.txt"), filepath.Join(ui, "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(folder, filepath.Join(ui, "out")); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: plugins, Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	ask := func(method, path string, header ...string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, run.URL+path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp, body
	}

	const film = "/files/demo/film.mp4"
	whole, body := ask("GET", film)
	if whole.StatusCode != 200 || !bytes.Equal(body, large) {
		t.Fatalf("the whole file: %d, %d bytes of %d", whole.StatusCode, len(body), len(large))
	}
	tag := whole.Header.Get("ETag")
	for _, one := range []struct {
		name, method, path string
		header             []string
		status             int
		want               []byte
		part               string
	}{
		{"its start", "GET", film, []string{"Range", "bytes=0-9"}, 206, large[:10], "bytes 0-9/5242897"},
		{"from its middle on", "GET", film, []string{"Range", "bytes=2000000-"}, 206, large[2000000:], "bytes 2000000-5242896/5242897"},
		{"its end", "GET", film, []string{"Range", "bytes=-5"}, 206, large[len(large)-5:], "bytes 5242892-5242896/5242897"},
		{"past its end", "GET", film, []string{"Range", "bytes=5242897-"}, 416, nil, "bytes */5242897"},
		{"a part of the same file", "GET", film, []string{"Range", "bytes=0-1", "If-Range", tag}, 206, large[:2], "bytes 0-1/5242897"},
		{"a part of an older file", "GET", film, []string{"Range", "bytes=0-1", "If-Range", `"old"`}, 200, large, ""},
		{"had already", "GET", film, []string{"If-None-Match", tag}, 304, nil, ""},
		{"its head", "HEAD", film, nil, 200, nil, ""},
		{"an empty one", "GET", "/files/demo/empty.css", nil, 200, nil, ""},
		{"a link out", "GET", "/files/demo/leak.txt", nil, 403, nil, ""},
		{"a folder that is a link out", "GET", "/files/demo/out/secret.txt", nil, 403, nil, ""},
		{"none there", "GET", "/files/demo/none.js", nil, 404, nil, ""},
		{"no such plug-in", "GET", "/files/other/index.html", nil, 404, nil, ""},
	} {
		resp, body := ask(one.method, one.path, one.header...)
		if resp.StatusCode != one.status || resp.StatusCode < 400 && !bytes.Equal(body, one.want) || resp.Header.Get("Content-Range") != one.part {
			t.Errorf("%s: %d, %d bytes, %q", one.name, resp.StatusCode, len(body), resp.Header.Get("Content-Range"))
		}
		if bytes.Contains(body, []byte("secret")) {
			t.Errorf("%s: the secret", one.name)
		}
		if one.name == "its head" && resp.ContentLength != int64(len(large)) {
			t.Errorf("its head says %d bytes", resp.ContentLength)
		}
	}

	body, _ = io.ReadAll(doorCall(t, run, "perf.routes", `{"set":"files"}`).Body)
	var told struct {
		Result struct {
			Routes []struct {
				Route                   string
				BudgetMs, Calls, Errors int
				BytesOut                int64
			}
		}
	}
	if _ = json.Unmarshal(body, &told); len(told.Result.Routes) != 1 || told.Result.Routes[0].Route != "files.get" || told.Result.Routes[0].BudgetMs != 50 ||
		told.Result.Routes[0].Calls != 14 || told.Result.Routes[0].Errors != 5 || told.Result.Routes[0].BytesOut < 2*int64(len(large)) {
		t.Errorf("perf.routes of the files: %s", body)
	}

	// As written on the wire: a client would tidy these first.
	for _, path := range []string{"/files/demo/../secret.txt", "/files/demo/%2e%2e/secret.txt", "/files/demo/..%2fsecret.txt", "/files/demo/..%5csecret.txt", "//files/demo/../secret.txt", film} {
		conn, err := net.Dial("tcp", strings.TrimPrefix(run.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: "+strings.TrimPrefix(run.URL, "http://")+"\r\nConnection: close\r\n\r\n")
		answer, _ := io.ReadAll(conn)
		conn.Close()
		if path == film {
			if !bytes.HasSuffix(answer, large) {
				t.Errorf("the file before a close: %d bytes", len(answer))
			}
			continue
		}
		if bytes.HasPrefix(answer, []byte("HTTP/1.1 200")) || bytes.Contains(answer, []byte("\r\n\r\nsecret")) {
			t.Errorf("%s: %.60q", path, answer)
		}
	}
}
