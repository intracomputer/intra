package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// The skills of the folder, the person's and its own, by what each says of itself.
func TestAntigravityOffersTheSkillsOfAFolder(t *testing.T) {
	t.Parallel()
	home, cwd := t.TempDir(), t.TempDir()
	skill := func(name, about string) string {
		return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\nDo it.", name, about)
	}
	writeTree(t, home, map[string]string{
		".gemini/config/skills/review/SKILL.md": skill("review", "The person's"),
		".gemini/config/skills.json":            `{"entries":[{"path":"~/more","exclude":["off"]}]}`,
		"more/extra/SKILL.md":                   skill("extra", "Named in a list"),
		"more/off/SKILL.md":                     skill("off", "Left out"),
	})
	writeTree(t, cwd, map[string]string{
		".agents/skills/deploy/SKILL.md": skill("deploy", "Ship it"),
		".agents/skills/review/SKILL.md": skill("review", "The project's"),
		".agents/skills/plain/SKILL.md":  "No block at its top.",
		".agents/skills/SKILL.md":        skill("root", "Not a skill"),
	})
	h := startAntigravityHub(t, "HOME="+home)
	h.settled(t)
	var out struct {
		Rows []struct{ Kind, Name, Detail, Link string }
	}
	said := h.must("providers.invocations", fmt.Sprintf(`{"provider":"antigravity","cwd":%q}`, cwd))
	if err := json.Unmarshal(said, &out); err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, row := range out.Rows {
		if _, err := os.Stat(row.Link); err != nil || row.Kind != "skill" {
			t.Errorf("%+v leads nowhere: %v", row, err)
		}
		found = append(found, row.Name+": "+row.Detail)
	}
	if got, want := strings.Join(found, ", "), "deploy: Ship it, extra: Named in a list, review: The person's"; got != want {
		t.Fatalf("offered %q, not %q: %s", got, want, said)
	}
}

// It is asked on a private copy of the sign-in, of which nothing stays, and only of one who is signed in.
func TestAntigravityTellsWhatIsLeftOfThePlan(t *testing.T) {
	t.Parallel()
	h := startAntigravityHub(t, "ANTIGRAVITY_FAKE_ACCOUNTS=1")
	h.settled(t)
	if out := string(h.must("providers.usage", `{}`)); strings.Contains(out, "Session") {
		t.Fatalf("nobody is signed in: %s", out)
	}
	h.must("providers.sign-in", `{"provider":"antigravity"}`)
	h.must("providers.sign-in-code", `{"code":"4/good"}`)
	until(t, "it is signed in", func() bool { return h.settled(t).Ready })

	out := string(h.must("providers.usage", `{}`))
	last := 0
	for _, want := range []string{
		`"label":"Session","usedFraction":0.25,"resetsAt":"2026-12-23T15:00:00.000Z"`,
		`"label":"Weekly","usedFraction":0.5,`,
		`"label":"Claude and GPT weekly","usedFraction":0`,
		`"resetsAt":null`, `"email":"synthetic@example.com"`,
	} {
		at := strings.Index(out, want)
		if at < last {
			t.Fatalf("usage lacks %s, or has it too early: %s", want, out)
		}
		last = at
	}
	h.must("providers.usage", `{}`)
	log, _ := os.ReadFile(h.log)
	var asked []struct {
		Usage               []string
		Home, Gemini, Files string
	}
	for _, line := range strings.Split(string(log), "\n") {
		if strings.HasPrefix(line, `{"usage"`) {
			var one struct {
				Usage               []string
				Home, Gemini, Files string
			}
			if err := json.Unmarshal([]byte(line), &one); err != nil {
				t.Fatal(err)
			}
			asked = append(asked, one)
		}
	}
	if len(asked) != 1 {
		t.Fatalf("it was asked %d times within a minute", len(asked))
	}
	if one := asked[0]; strings.Join(one.Usage, " ") != "0o700 0o600" || one.Gemini != "" || one.Files != "1" {
		t.Fatalf("how it was asked: %+v", one)
	}
	if _, err := os.Stat(asked[0].Home); !os.IsNotExist(err) {
		t.Fatalf("the copy stayed: %v", err)
	}
}
