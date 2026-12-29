package main

import (
	"encoding/json"
	"testing"
	"time"
)

// The usage page's numbers: the tokens Claude reported for each reply, and what is left of the plan.
func TestClaudesUsage(t *testing.T) {
	t.Parallel()
	// A zone where it is another day than in UTC now.
	zone := "Etc/GMT+12"
	if time.Now().UTC().Hour() >= 12 {
		zone = "Etc/GMT-14"
	}
	h := startClaudeHub(t, "t3code/multi_turn/claude_transcript", "TZ="+zone)
	place, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	type total struct {
		InputTokens, OutputTokens, UnpricedTokens int64
		Turns, Sessions                           int
		Model                                     *string
	}
	type bucket struct {
		total
		Day, HourStart string
		Models         []total
	}
	read := func() (out struct {
		Providers []struct {
			Provider string
			Today    total
			Days     []bucket
			Hours    []bucket
			Accounts []struct {
				Email, Plan string
				Usage       []struct {
					Label        string
					UsedFraction float64
					ResetsAt     *string
				}
			}
		}
		Warnings []any
	}) {
		t.Helper()
		raw := h.must("providers.usage", `{}`)
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Providers) != 1 || len(out.Warnings) != 0 {
			t.Fatalf("providers.usage: %s (%v)", raw, err)
		}
		return out
	}
	before := read().Providers[0]
	if len(before.Days) != 0 || before.Today.Turns != 0 {
		t.Errorf("before any chat: %+v", before)
	}
	if len(before.Accounts) != 1 || before.Accounts[0].Email != "me@example.com" || before.Accounts[0].Plan != "Claude Max" {
		t.Fatalf("the account is %+v", before.Accounts)
	}
	windows := before.Accounts[0].Usage
	if len(windows) != 3 || windows[0].Label != "Session" || windows[0].UsedFraction != 0.25 || windows[0].ResetsAt == nil ||
		windows[1].Label != "Weekly" || windows[1].UsedFraction != 0.605 || windows[1].ResetsAt != nil || windows[2].Label != "Opus" {
		t.Errorf("the plan's windows are %+v", windows)
	}
	for range 2 {
		followUntilIdle(t, h, startClaude(t, h, "Hello"))
	}
	after := read().Providers[0]
	day := after.Days[len(after.Days)-1]
	if day.Turns < 1 || day.InputTokens == 0 || day.OutputTokens == 0 || day.UnpricedTokens != day.InputTokens+day.OutputTokens {
		t.Errorf("the day is %+v", day)
	}
	if want := time.Now().In(place).Format(time.DateOnly); day.Day != want {
		t.Errorf("the day is %s, and on this Mac it is %s", day.Day, want)
	}
	turns, sessions := 0, 0
	for _, hour := range after.Hours {
		turns, sessions = turns+hour.Turns, sessions+hour.Sessions
		if len(hour.Models) != 1 || hour.Models[0].Model == nil || hour.Models[0].InputTokens != hour.InputTokens {
			t.Errorf("the hour's models are %+v", hour.Models)
		}
	}
	if turns != 2 || sessions != 2 {
		t.Errorf("%d replies in %d chats", turns, sessions)
	}
}
