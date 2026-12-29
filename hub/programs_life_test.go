package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// How a hub starts, stops and replaces a plug-in's program, seen from outside: a stand-in program
// (testdata/gostub) that can hang, crash and ignore a stop, and limits a test can wait for.

const echoSets = `[{"set":"echo","version":"0.1.0","routes":["echo.count","echo.say"]}]`

var gostub = sync.OnceValues(func() (string, error) {
	folder, err := os.MkdirTemp("", "gostub")
	if err != nil {
		return "", err
	}
	bin := filepath.Join(folder, "gostub")
	build := exec.Command("go", "build", "-o", bin, "./testdata/gostub")
	if out, err := build.CombinedOutput(); err != nil {
		return string(out), err
	}
	return bin, nil
})

type echo struct{ *Running }

type echoPlan struct {
	limits Limits
	sets   string
	warm   bool
	env    []string
	// budgetMs is its routes' budget, 50 when not given.
	budgetMs int
}

func startEcho(t *testing.T, plan echoPlan) echo {
	t.Helper()
	bin, err := gostub()
	if err != nil {
		t.Fatalf("the stand-in program: %v %s", err, bin)
	}
	repo, _ := filepath.Abs("..")
	base := t.TempDir()
	folder := filepath.Join(base, "plugins", "echo")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	route := func(name string, streams bool) string {
		return `{"name":"` + name + `","description":"d","access":"read","permission":"echo.read","budgetMs":` + strconv.Itoa(max(plan.budgetMs, 50)) + `,"streams":` + strconv.FormatBool(streams) + `,"input":{"type":"object"},"output":{"type":"object"}}`
	}
	write(filepath.Join(folder, "routes.json"), `{"set":"echo","version":"0.1.0","description":"e","types":{},"routes":[`+route("echo.count", true)+`,`+route("echo.say", false)+`]}`)
	write(filepath.Join(folder, "plugin.json"), `{"name":"Echo","provides":["echo@0"],"programs":{"routes":{"command":["`+bin+`"],"warm":`+strconv.FormatBool(plan.warm)+`}}}`)
	sets := filepath.Join(base, "sets.json")
	if plan.sets == "" {
		plan.sets = echoSets
	}
	write(sets, plan.sets)
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: filepath.Join(base, "root"), Plugins: filepath.Join(base, "plugins"), Log: lineLog{t},
		Env: map[string][]string{"echo": append(plan.env, "STUB_SETS="+sets)}, Limits: plan.limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)
	return echo{run}
}

func (e echo) call(ctx context.Context, method, params string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, e.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":`+params+`}`))
	req.Header.Set("Authorization", "Bearer "+e.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return string(raw), err
}

// say answers the pid of the run that answered.
func (e echo) say(t *testing.T, text string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := e.call(ctx, "echo.say", `{"text":"`+text+`"}`)
	var got struct {
		Result struct {
			Text string
			PID  int
		}
	}
	_ = json.Unmarshal([]byte(raw), &got)
	if err != nil || got.Result.Text != text || got.Result.PID == 0 {
		t.Fatalf("echo.say %q: %s (%v)", text, raw, err)
	}
	return got.Result.PID
}

func (e echo) stat(t *testing.T) *servedProgram {
	t.Helper()
	one := e.Programs.Program("echo", "routes")
	if one == nil {
		t.Fatal("the hub has no echo program")
	}
	return one
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestAProgramStartsOnItsFirstCall(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{})
	resp, err := http.DefaultClient.Do(func() *http.Request {
		req, _ := http.NewRequest(http.MethodGet, e.URL+"/catalogue", nil)
		req.Header.Set("Authorization", "Bearer "+e.Person)
		return req
	}())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if raw, _ := io.ReadAll(resp.Body); !strings.Contains(string(raw), `"echo.say"`) {
		t.Fatal("its routes are not told before it runs")
	}
	if s := e.stat(t); s.Up || s.Pid != 0 {
		t.Fatalf("it runs before its first call: %+v", s)
	}
	pid := e.say(t, "first")
	if s := e.stat(t); !s.Up || s.Pid != pid || s.Restarts != 0 {
		t.Fatalf("after its first call: %+v, answered by %d", s, pid)
	}
}

func TestAnIdleProgramStopsAndStartsOnTheNextCall(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{IdleMs: 100}})
	first := e.say(t, "one")
	until(t, "the idle program is gone", func() bool { return e.stat(t).Pid == 0 && !alive(first) })
	if e.say(t, "two") == first {
		t.Fatal("answered by the stopped run")
	}
	if s := e.stat(t); s.Restarts != 0 {
		t.Fatalf("an idle stop counts as a restart: %+v", s)
	}
}

