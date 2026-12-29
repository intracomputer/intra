// The hub's own tests on a hub binary (scripts/hub-tests.sh): Start starts $INTRA_TEST_HUB, and what a test asks of a
// running hub's insides goes to it as one JSON line on its stdin, one back (hub/blood/test-hub).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type Config struct {
	Listen, Contract, Root, Plugins, Deliveries, Path, Backups string
	RemoteListen, RemoteDefault                                string
	Env                                                        map[string][]string
	Limits                                                     Limits
	Log                                                        io.Writer `json:"-"`
}

// Limits are how long the hub waits for a program, in ms; 0 is its own.
type Limits struct{ IdleMs, StartMs, AnswerMs, StopMs, ShellMs int }

var ErrRunning = errors.New("another hub is running on this root")

type Running struct {
	URL, RemoteURL, Person string
	Hub                    *Hub
	Programs               *hubPrograms
	book                   *hubBook
	remote                 *remoteDoor
	root                   string
	line                   *hubLine
}

// line is the hub process and its control line.
type hubLine struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	gone bool
}

type hubAsk map[string]any

func (l *hubLine) tell(question hubAsk, into any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gone {
		return errors.New("the hub is closed")
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return err
	}
	if _, err := l.in.Write(append(raw, '\n')); err != nil {
		return err
	}
	return l.hear(into)
}

func (l *hubLine) hear(into any) error {
	raw, err := l.out.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("the hub said nothing: %w", err)
	}
	var refused struct {
		Error   string
		Running bool
	}
	if err := json.Unmarshal(raw, &refused); err != nil {
		return fmt.Errorf("%w: %s", err, raw)
	}
	switch {
	case refused.Running:
		return ErrRunning
	case refused.Error != "":
		return errors.New(refused.Error)
	case into == nil:
		return nil
	}
	return json.Unmarshal(raw, into)
}

func Start(_ context.Context, cfg Config) (*Running, error) {
	if err := programsAreThere(cfg.Plugins); err != nil {
		return nil, err
	}
	program := os.Getenv("INTRA_TEST_HUB")
	if program == "" {
		return nil, errors.New("INTRA_TEST_HUB names no hub")
	}
	cmd := exec.Command(program)
	cmd.Stderr = cfg.Log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 3 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	l := &hubLine{cmd: cmd, in: in, out: bufio.NewReaderSize(out, 1<<20)}
	run := &Running{root: cfg.Root, line: l, Hub: &Hub{line: l}, Programs: &hubPrograms{l}, book: &hubBook{l}}
	var ready struct{ URL, RemoteURL, Person, Print string }
	if err := l.tell(hubAsk{"Config": cfg}, &ready); err != nil {
		l.end()
		return nil, err
	}
	run.URL, run.RemoteURL, run.Person = ready.URL, ready.RemoteURL, ready.Person
	run.Hub.Remote = &remoteDoor{line: l, print: ready.Print}
	run.remote = run.Hub.Remote
	if cfg.Contract != "" {
		if run.Hub.Registry, _, err = LoadRegistry(cfg.Contract); err != nil {
			run.Close()
			return nil, err
		}
	}
	// Its files are read at each call by both, so the test may look at them beside the hub.
	return run, nil
}

// programsAreThere refuses a stand-in plug-in whose program is on no Mac: the hub starts it again and again, and whoever asks it waits
// out each rest (#2820, one test took 12 minutes so).
func programsAreThere(plugins string) error {
	manifests, _ := filepath.Glob(filepath.Join(plugins, "*", "plugin.json"))
	for _, path := range manifests {
		var manifest struct {
			Programs map[string]struct{ Command []string }
		}
		raw, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(raw, &manifest) != nil {
			continue
		}
		for _, one := range manifest.Programs {
			if len(one.Command) > 0 && strings.HasPrefix(one.Command[0], "/") {
				if _, err := os.Stat(one.Command[0]); err != nil {
					return fmt.Errorf("%s names a program that is not there: %w", path, err)
				}
			}
		}
	}
	return nil
}

// end waits for the hub's process, and ends it when it does not.
func (l *hubLine) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gone {
		return
	}
	l.gone = true
	_ = l.in.Close()
	late := time.AfterFunc(30*time.Second, func() { _ = syscall.Kill(-l.cmd.Process.Pid, syscall.SIGKILL) })
	_, _ = io.Copy(io.Discard, l.out)
	_ = l.cmd.Wait()
	late.Stop()
}

func (r *Running) Close() { r.line.end() }

