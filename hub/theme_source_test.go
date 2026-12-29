package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// What a hub without a theme paints with is the one defaults file's.
func TestTheThemesDefaultsAreTheOneFiles(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	raw, err := os.ReadFile(filepath.Join(repo, "hub/theme-defaults.json"))
	if err != nil {
		t.Fatal(err)
	}
	type defaults struct {
		SchemaVersion int
		Base          map[string]any
	}
	var want defaults
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	run, err := Start(context.Background(), Config{
		Listen: "127.0.0.1:0", Contract: filepath.Join(repo, "contract/generated"), Root: t.TempDir(), Plugins: t.TempDir(), Log: lineLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	body, _ := io.ReadAll(doorCall(t, run, "theme.get", `{}`).Body)
	var got struct {
		Result struct {
			defaults
			Fields []struct{ Key string }
		}
	}
	if err := json.Unmarshal(body, &got); err != nil || got.Result.SchemaVersion != want.SchemaVersion || !reflect.DeepEqual(got.Result.Base, want.Base) {
		t.Fatalf("theme.get (%v): %s", err, body)
	}
	// Each has its row in the editor.
	if len(got.Result.Fields) != len(want.Base) {
		t.Errorf("%d rows for %d values", len(got.Result.Fields), len(want.Base))
	}
}
