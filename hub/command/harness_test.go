// The `intra` command's tests (scripts/hub-tests.sh): each function a test calls is one run of $INTRA_CLI_PROGRAM
// against a stand-in hub.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const browserSetName = "browser"

const generated = "../../contract/generated"

type address struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type route struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Access      string          `json:"access"`
	Agents      bool            `json:"agents"`
	Permission  string          `json:"permission"`
	Streams     bool            `json:"streams"`
	Input       json.RawMessage `json:"input,omitempty"`
}

type catalogue struct {
	Set         string  `json:"set"`
	Version     string  `json:"version"`
	Description string  `json:"description"`
	Routes      []route `json:"routes"`
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// heard is a request the stand-in hub got.
type heard struct{ Method, Path, Auth, App, Body string }

// standIn is a hub that says what a test tells it to.
type standIn struct {
	*httptest.Server
	mu     sync.Mutex
	heard  []heard
	sets   []catalogue
	answer func(h heard) (int, string)
}

func newHub(sets []catalogue, answer func(h heard) (int, string)) *standIn {
	hub := &standIn{sets: sets, answer: answer}
	hub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		all, _ := json.Marshal(r.Header)
		h := heard{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(all), string(body)}
		hub.mu.Lock()
		hub.heard = append(hub.heard, h)
		hub.mu.Unlock()
		if r.URL.Path == "/catalogue" {
			_ = json.NewEncoder(w).Encode(hub.sets)
			return
		}
		status, text := hub.answer(h)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}))
	return hub
}

func (s *standIn) at(path string) []heard {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []heard
	for _, h := range s.heard {
		if h.Path == path {
			out = append(out, h)
		}
	}
	return out
}

// root is a folder with that hub's address file, or without one.
func root(at *address) string {
	folder, err := os.MkdirTemp("", "intra-cli")
	must(err)
	if at != nil {
		writeAddress(folder, *at)
	}
	return folder
}

func writeAddress(folder string, at address) {
	raw, _ := json.Marshal(map[string]string{"url": at.URL, "token": at.Token})
	must(os.WriteFile(filepath.Join(folder, "hub"), raw, 0o600))
}

func command(folder string, args ...string) *exec.Cmd {
	program := os.Getenv("INTRA_CLI_PROGRAM")
	if program == "" {
		panic("INTRA_CLI_PROGRAM names no command")
	}
	cmd := exec.Command(program, args...)
	// The person's, also when the tests run in a chat.
	cmd.Env = append(os.Environ(), "INTRA_ROOT="+folder, "INTRA_MCP_BROWSER=", "INTRA_MCP_THREAD=")
	return cmd
}

func intra(folder, stdin string, args ...string) (stdout, stderr string, code int) {
	cmd := command(folder, args...)
	var out, bad bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &bad
	stop := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	defer stop.Stop()
	err := cmd.Run()
	if exit := (&exec.ExitError{}); err != nil && !errors.As(err, &exit) {
		panic(err)
	}
	return out.String(), bad.String(), cmd.ProcessState.ExitCode()
}

// once runs the command against one stand-in hub, and tears both down.
func once(at address, args ...string) (string, error) {
	folder := root(&at)
	defer os.RemoveAll(folder)
	stdout, stderr, code := intra(folder, "", args...)
	if code != 0 {
		_, why, _ := strings.Cut(strings.TrimSpace(stderr), ": ")
		return stdout, errors.New(why)
	}
	return stdout, nil
}

// result answers every call with that JSON, on one line as a hub does.
func result(raw string) func(heard) (int, string) {
	var line bytes.Buffer
	must(json.Compact(&line, []byte(raw)))
	return func(heard) (int, string) {
		return 200, `{"jsonrpc":"2.0","id":1,"result":` + line.String() + "}\n"
	}
}

func catalogues() ([]catalogue, error) {
	files, err := os.ReadDir(generated)
	if err != nil {
		return nil, err
	}
	var out []catalogue
	for _, file := range files {
		raw, err := os.ReadFile(filepath.Join(generated, file.Name(), "catalogue.json"))
		if err != nil {
			continue
		}
		var c catalogue
		must(json.Unmarshal(raw, &c))
		out = append(out, c)
	}
	return out, nil
}

func browserRoutesOf(sets []catalogue) []route {
	for _, c := range sets {
		if c.Set == browserSetName {
			return c.Routes
		}
	}
	return nil
}

func short(set, name string) string { return strings.TrimPrefix(name, set+".") }

// generatedBrowserRouteLines is what the command's help lists, of the contract it carries.
func generatedBrowserRouteLines([]route) []string {
	folder := root(nil)
	defer os.RemoveAll(folder)
	stdout, _, _ := intra(folder, "", "browser", "--help")
	_, list, _ := strings.Cut(stdout, "Every browser.* route")
	return strings.Split(strings.TrimRight(list, "\n"), "\n")[1:]
}

func formatSnapshotTree(raw json.RawMessage) string {
	hub := newHub(nil, result(string(raw)))
	defer hub.Close()
	stdout, err := once(address{hub.URL, "person"}, "browser", "snapshot", "--tab", "7")
	must(err)
	return stdout
}

func parseInput(r route, args []string) (map[string]any, error) {
	hub := newHub([]catalogue{{Set: "set", Routes: []route{r}}}, result("{}"))
	defer hub.Close()
	if _, err := once(address{hub.URL, "person"}, append([]string{"set", r.Name}, args...)...); err != nil {
		return nil, err
	}
	var sent struct{ Params map[string]any }
	must(json.Unmarshal([]byte(hub.at("/rpc")[0].Body), &sent))
	return sent.Params, nil
}

func pair(arguments []string, out io.Writer) error {
	return pairAt(out, address{"http://127.0.0.1:1", "person"}, arguments...)
}

func pairAt(out io.Writer, hub address, args ...string) error {
	said, err := once(hub, append([]string{"pair"}, args...)...)
	_, _ = io.WriteString(out, said)
	return err
}

func pairDevices(out io.Writer, hub address) error           { return pairAt(out, hub, "devices") }
func pairUnpair(out io.Writer, hub address, id string) error { return pairAt(out, hub, "unpair", id) }

// doorAnswers is a hub's MCP door: it mints the token "agent-<n>" and answers a message with its own id.
func doorAnswers(h heard) (int, string) {
	if h.Path == "/mcp/token" {
		if h.Method == http.MethodDelete {
			return 204, ""
		}
		return 200, `{"token":"agent-token","url":""}`
	}
	var asked struct{ ID json.RawMessage }
	_ = json.Unmarshal([]byte(h.Body), &asked)
	return 200, `{"jsonrpc":"2.0","id":` + string(asked.ID) + `,"result":{"tools":[],"instructions":"Read this."}}` + "\n"
}