type hubBook struct{ line *hubLine }

func (b *hubBook) issue(question hubAsk) (string, error) {
	question["op"] = "issue"
	var got struct{ Token string }
	err := b.line.tell(question, &got)
	return got.Token, err
}

func (b *hubBook) agent(question hubAsk) string {
	token, err := b.issue(question)
	if err != nil {
		panic(err)
	}
	return token
}

func (b *hubBook) Issue(plugin string) (string, error)   { return b.issue(hubAsk{"plugin": plugin}) }
func (b *hubBook) IssueAgent() string                    { return b.agent(hubAsk{}) }
func (b *hubBook) IssueBrowserAgent() string             { return b.agent(hubAsk{"on": true}) }
func (b *hubBook) IssueThreadAgent(thread string) string { return b.agent(hubAsk{"thread": thread}) }
func (b *hubBook) Declare(m Manifest) error {
	return b.line.tell(hubAsk{"op": "declare", "manifest": m}, nil)
}
func (b *hubBook) Grant(plugin string, permissions ...string) error {
	return b.line.tell(hubAsk{"op": "grant", "plugin": plugin, "permissions": permissions}, nil)
}
func (b *hubBook) Granted(plugin string) []string {
	var got struct{ Permissions []string }
	if err := b.line.tell(hubAsk{"op": "granted", "plugin": plugin}, &got); err != nil {
		panic(err)
	}
	return got.Permissions
}
func (b *hubBook) Holder(token string) (Holder, error) {
	var got struct{ Holder Holder }
	err := b.line.tell(hubAsk{"op": "holder", "token": token}, &got)
	return got.Holder, err
}

type hubPrograms struct{ line *hubLine }

type servedProgram struct {
	programs     *hubPrograms
	Plugin, Kind string
	Up           bool
	Restarts     int
	Pid          int      `json:"pid"`
	Refusals     []string `json:"refused"`
}

func (p *hubPrograms) Stats() []*servedProgram {
	var got struct{ Programs []*servedProgram }
	if err := p.line.tell(hubAsk{"op": "programs"}, &got); err != nil {
		panic(err)
	}
	for _, one := range got.Programs {
		one.programs = p
	}
	return got.Programs
}

func (p *hubPrograms) Program(plugin, kind string) *servedProgram {
	for _, one := range p.Stats() {
		if one.Plugin == plugin && one.Kind == kind {
			return one
		}
	}
	return nil
}

func (p *servedProgram) PID() int {
	if now := p.programs.Program(p.Plugin, p.Kind); now != nil {
		return now.Pid
	}
	return 0
}

func (p *servedProgram) Refused() []string { return p.Refusals }

func (p *hubPrograms) Lookup(route string) (struct{ Program *servedProgram }, bool) {
	var got struct{ Plugin string }
	err := p.line.tell(hubAsk{"op": "lookup", "route": route}, &got)
	return struct{ Program *servedProgram }{&servedProgram{programs: p, Plugin: got.Plugin, Kind: "routes"}}, err == nil && got.Plugin != ""
}

func (p *hubPrograms) Providers(set string) []string {
	var got struct{ Providers []string }
	if err := p.line.tell(hubAsk{"op": "providers", "route": set}, &got); err != nil {
		panic(err)
	}
	return got.Providers
}

func (p *hubPrograms) Remove(plugin string) {
	if err := p.line.tell(hubAsk{"op": "remove", "plugin": plugin}, nil); err != nil {
		panic(err)
	}
}

type Hub struct {
	line     *hubLine
	Registry *Registry
	Remote   *remoteDoor
}

type remoteDoor struct {
	line  *hubLine
	print string
}

func (d *remoteDoor) listening() (url, print string) {
	var got struct{ URL, Print string }
	if err := d.line.tell(hubAsk{"op": "remote"}, &got); err != nil {
		panic(err)
	}
	return got.URL, got.Print
}

// Handler gives the hub one request as if from r.RemoteAddr.
func (h *Hub) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var got struct {
			Status int
			Header http.Header
			Body   string
		}
		if err := h.line.tell(hubAsk{"op": "serve", "method": r.Method, "path": r.URL.RequestURI(), "peer": r.RemoteAddr, "header": r.Header, "body": string(body)}, &got); err != nil {
			panic(err)
		}
		for name, values := range got.Header {
			w.Header()[name] = values
		}
		w.WriteHeader(got.Status)
		_, _ = io.WriteString(w, got.Body)
	})
}

var _ = testing.Short
