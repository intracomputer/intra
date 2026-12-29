package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Recovery probes (s98recover): break the real hub the way real use does and
// require a plain error or automatic recovery — never a hang, never a blank
// House, never lost data. Written against desired behaviour first; each
// failure here named a fix in hub/ or hub/programs/.

type recoverCaller func(token, method, params string) (json.RawMessage, *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}, error)

func recoverCallFn(t *testing.T, run *Running, timeout time.Duration) recoverCaller {
	t.Helper()
	return func(token, method, params string) (json.RawMessage, *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, run.URL+"/rpc",
			strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":%q,"params":%s}`, method, params)))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, nil, err
		}
		// A stream answers one JSON message per line; the answer we assert on is
		// the last line (an error line after partial events is a valid answer).
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		last := lines[len(lines)-1]
		var msg struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(last), &msg); err != nil {
			return json.RawMessage(last), nil, fmt.Errorf("unreadable answer: %v (%s)", err, last[:min(len(last), 120)])
		}
		return msg.Result, msg.Error, nil
	}
}

func recoverMust(t *testing.T, call recoverCaller, token, method, params string) json.RawMessage {
	t.Helper()
	out, rpcErr, err := call(token, method, params)
	if err != nil {
		t.Fatalf("%s: transport: %v", method, err)
	}
	if rpcErr != nil {
		t.Fatalf("%s: %+v", method, rpcErr)
	}
	return out
}

