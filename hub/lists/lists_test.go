package lists

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const repo = "../.."

// A route a screen writes by hand; every other one is a function of ui/hub, made from the contract, so a wrong
// name or input does not compile.
var handWrittenRoute = regexp.MustCompile(`\broute\("((?:[a-z][a-z0-9]*\.)+[a-z0-9][a-z0-9\-]*)"`)

// The window answers these itself (ui/host): they never reach the hub.
var windowRoutes = map[string]bool{
	"apps.drop": true, "apps.heard": true, "apps.page": true, "apps.tell": true,
	"clipboard.read": true, "clipboard.write": true, "dictation.events": true, "file.show": true, "files.carried": true, "files.pick": true,
	"folder.pick": true, "link.open": true,
}

// screens calls each with every .blood file under ui/<dirs>.
func screens(t *testing.T, each func(path, text string), dirs ...string) {
	t.Helper()
	read := 0
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(repo, "ui", dir), func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".blood") {
				return err
			}
			raw, err := os.ReadFile(path)
			read++
			each(strings.TrimPrefix(path, repo+"/"), string(raw))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 100 {
		t.Fatalf("only %d files of screens were read", read)
	}
}

// TestScreenRoutesAreInTheContract: a route a screen names by hand is one of the contract or of the window.
func TestScreenRoutesAreInTheContract(t *testing.T) {
	routes := Routes(t, repo)
	seen := map[string]bool{}
	screens(t, func(path, text string) {
		if strings.HasSuffix(path, "_tests.blood") {
			return
		}
		for _, m := range handWrittenRoute.FindAllStringSubmatch(text, -1) {
			seen[m[1]] = true
			if _, known := routes[m[1]]; !known && !windowRoutes[m[1]] {
				set, _, _ := strings.Cut(m[1], ".")
				t.Errorf("%s asks %s, which neither the contract nor the window has.\n  Mend: add contract/routes/%s/%s.json; or, if ui/host answers it, add %q: true to windowRoutes in hub/lists/lists_test.go", path, m[1], set, m[1], m[1])
			}
		}
	}, "screens", "shell", "app", "viewer", "kit")
	for route := range windowRoutes {
		if !seen[route] {
			t.Errorf("no screen asks the window's %s.\n  Mend: take %q out of windowRoutes in hub/lists/lists_test.go", route, route)
		}
	}
}

// TestProgramRoutesMatchContract: every set the Agents program provides is one some route file has. The hub refuses a
// program whose list or version differs when it starts it; TestRealHubCoverage starts the real ones (#181).
func TestProgramRoutesMatchContract(t *testing.T) {
	sets := map[string]bool{}
	for _, route := range Routes(t, repo) {
		sets[route.Set] = true
	}
	const file = "plugins/agents/plugin.json"
	var manifest struct{ Provides []string }
	read(t, filepath.Join(repo, file), &manifest)
	if len(manifest.Provides) == 0 {
		t.Fatalf("%s provides no set.\n  Mend: name its sets in \"provides\"", file)
	}
	for _, entry := range manifest.Provides {
		if set, _, _ := strings.Cut(entry, "@"); !sets[set] {
			t.Errorf("%s provides %q, which no route file lists.\n  Mend: take it out of \"provides\", or add contract/routes/%s", file, entry, set)
		}
	}
}

// A Blood program answers each route in an arm of one match.
var servedArm = regexp.MustCompile(`"([a-z0-9-]+\.[a-z0-9.-]+)" =>`)

// TestPluginProgramsServeTheirRoutes: a route a plug-in's routes.json declares is sent to that plug-in's program; one the
// program does not serve answers "no program serves it" at run time, while every story over a made-up hub stays green
// (2026-12-22: code.files sat in plugins/code/routes.json, served only by the providers engine, so @ on the new-thread
// composer listed nothing). The program's list must be the set exactly.
func TestPluginProgramsServeTheirRoutes(t *testing.T) {
	for file, src := range map[string]string{"plugins/code/routes.json": "plugins/code/program/main.blood"} {
		var set struct{ Routes []struct{ Name string } }
		read(t, filepath.Join(repo, file), &set)
		code, err := os.ReadFile(filepath.Join(repo, src))
		if err != nil {
			t.Fatal(err)
		}
		served, declared := map[string]bool{}, map[string]bool{}
		for _, arm := range servedArm.FindAllSubmatch(code, -1) {
			served[string(arm[1])] = true
		}
		if len(served) == 0 {
			t.Fatalf("%s has no \"set.route\" => arm", src)
		}
		for _, route := range set.Routes {
			declared[route.Name] = true
			if !served[route.Name] {
				t.Errorf("%s declares %s, which %s does not serve.\n  Mend: move it to the set of the program that serves it, or add its arm there", file, route.Name, src)
			}
		}
		for name := range served {
			if !declared[name] {
				t.Errorf("%s serves %s, which %s does not declare.\n  Mend: add it there, or take the arm out", src, name, file)
			}
		}
	}
}

// TestBrowserContractListsErrors locks the scope of #241: every route Browser's House uses has errors in its contract,
// and every listed payload is an object schema.
func TestBrowserContractListsErrors(t *testing.T) {
	routes := Routes(t, repo)
	for _, name := range Uses(t, repo, "browser") {
		route, ok := routes[name]
		if !ok {
			t.Errorf("plugins/browser/contract.json uses %s, which no route file declares.\n  Mend: take it out there, or add the route's file", name)
			continue
		}
		if len(route.Errors) == 0 {
			t.Errorf("%s lists no errors.\n  Mend: add \"errors\" (name and payload) to its file in contract/routes or its routes.json", name)
		}
		for errName, payload := range route.Errors {
			var schema struct{ Type, Description string }
			if err := json.Unmarshal(payload, &schema); err != nil || schema.Type != "object" || schema.Description == "" {
				t.Errorf("%s's error %s has no schema of an object with a description.\n  Mend: write it as {\"type\":\"object\",\"description\":\"…\"}", name, errName)
			}
		}
	}
}

// No screen turns computer use on yet: the switch comes to Settings in a change of its own, after its signed program was
// checked on a real Mac. That change deletes this test.
func TestNoScreenTurnsComputerUseOnYet(t *testing.T) {
	screens(t, func(path, text string) {
		// A screen names a route as the hub does, or by its function: computer.settings-set, hub.computer_settings_set.
		words := strings.NewReplacer(".", "_", "-", "_").Replace(text)
		if strings.Contains(words, "computer_settings_set") || strings.Contains(words, "computer_allow") {
			t.Errorf("%s turns computer use on, or asks macOS for it.\n  Mend: take that call out; the change that brings the switch deletes this test", path)
		}
	}, "")
}
