package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"intra/hub/lists"
)

// TestContractErrorsConform (#241): each route a House's contract.json lists declares its errors in the route set, and every
// listed one is proven to be returnable by the real hub through that route: invalid (-32602), forbidden (-32003),
// unavailable (-32004) and changed (-32005), which the browser itself answers.
func TestContractErrorsConform(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	routes := lists.Routes(t, repo)

	// The routes Browser uses each list their errors, and so does browser.spaces, which only callers
	// outside a House read.
	var checked []string
	for _, name := range append(lists.Uses(t, repo, "browser"), "browser.spaces") {
		spec, ok := routes[name]
		if !ok {
			t.Fatalf("no route set declares %s", name)
		}
		if len(spec.Errors) == 0 {
			t.Errorf("route %s lists no errors — fix: add its errors (name and payload) to its contract/routes or routes.json", name)
			continue
		}
		for errorName := range spec.Errors {
			checked = append(checked, name+" "+errorName)
		}
	}
	sort.Strings(checked)
	t.Logf("checking %d listed errors on Browser routes", len(checked))
	if len(checked) == 0 {
		t.Fatal("no errors listed on Browser routes")
	}

	// Main hub: the mock providers program is available; no browser shell is
	// attached, so every forwarded browser route can return unavailable.
	plugins := pluginsFolder(t, repo, "plugins/browser", "plugins/code")
	home := t.TempDir()
	run, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  plugins,
		Log:      lineLog{t},
		Env:      map[string][]string{"": {"HOME=" + home}},
		Limits:   Limits{ShellMs: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run.Close)

	// A hub with no programs attached: the providers set is in the contract, so its routes are
	// known and their forward fails with unavailable.
	noPrograms, err := Start(context.Background(), Config{
		Listen:   "127.0.0.1:0",
		Contract: filepath.Join(repo, "contract/generated"),
		Root:     t.TempDir(),
		Plugins:  t.TempDir(),
		Log:      lineLog{t},
		Limits:   Limits{ShellMs: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(noPrograms.Close)

	call := contractCaller(t, run)
	callNoPrograms := contractCaller(t, noPrograms)

	// One input per route that proves its invalid error (-32602). Every route listing invalid must
	// be here, so a new listed error cannot pass without a real trigger.
	invalidInputs := map[string]string{
		"data.list":                 `{"bogus":1}`,
		"data.delete":               `{"bogus":1}`,
		"data.set":                  `{"bogus":1}`,
		"providers.list":            `{"watch":"yes"}`,
		"browser.folder-open":       `{"folderId":"","open":true}`,
		"browser.space-close":       `{"name":"not a name!"}`,
		"browser.import-profile":    `{"source":"","profile":""}`,
		"browser.agent-lock-add":    `{"host":""}`,
		"browser.agent-lock-remove": `{"host":""}`,
		"browser.agent-control":     `{"tab":"","action":"approve"}`,
		"viewer.open":               `{"items":[],"index":0}`,
		"viewer.read":               `{"src":"/never/opened.md"}`,
		"viewer.page":               `{"src":"/never/opened.pdf","page":0}`,
	}

	// One input per route for which what it goes by has changed since.
	changedInputs := map[string]string{
		"data.set":                `{"plugin":"code","key":"k","value":1,"was":2}`,
		"browser-native.navigate": `{"tab":"7","kind":"page","page":"gone"}`,
	}
	withBrowser, _ := startBrowserPackageStub(t)
	callWithBrowser := contractCaller(t, withBrowser)

	wantCode := map[string]int{
		"invalid":     -32602,
		"forbidden":   -32003,
		"unavailable": -32004,
		"changed":     -32005,
	}

	for _, entry := range checked {
		routeName, errorName, _ := strings.Cut(entry, " ")
		spec := routes[routeName]
		code, listed := wantCode[errorName]
		if !listed {
			t.Errorf("%s lists error %q, which no conformance probe knows — fix: add a probe for %q or rename the error", routeName, errorName, errorName)
			continue
		}
		t.Run(routeName+"/"+errorName, func(t *testing.T) {
			var result json.RawMessage
			var rerr *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			switch errorName {
			case "forbidden":
				// An unknown token fails the permission gate before the route runs.
				result, rerr = call("not-a-token", routeName, string(spec.Input))
			case "invalid":
				trigger, ok := invalidInputs[routeName]
				if !ok {
					t.Fatalf("%s lists invalid but the conformance probe has no invalid input for it — fix: add it to invalidInputs", routeName)
				}
				result, rerr = call(run.Person, routeName, trigger)
			case "changed":
				trigger, ok := changedInputs[routeName]
				if !ok {
					t.Fatalf("%s lists changed but the conformance probe has no such input for it — fix: add it to changedInputs", routeName)
				}
				result, rerr = callWithBrowser(withBrowser.Person, routeName, trigger)
			case "unavailable":
				switch spec.Set {
				case "providers", "browser":
					// The providers set and the browser set are forwarded: a hub with
					// no programs at all has nothing to forward to, whatever
					// packages the main hub loads beside it.
					result, rerr = callNoPrograms(noPrograms.Person, routeName, string(spec.Input))
				default:
					result, rerr = call(run.Person, routeName, string(spec.Input))
				}
			}
			if rerr == nil {
				t.Fatalf("answered %s without the %s error — fix: trigger it or stop listing %s on %s", strings.TrimSpace(string(result)), errorName, errorName, routeName)
			}
			if rerr.Code != code {
				t.Fatalf("answered error %d (%s), want %d (%s) — fix: the route's error list or the hub's code", rerr.Code, rerr.Message, code, errorName)
			}
			if strings.TrimSpace(rerr.Message) == "" {
				t.Fatal("error has no message")
			}
		})
	}
}
