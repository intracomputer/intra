package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every browser.* route an agent may call is covered without a hand-written
// verb list: the generated help lines (from the contract catalogue) name each
// route by the short verb the generic `intra browser <route> …` dispatch in
// run() resolves, so a route added to contract/routes/browser/ is
// reachable and listed with no CLI edit — and this test fails if the
// generation ever stops covering the catalogue.
func TestGeneratedBrowserRouteLinesCoverAgentsRoutes(t *testing.T) {
	os.Setenv("INTRA_ROOT", t.TempDir())
	sets, err := catalogues()
	if err != nil {
		t.Fatalf("catalogues: %v", err)
	}
	routes := browserRoutesOf(sets)
	if len(routes) == 0 {
		t.Fatal("no browser catalogue routes")
	}
	lines := generatedBrowserRouteLines(routes)
	if len(lines) != len(routes) {
		t.Fatalf("generated %d lines for %d routes", len(lines), len(routes))
	}
	for _, r := range routes {
		if !r.Agents {
			continue
		}
		name := short(browserSetName, r.Name)
		// The generic dispatch in run() resolves a verb by full name or
		// set+"."+verb; the short name must resolve back to this route.
		resolved := slices.ContainsFunc(routes, func(o route) bool {
			return o.Name == name || o.Name == browserSetName+"."+name
		})
		if !resolved {
			t.Fatalf("route %s: short verb %q resolves to nothing", r.Name, name)
		}
		found := false
		for _, line := range lines {
			if strings.Contains(line, name) && strings.Contains(line, "agents may call") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("route %s (%s): no generated line names it as agent-callable", r.Name, name)
		}
	}
}

// The friendly snapshot prints the tab's tree: header, then role and name
// indented by depth, value and states when present, ref last.
func TestFormatSnapshotTree(t *testing.T) {
	raw := json.RawMessage(`{"tab":{"id":"7","title":"Example Domain","url":"https://example.com/","window":"1","index":0,"active":true,"pinned":false,"loading":false,"space":null,"agentSpace":null},"nodes":[
		{"ref":"n1","parent":null,"depth":0,"role":"document","name":"Example Domain","value":null,"states":[]},
		{"ref":"n2","parent":"n1","depth":1,"role":"heading","name":"Example Domain","value":null,"states":[]},
		{"ref":"n3","parent":"n1","depth":1,"role":"textbox","name":"Search","value":"hi","states":["focused"]},
		{"ref":"n4","parent":"n3","depth":2,"role":"button","name":"","value":null,"states":["disabled"]}
	]}`)
	got := formatSnapshotTree(raw)
	want := "Example Domain <https://example.com/>\n" +
		"document Example Domain @n1\n" +
		"  heading Example Domain @n2\n" +
		"  textbox Search = hi [focused] @n3\n" +
		"    button [disabled] @n4\n"
	if got != want {
		t.Fatalf("snapshot tree:\n%s\nwant:\n%s", got, want)
	}
	// A non-snapshot answer falls back to indented JSON, never a tree.
	fallback := formatSnapshotTree(json.RawMessage(`{"done":true,"problem":null}`))
	if !strings.Contains(fallback, `"done": true`) {
		t.Fatalf("snapshot fallback: %s", fallback)
	}
}
