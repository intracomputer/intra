package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type providerRow struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	RunID     string `json:"runId"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// followUntilIdle drives threads.follow through the hub the way Code does: snapshot and
// live events until the final answer, which carries the settled rows.
func followUntilIdle(t *testing.T, h *engineHub, threadID string) []providerRow {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"threads.follow","params":{"threadId":%q,"watch":true,"untilIdle":true}}`, threadID)
	req, _ := http.NewRequest(http.MethodPost, h.run.URL+"/rpc", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("threads.follow: %v", err)
	}
	defer resp.Body.Close()
	var rows []providerRow
	reader := bufio.NewReader(resp.Body)
	for {
		line, rerr := reader.ReadBytes('\n')
		if len(line) > 0 {
			var msg struct {
				Result *struct {
					Rows []providerRow `json:"rows"`
				} `json:"result"`
				Params *struct {
					Event string          `json:"event"`
					Data  json.RawMessage `json:"data"`
				} `json:"params"`
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(line, &msg); err == nil && msg.Error == nil {
				if msg.Result != nil {
					rows = msg.Result.Rows
				}
				if msg.Params != nil && msg.Params.Event == "snapshot" {
					var snap struct {
						Rows []providerRow `json:"rows"`
					}
					if err := json.Unmarshal(msg.Params.Data, &snap); err == nil && len(snap.Rows) > 0 {
						rows = snap.Rows
					}
				}
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				t.Fatalf("threads.follow stream: %v", rerr)
			}
			break
		}
	}
	if len(rows) == 0 {
		t.Fatalf("threads.follow for %s answered no rows", threadID)
	}
	return rows
}

// A level is the provider's own word: one nobody here has heard of is listed as it is, and a chat runs at it.
func TestAReasoningLevelIsTheProvidersOwnWord(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	out := h.must("providers.list", `{}`)
	var listed struct {
		Providers []struct {
			ID     string `json:"id"`
			Models []struct {
				ID     string   `json:"id"`
				Levels []string `json:"levels"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		t.Fatalf("providers.list: %s (%v)", out, err)
	}
	var levels []string
	for _, provider := range listed.Providers {
		if provider.ID != "mock" {
			continue
		}
		for _, model := range provider.Models {
			if model.ID == "mock-nine" {
				levels = model.Levels
			}
		}
	}
	want := []string{
		"minimal", "low", "medium", "high", "xhigh", "max", "ultra", "ultracode", "ultrathink", "persistent", "None_at all",
	}
	if !reflect.DeepEqual(levels, want) {
		t.Fatalf("mock-nine levels = %v, want %v", levels, want)
	}
	var start struct {
		Thread struct{ ID, Reasoning string }
	}
	begun := h.must("threads.start", fmt.Sprintf(`{"provider":"mock","model":"mock-nine","cwd":%q,"text":"hello","reasoning":"None_at all"}`, t.TempDir()))
	if err := json.Unmarshal(begun, &start); err != nil || start.Thread.Reasoning != "None_at all" {
		t.Fatalf("the chat runs at %q: %s (%v)", start.Thread.Reasoning, begun, err)
	}
	followUntilIdle(t, h, start.Thread.ID)
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"again","reasoning":"persistent"}`, start.Thread.ID))
	followUntilIdle(t, h, start.Thread.ID)
	if now := h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, start.Thread.ID)); !strings.Contains(string(now), `"reasoning":"persistent"`) {
		t.Fatalf("the chat is kept without its level: %s", now)
	}
}

func TestProviderRowsKeepTheirOwnTimesAcrossTurns(t *testing.T) {
	t.Parallel()
	h := startEngineHub(t)
	folder := t.TempDir()
	started := h.must("threads.start", fmt.Sprintf(
		`{"provider":"mock","cwd":%q,"text":"first turn"}`, folder))
	var start struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(started, &start); err != nil || start.Thread.ID == "" {
		t.Fatalf("threads.start: %s (%v)", started, err)
	}
	threadID := start.Thread.ID
	firstRows := followUntilIdle(t, h, threadID)
	first := map[string]providerRow{}
	for _, row := range firstRows {
		if row.Kind == "user_message" || row.RunID == start.Thread.ID || row.RunID != "" {
			if row.CreatedAt == "" || row.UpdatedAt == "" {
				t.Fatalf("row %s carries no times: %+v", row.ID, row)
			}
			first[row.ID] = row
		}
	}
	if len(first) == 0 {
		t.Fatalf("first turn had no rows: %+v", firstRows)
	}
	// Let the wall clock move so a restamp is visible.
	path := filepath.Join(folder, "after-first")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.must("threads.send", fmt.Sprintf(`{"threadId":%q,"text":"second turn"}`, threadID))
	secondRows := followUntilIdle(t, h, threadID)
	for _, row := range secondRows {
		was, ok := first[row.ID]
		if !ok {
			continue
		}
		if row.CreatedAt != was.CreatedAt || row.UpdatedAt != was.UpdatedAt {
			t.Fatalf("turn 1 row %s restamped after turn 2: before=%+v after=%+v", row.ID, was, row)
		}
	}
	secondSeen := false
	for _, row := range secondRows {
		if _, ok := first[row.ID]; !ok && row.Kind == "user_message" {
			secondSeen = true
			if row.CreatedAt <= firstRows[0].UpdatedAt {
				t.Fatalf("turn 2 row %s did not get a later time: %+v vs %+v", row.ID, row, firstRows[0])
			}
		}
	}
	if !secondSeen {
		t.Fatalf("turn 2 rows missing from settled transcript: %+v", secondRows)
	}
}
