// Package lists holds the tests that go through every route, screen or manifest and only read files: they start no
// program, so `./dev check` and every push run them in about a second (scripts/hub-lists.sh). Each says how it is mended.
// What they and the hub's own tests read of the contract is here once.
package lists

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Route is what the contract says of one: its errors (name to payload schema), its example's input and its set.
type Route struct {
	Errors map[string]json.RawMessage
	Input  json.RawMessage
	Set    string
}

type routeFile struct {
	Name    string                     `json:"name"`
	Errors  map[string]json.RawMessage `json:"errors"`
	Example struct {
		Input json.RawMessage `json:"input"`
	} `json:"example"`
}

func read(t *testing.T, file string, into any) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

// Routes is every route of the contract (contract/routes) and of the plug-ins (their routes.json), by its name.
func Routes(t *testing.T, repo string) map[string]Route {
	t.Helper()
	out := map[string]Route{}
	add := func(set, file string, one routeFile) {
		if other, dup := out[one.Name]; dup {
			t.Fatalf("%s is in two sets, %s and %s (%s): take it out of one", one.Name, other.Set, set, file)
		}
		out[one.Name] = Route{Errors: one.Errors, Input: one.Example.Input, Set: set}
	}
	headers, _ := filepath.Glob(filepath.Join(repo, "contract/routes/*/set.json"))
	if len(headers) == 0 {
		t.Fatal("no contract/routes/*/set.json")
	}
	for _, header := range headers {
		var set struct{ Set string }
		read(t, header, &set)
		files, _ := filepath.Glob(filepath.Join(filepath.Dir(header), "*.json"))
		for _, file := range files {
			if file == header {
				continue
			}
			var one routeFile
			read(t, file, &one)
			add(set.Set, file, one)
		}
	}
	for _, pattern := range []string{"plugins/*/routes.json", "plugins/*/*/routes.json"} {
		files, _ := filepath.Glob(filepath.Join(repo, pattern))
		for _, file := range files {
			var set struct {
				Set    string
				Routes []routeFile
			}
			read(t, file, &set)
			for _, one := range set.Routes {
				add(set.Set, file, one)
			}
		}
	}
	return out
}

// Uses is every route a plug-in's contract.json says it uses.
func Uses(t *testing.T, repo, plugin string) []string {
	t.Helper()
	var its struct{ Streams, Queries, Commands []string }
	read(t, filepath.Join(repo, "plugins", plugin, "contract.json"), &its)
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{its.Streams, its.Queries, its.Commands} {
		for _, route := range list {
			if !seen[route] {
				seen[route] = true
				out = append(out, route)
			}
		}
	}
	sort.Strings(out)
	return out
}
