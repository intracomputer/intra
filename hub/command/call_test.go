package main

import (
	"os"
	"reflect"
	"slices"
	"testing"
)

// TestMain points every test at an empty root, so none reaches a running Intra's hub.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "intra-cli-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("INTRA_ROOT", root)
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}

// Flags turn into a route's input by the catalogue's types; an unknown flag is refused.
func TestParseInput(t *testing.T) {
	sets, err := catalogues()
	if err != nil {
		t.Fatal(err)
	}
	providers := sets[slices.IndexFunc(sets, func(c catalogue) bool { return c.Set == "providers" })]
	follow := providers.Routes[slices.IndexFunc(providers.Routes, func(r route) bool { return r.Name == "threads.follow" })]
	input, err := parseInput(follow, []string{"--threadId", "t_1", "--watch", "--untilIdle", "false"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"threadId": "t_1", "watch": true, "untilIdle": false}; !reflect.DeepEqual(input, want) {
		t.Fatalf("input %v", input)
	}
	if _, err := parseInput(follow, []string{"--nope", "1"}); err == nil || err.Error() != "threads.follow has no input --nope" {
		t.Fatalf("unknown flag: %v", err)
	}
}