func recoverWaitDown(t *testing.T, run *Running, plugin, kind string) {
	t.Helper()
	prog := run.Programs.Program(plugin, kind)
	if prog == nil {
		t.Fatalf("program %s/%s not found", plugin, kind)
	}
	for deadline := time.Now().Add(10 * time.Second); prog.PID() != 0; {
		if time.Now().After(deadline) {
			t.Fatalf("%s/%s pid still %d after kill", plugin, kind, prog.PID())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func recoverWaitUp(t *testing.T, run *Running, plugin, kind string) int {
	t.Helper()
	prog := run.Programs.Program(plugin, kind)
	for deadline := time.Now().Add(20 * time.Second); ; {
		if pid := prog.PID(); pid != 0 {
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s/%s never came back up", plugin, kind)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// recoverModel is the scripted provider and its first model.
func recoverModel(t *testing.T, call recoverCaller, token string) (provider, model string) {
	t.Helper()
	var providers struct {
		Providers []struct {
			ID     string `json:"id"`
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	raw := recoverMust(t, call, token, "providers.list", `{}`)
	if err := json.Unmarshal(raw, &providers); err != nil || len(providers.Providers) == 0 || len(providers.Providers[0].Models) == 0 {
		t.Fatalf("providers.list: %s (%v)", raw, err)
	}
	return providers.Providers[0].ID, providers.Providers[0].Models[0].ID
}

// recoverKeep leaves a project and a renamed chat in the Agents program, the way Code makes them, and
// returns the check that both are still there.
func recoverKeep(t *testing.T, call recoverCaller, token, folder string) func() {
	t.Helper()
	provider, model := recoverModel(t, call, token)
	project, _ := json.Marshal(map[string]any{"commandId": "keep-project", "projectId": "kept-project", "title": "Kept Project", "workspaceRoot": folder})
	recoverMust(t, call, token, "projects.create", string(project))
	start, _ := json.Marshal(map[string]any{"provider": provider, "model": model,
		"cwd": folder, "title": "First Name", "text": "Hi."})
	raw := recoverMust(t, call, token, "threads.start", string(start))
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", raw, err)
	}
	recoverMust(t, call, token, "threads.rename", fmt.Sprintf(`{"threadId":%q,"title":"Kept Chat"}`, started.Thread.ID))
	return func() {
		t.Helper()
		var projects struct {
			Projects []struct{ ID, Title string } `json:"projects"`
		}
		raw := recoverMust(t, call, token, "projects.list", `{}`)
		if err := json.Unmarshal(raw, &projects); err != nil {
			t.Fatalf("projects.list: %s (%v)", raw, err)
		}
		var threads struct {
			Threads []struct{ ID, Title string } `json:"threads"`
		}
		raw = recoverMust(t, call, token, "threads.list", `{}`)
		if err := json.Unmarshal(raw, &threads); err != nil {
			t.Fatalf("threads.list: %s (%v)", raw, err)
		}
		project, chats := false, 0
		for _, one := range projects.Projects {
			project = project || one.ID == "kept-project" && one.Title == "Kept Project"
		}
		for _, one := range threads.Threads {
			if one.ID == started.Thread.ID && one.Title == "Kept Chat" {
				chats++
			}
		}
		if !project || chats != 1 {
			t.Fatalf("the restart lost data: project kept %v, chat found %d times: %+v %+v", project, chats, projects, threads)
		}
	}
}

// A plug-in program killed outright: the next call to its House recovers by
// itself (supervisor restart), another House is untouched in between.
func TestRecoverProgramCrash(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	call := recoverCallFn(t, env.run, 30*time.Second)
	// Both must outlive the program (#161).
	kept := recoverKeep(t, call, env.code, env.project)
	pid := env.run.Programs.Program("agents", "routes").PID()
	if pid == 0 {
		t.Fatal("agents program not up")
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	recoverWaitDown(t, env.run, "agents", "routes")
	// Another program answers while agents is down/restarting.
	recoverMust(t, call, env.run.Person, "browser.agent-locks", `{}`)
	kept()
	if again := recoverWaitUp(t, env.run, "agents", "routes"); again == pid {
		t.Fatalf("agents answered by the killed pid %d", pid)
	}
}

// The provider engine dies mid-run: a threads.start dispatched into a frozen
// then killed providers program still completes exactly once after restart.
func TestRecoverProviderDiesMidRun(t *testing.T) {
	t.Parallel()
	env := startRealHubCoverage(t)
	call := recoverCallFn(t, env.run, 90*time.Second)
	providersOut := recoverMust(t, call, env.code, "providers.list", `{}`)
	var providers struct {
		Providers []struct {
			ID     string `json:"id"`
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(providersOut, &providers); err != nil || len(providers.Providers) == 0 {
		t.Fatalf("providers.list: %s (%v)", providersOut, err)
	}
	provider, model := providers.Providers[0].ID, providers.Providers[0].Models[0].ID
	prog := env.run.Programs.Program("agents", "routes")
	pid := prog.PID()
	if pid == 0 {
		t.Fatal("providers program not up")
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	type startedT struct {
		out string
		err error
	}
	done := make(chan startedT, 1)
	params, _ := json.Marshal(map[string]any{
		"provider": provider, "model": model, "cwd": env.project,
		"title": "Crash Mid Run", "text": "Change the files.",
	})
	go func() {
		out, rpcErr, err := call(env.code, "threads.start", string(params))
		if err == nil && rpcErr != nil {
			err = fmt.Errorf("%+v", rpcErr)
		}
		done <- startedT{string(out), err}
	}()
	select {
	case <-done:
		t.Fatal("threads.start answered into a frozen provider; the test proves nothing")
	case <-time.After(1 * time.Second):
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	var started startedT
	select {
	case started = <-done:
	case <-time.After(90 * time.Second):
		t.Fatal("threads.start never answered after the provider was killed mid-run")
	}
	if started.err != nil {
		t.Fatalf("threads.start after provider death: %v (%s)", started.err, started.out)
	}
	var reply struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal([]byte(started.out), &reply); err != nil || reply.Thread.ID == "" {
		t.Fatalf("threads.start answer: %s (%v)", started.out, err)
	}
	rows := realHubFollow(t, env, env.code, reply.Thread.ID)
	if realHubAssistantCount(rows) < 1 {
		t.Fatalf("no completed answer after provider restart: %v", rows)
	}
	out := recoverMust(t, call, env.code, "threads.list", `{}`)
	if n := strings.Count(string(out), `"title":"Crash Mid Run"`); n != 1 {
		t.Fatalf("thread dispatched %d times, want exactly 1: list=%s", n, out[:min(len(out), 400)])
	}
}