func TestAnOpenAnswerKeepsItsProgramUp(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{IdleMs: 100}, env: []string{"STUB_HANG=echo.count"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = e.call(ctx, "echo.count", `{"n":1}`)
	}()
	until(t, "the program is up", func() bool { return e.stat(t).Up })
	pid := e.stat(t).Pid
	time.Sleep(500 * time.Millisecond)
	if !alive(pid) || e.stat(t).Pid != pid {
		t.Fatal("it was stopped while an answer was still open")
	}
	cancel()
	<-ended
	until(t, "it stops once nobody waits", func() bool { return e.stat(t).Pid == 0 && !alive(pid) })
}

func TestACallDuringAStopWaitsForTheNextRun(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{IdleMs: 100}, env: []string{"STUB_TERM_DELAY=1s"}})
	first := e.say(t, "one")
	until(t, "the stop has begun", func() bool { return !e.stat(t).Up })
	if !alive(first) {
		t.Skip("the stopping run ended before the call: this Mac is too busy to prove anything")
	}
	if e.say(t, "two") == first {
		t.Fatal("answered by the stopping run")
	}
	if alive(first) {
		t.Fatal("two runs at once, on one socket")
	}
}

// The next call is answered by a new run, though the hub kept a connection to the dead one, and what
// that one had started, which still holds its output, is gone too.
func TestACrashedProgramRestartsAndItsChildrenEnd(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{env: []string{"STUB_CHILD=1"}})
	first := e.say(t, "one")
	if err := syscall.Kill(first, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	until(t, "the killed program is gone", func() bool { return !alive(first) })
	if e.say(t, "two") == first {
		t.Fatal("answered by the killed run")
	}
	if s := e.stat(t); s.Restarts != 1 {
		t.Fatalf("restarts: %+v", s)
	}
	until(t, "its child is gone", func() bool { return syscall.Kill(-first, 0) != nil })
}

func TestAWarmProgramStartsWithTheHubAndStays(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{IdleMs: 50}, warm: true})
	until(t, "it is up without a call", func() bool { return e.stat(t).Up })
	pid := e.stat(t).Pid
	time.Sleep(300 * time.Millisecond)
	if got := e.say(t, "still"); got != pid {
		t.Fatalf("a warm program was stopped: %d then %d", pid, got)
	}
}

func TestAProgramServingOtherRoutesThanItsPluginSaysIsRefused(t *testing.T) {
	t.Parallel()
	for what, sets := range map[string]string{
		"routes":  `[{"set":"echo","version":"0.1.0","routes":["echo.say","echo.other"]}]`,
		"version": `[{"set":"echo","version":"0.0.9","routes":["echo.count","echo.say"]}]`,
		"sets":    `[]`,
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			e := startEcho(t, echoPlan{sets: sets})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if raw, err := e.call(ctx, "echo.say", `{"text":"x"}`); err != nil || !strings.Contains(raw, `"code":-32004`) {
				t.Fatalf("answered %s (%v)", raw, err)
			}
		})
	}
}

func TestAProgramThatIgnoresAStopIsKilled(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{StopMs: 500}, env: []string{"STUB_IGNORE_TERM=1"}})
	pid := e.say(t, "one")
	began := time.Now()
	e.Close()
	if took := time.Since(began); took > 15*time.Second || alive(pid) {
		t.Fatalf("the hub ended in %s and its program is alive: %v", took, alive(pid))
	}
}

func TestAProgramThatHangsAtItsStartIsSaid(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{StartMs: 2000}, env: []string{"STUB_HANG=program.routes"}})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if raw, err := e.call(ctx, "echo.say", `{"text":"x"}`); err != nil || !strings.Contains(raw, "did not answer program.routes within") {
		t.Fatalf("answered %s (%v)", raw, err)
	}
}

// Frozen in the middle of a call, it is killed, and the same call is answered by the next run.
func TestAFrozenProgramIsReplaced(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{AnswerMs: 3000}, env: []string{"STUB_HANG_ONCE=" + filepath.Join(t.TempDir(), "hung")}})
	pid := e.say(t, "hello")
	if s := e.stat(t); s.Pid != pid || s.Restarts != 1 {
		t.Fatalf("%+v, answered by %d: want a second run", s, pid)
	}
	if e.say(t, "again") != pid {
		t.Fatal("the next call was answered by another run")
	}
}

// A route that says it takes long, as one that waits for the person does, is neither cut off nor asked twice.
func TestASlowRouteHasTheTimeOfItsBudget(t *testing.T) {
	t.Parallel()
	e := startEcho(t, echoPlan{limits: Limits{AnswerMs: 500}, budgetMs: 60000, env: []string{"STUB_SLOW=2s"}})
	pid := e.say(t, "hello")
	if s := e.stat(t); s.Pid != pid || s.Restarts != 0 {
		t.Fatalf("%+v, answered by %d: want the first run", s, pid)
	}
}
