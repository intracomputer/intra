package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What Pi's popular extensions say, as Paseo recorded it (plugins/agents/test/recordings/paseo), shows as the same
// things of other providers: a steps list, a helper's card, a question.

type piRow struct {
	Kind, Status, Text string
	Tool               *struct{ Name, Detail string }
	Request            *struct {
		RequestID string
		Questions []struct {
			ID, Text    string
			MultiSelect bool
			Options     []struct{ Label, Value string }
		}
	}
	Delegation *struct{ Title, State string }
}

func piChat(t *testing.T, h *engineHub, folder, recording string) string {
	t.Helper()
	var started struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(h.must("threads.start", fmt.Sprintf(`{"provider":"pi","cwd":%q,"text":%q}`, folder, "paseo:"+recording)), &started); err != nil {
		t.Fatal(err)
	}
	return started.Thread.ID
}

func piRows(t *testing.T, h *engineHub, thread string) []piRow {
	t.Helper()
	var follow struct{ Rows []piRow }
	if err := json.Unmarshal(h.must("threads.follow", fmt.Sprintf(`{"threadId":%q}`, thread)), &follow); err != nil {
		t.Fatal(err)
	}
	return follow.Rows
}

// finished plays one recording to its end and tells the helpers' cards and the tool rows it left.
func finished(t *testing.T, h *engineHub, recording string) (helpers []string, tools []string, rows []piRow) {
	t.Helper()
	thread := piChat(t, h, t.TempDir(), recording)
	followUntilIdle(t, h, thread)
	rows = piRows(t, h, thread)
	for _, row := range rows {
		if row.Delegation != nil {
			helpers = append(helpers, fmt.Sprintf("%s | %s | %s", row.Delegation.Title, row.Delegation.State, strings.SplitN(row.Text, "\n", 2)[0]))
		} else if row.Tool != nil {
			tools = append(tools, row.Tool.Name+" "+row.Tool.Detail)
		}
	}
	return helpers, tools, rows
}

func TestPiExtensionsShowAsTheirThings(t *testing.T) {
	t.Parallel()
	stand, _ := filepath.Abs("../plugins/agents/test/pi.py")
	h := startEngineHubEnv(t, map[string][]string{"agents": {"INTRA_AGENTS_MOCK=", "INTRA_PI_BINARY=" + stand}})
	until(t, "Pi lists its model", func() bool { return strings.Contains(string(h.must("providers.list", `{}`)), "test/model") })

	for recording, last := range map[string]string{
		"pi-example-todo/rpc-session": "Tasks 1/2 · Summarize findings",
		"rpiv-todo/rpc-session":       "",
	} {
		_, tools, _ := finished(t, h, recording)
		if len(tools) == 0 || slices.ContainsFunc(tools, func(row string) bool { return !strings.HasPrefix(row, "todo Tasks ") }) {
			t.Errorf("%s: its rows are %q, not steps lists", recording, tools)
		} else if last != "" && tools[len(tools)-1] != "todo "+last {
			t.Errorf("%s: its list ends as %q", recording, tools[len(tools)-1])
		}
	}

	for recording, want := range map[string][]string{
		"pi-subagents/foreground":                 {"scout | done | Run fan-out: 1/64 used, 63 remaining"},
		"pi-subagents/background":                 {"scout | done | Background task completed: **scout**"},
		"pi-subagents/wait":                       {"scout | done | Background task completed: **scout**"},
		"tintinweb-pi-subagents/foreground":       {"List files in empty workspace | done | Agent completed in 6.6s (1 tool uses, 18.8k token)."},
		"tintinweb-pi-subagents/background":       {"list files | done | The workspace directory `/tmp/paseo-pi-extension-phase3/workspace` is empty."},
		"tintinweb-pi-subagents/background-group": {"Test agent 1 | done | OK", "Test agent 2 | done | OK", "Test agent 3 | done | OK"},
		"gotgenes-pi-subagents/foreground":        {"List workspace files | done | Agent completed in 4.7s (1 tool uses, 9.0k token)."},
		"gotgenes-pi-subagents/background":        {"list files | done | The workspace `/tmp/paseo-pi-extension-phase3/workspace` is currently empty."},
		"gotgenes-pi-subagents/refused-resume":    nil,
		"edxeth-pi-subagents/foreground":          {"Fixture marker verification | done | PASEO_EDXETH_UPSTREAM_OK"},
		"edxeth-pi-subagents/background":          {"Fixture marker verification | done | Sub-agent \"fixture-marker\" completed (7s)."},
	} {
		helpers, tools, rows := finished(t, h, recording)
		slices.Sort(helpers)
		if !slices.Equal(helpers, want) {
			t.Errorf("%s: its helpers are %q, want %q", recording, helpers, want)
		}
		// The calls keep their own rows.
		if len(tools) == 0 {
			t.Errorf("%s: no tool row is left: %+v", recording, rows)
		}
	}

	// A question with one answer, one with several, and words of one's own.
	folder := t.TempDir()
	thread := piChat(t, h, folder, "rpiv-ask-user-question/rpc-session")
	answered := ""
	answer := func(words string, check func(q string, several bool, labels []string)) {
		t.Helper()
		var id string
		until(t, "a question", func() bool {
			for _, row := range piRows(t, h, thread) {
				if row.Kind == "request" && row.Status == "waiting" && row.Request != nil && row.Request.RequestID != answered {
					q := row.Request.Questions[0]
					var labels []string
					for _, option := range q.Options {
						labels = append(labels, option.Label)
					}
					check(q.Text, q.MultiSelect, labels)
					answered, id = row.Request.RequestID, q.ID
					return true
				}
			}
			return false
		})
		h.must("threads.answer", fmt.Sprintf(`{"threadId":%q,"requestId":%q,"answers":{%q:%s}}`, thread, answered, id, words))
	}
	card := func(question string, several bool, options ...string) func(string, bool, []string) {
		return func(q string, many bool, labels []string) {
			if q != question || many != several || !slices.Equal(labels, options) {
				t.Errorf("asked %q (several: %v) with %q", q, many, labels)
			}
		}
	}
	answer(`["Cookie"]`, card("Which snack?", false, "Apple", "Cookie"))
	answer(`["Red","Blue"]`, card("Which colors?", true, "Red", "Blue"))
	answer(`["Nebula"]`, card("What project name?", false, "Atlas", "Beacon"))
	followUntilIdle(t, h, thread)
	said, err := os.ReadFile(filepath.Join(folder, "answers.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, line := range strings.Split(strings.TrimSpace(string(said)), "\n") {
		var one struct{ Value string }
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatal(err)
		}
		values = append(values, one.Value)
	}
	if want := []string{"2. Cookie — Sweet treat", "1,2", "3. Type something.", "Nebula"}; !slices.Equal(values, want) {
		t.Errorf("Pi was answered %q, want %q", values, want)
	}
}
