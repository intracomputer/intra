package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	natives "intra/contract/generated/browser-native"
)

// lastForwarded is the last request of the stub shell that holds these words, parsed into the caller the hub stated and
// the params it carried. The Browser package asks the shell on its own too, so the last of all may be nobody's here.
func lastForwarded(t *testing.T, stub *stubShell, holds string) (Caller, map[string]json.RawMessage) {
	t.Helper()
	stub.mu.Lock()
	defer stub.mu.Unlock()
	for _, body := range slices.Backward(stub.bodies) {
		if !strings.Contains(body, holds) {
			continue
		}
		var env struct {
			Caller Caller
			Params map[string]json.RawMessage
		}
		if err := json.Unmarshal([]byte(body), &env); err != nil {
			t.Fatalf("forwarded call is not JSON: %v", err)
		}
		return env.Caller, env.Params
	}
	t.Fatalf("no call with %s reached the shell: %v", holds, stub.bodies)
	return Caller{}, nil
}

// callerOf is who the hub said made the last call of method that reached the stub shell.
func callerOf(t *testing.T, stub *stubShell, method string) Caller {
	t.Helper()
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var by Caller
	for _, body := range stub.bodies {
		var env struct {
			Method string
			Caller Caller
		}
		if json.Unmarshal([]byte(body), &env) == nil && env.Method == method {
			by = env.Caller
		}
	}
	return by
}

// TestForwardedCallsCarryTheCaller: the hub writes who called into every
// forwarded envelope - the person, an agent as that agent (its token's id),
// a plug-in as that plug-in - and a "caller" the call itself carries, in the
// body or in params, never changes it. On the browser's native half the person
// and the provider are the only callers, so an agent's browser@0 call reaches
// the shell as the package: its identity never crosses into the shell's half.
func TestForwardedCallsCarryTheCaller(t *testing.T) {
	t.Parallel()
	run, stub := startBrowserPackageStub(t)
	agent := run.book.IssueBrowserAgent()
	agentHolder, err := run.book.Holder(agent)
	if err != nil {
		t.Fatal(err)
	}
	if agentHolder.ID == "" {
		t.Fatal("an agent token has no id to forward")
	}
	if err := run.book.Declare(Manifest{Plugin: "board", Permissions: []string{"browser.read", "browser.control"}}); err != nil {
		t.Fatal(err)
	}
	plugin, _ := run.book.Issue("board")
	_ = run.book.Grant("board", "browser.read")
	_ = run.book.Grant("board", "browser.control")
	provider, err := run.book.Issue("browser")
	if err != nil {
		t.Fatal(err)
	}

	// The person's own browsing reaches the shell as the person; the browser's
	// provider reaches it as that plug-in.
	for _, tc := range []struct {
		name  string
		token string
		want  Caller
	}{
		{"person", run.Person, Caller{Kind: CallerPerson}},
		{"provider", provider, Caller{Kind: CallerPlugin, ID: "browser"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, rerr := browserCall(t, run, tc.token, natives.RouteBrowserNativeTabs, `{"mark":"of-`+tc.name+`"}`); rerr != "" {
				t.Fatalf("%s: %s", natives.RouteBrowserNativeTabs, rerr)
			}
			if got, _ := lastForwarded(t, stub, "of-"+tc.name); got != tc.want {
				t.Fatalf("caller = %+v, want %+v", got, tc.want)
			}
		})
	}

	// An agent's, or another plug-in's, browser@0 call reaches the shell as the
	// package forwarding it: the shell sees the provider, never the agent.
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"agent", agent},
		{"plugin", plugin},
	} {
		t.Run(tc.name+" reaches the shell as the package", func(t *testing.T) {
			if _, rerr := browserCall(t, run, tc.token, "browser.tabs", `{}`); rerr != "" {
				t.Fatalf("browser.tabs: %s", rerr)
			}
			if got, _ := lastForwarded(t, stub, `browser.tabs`); got != (Caller{Kind: CallerPlugin, ID: "browser"}) {
				t.Fatalf("caller = %+v, want the browser package's own", got)
			}
		})
	}

	// A caller that names itself in params is ordinary data: the program gets
	// it untouched, and the hub's caller beside it is still the real one.
	t.Run("params cannot claim a caller", func(t *testing.T) {
		if _, rerr := browserCall(t, run, run.Person, natives.RouteBrowserNativeTabs, `{"caller":{"kind":"agent","id":"agent-1"}}`); rerr != "" {
			t.Fatalf("%s: %s", natives.RouteBrowserNativeTabs, rerr)
		}
		got, params := lastForwarded(t, stub, `"id":"agent-1"`)
		if got.Kind != CallerPerson {
			t.Fatalf("caller = %+v, want the person", got)
		}
		if string(params["caller"]) != `{"kind":"agent","id":"agent-1"}` {
			t.Fatalf("params were altered: %s", params["caller"])
		}
	})

	// Nor does a caller field in the message body itself survive: the hub
	// replaces it with its own reading of the token.
	t.Run("the body cannot claim a caller", func(t *testing.T) {
		body := `{"jsonrpc":"2.0","id":1,"method":"` + natives.RouteBrowserNativeTabs + `","params":{"mark":"of-the-body"},"caller":{"kind":"agent","id":"agent-1"}}`
		req, _ := http.NewRequest(http.MethodPost, run.URL+"/rpc", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+provider)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got, _ := lastForwarded(t, stub, "of-the-body"); got.Kind != CallerPlugin || got.ID != "browser" {
			t.Fatalf("caller = %+v, want the provider, not the body's claim", got)
		}
	})
}
