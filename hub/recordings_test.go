package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Plays that change the program they run on, so nothing else runs beside them: it is started again, or
// the CLI all its chats share ends.
var playsAlone = []string{"opencode2_resume_after_restart.opencode", "provider_thread_resume.codex", "provider_thread_resume.cursor", "claude_subagent_resume_after_restart.claude"}

// Plays of a session that is let go of.
var playsIdle = []string{"claude_idle_resume.claude", "claude_compact_after_resume_wake.claude"}

// Plays recorded under the ids of another one, which can't be in one database with it.
var playsTwice = []string{"claude_compact_after_peer_turn_no_echo.claude", "codex_model_reroute.codex",
	"opencode2_missing_step_usage.opencode", "queued_cancelled_while_active.codex"}

// Pi's recordings all keep their session in one file, so no two can be in one database. Claude's one of them
// says a message under the id another one does.
var playsApart = []string{"simple.pi", "multi_turn.pi", "message_steering.pi", "provider_thread_resume.pi", "turn_interrupt_mid_tool.pi",
	"thread_rollback.pi", "thread_rollback_after_stop.pi", "pi_compaction.pi", "pi_late_extension_output.pi", "claude_compact_between_turns.claude"}

// Plays that don't come out as T3 expects yet, each under what is wrong. One that does is taken off.
var playsThatFail = map[string]string{
	"queued_cancelled_while_active.codex":                "T3's own server queues the message; ours comes from the person",
	"stop_background_work_after_failed_turn.acpRegistry": "a command that a failed turn left at work isn't shown as one that goes on",
	"stop_background_work_after_release.acpRegistry":     "a command that a failed turn left at work isn't shown as one that goes on",
	"opencode2_revert.opencode":                          "Intra's core can't rewind a chat yet",
	"thread_rollback.claude":                             "Intra's core can't rewind a chat yet",
	"thread_rollback.codex":                              "Intra's core can't rewind a chat yet",
	"thread_rollback_after_restart.codex":                "Intra's core can't rewind a chat yet",
	"thread_rollback_to_stopped_turn.codex":              "Intra's core can't rewind a chat yet",
	"thread_rollback.pi":                                 "Intra's core can't rewind a chat yet",
	"thread_rollback_after_stop.pi":                      "Intra's core can't rewind a chat yet",
}

// A race T3's replay always wins, being over before git is: neither program has a checkpoint wait for an
// agent left in the background. Nothing else may be wrong with the play.
const nestedAgentsPlay, nestedAgentsRace = "opencode2_nested_background.opencode", "the run's capture waits for the grandchild"

// TestRecordings plays every conversation T3 Code recorded for our providers through the Agents
// program, and holds it to what T3 expects (plugins/agents/test/recorded.ts). One of them:
//
//	go -C hub test -count=1 -run 'Recordings/claude_idle_resume' .
func TestRecordings(t *testing.T) {
	t.Parallel()
	runner, _ := filepath.Abs("../plugins/agents/test/recorded.ts")
	out, err := exec.Command("node", runner, `{"list":true,"db":":memory:"}`).Output()
	var all []string
	if err != nil || json.Unmarshal(out, &all) != nil {
		t.Fatalf("the list of plays: %s (%v)", out, err)
	}
	asked := playsAsked(all)
	in := func(some []string) (found []string) {
		for _, name := range asked {
			if slices.Contains(some, name) {
				found = append(found, name)
			}
		}
		return found
	}
	var together []string
	for _, name := range asked {
		if !slices.Contains(playsAlone, name) && !slices.Contains(playsIdle, name) && !slices.Contains(playsTwice, name) && !slices.Contains(playsApart, name) {
			together = append(together, name)
		}
	}
	wrong := map[string]string{}
	h, plays := startPlaysHub(t)
	h.play(t, runner, plays, together, 8, wrong)
	h.play(t, runner, plays, in(playsAlone), 1, wrong)
	if twice := in(playsTwice); len(twice) > 0 {
		h, plays := startPlaysHub(t)
		h.play(t, runner, plays, twice, 4, wrong)
	}
	if idle := in(playsIdle); len(idle) > 0 {
		h, plays := startPlaysHub(t, "INTRA_SESSION_IDLE_MS=300")
		h.play(t, runner, plays, idle, 1, wrong)
	}
	for _, name := range in(playsApart) {
		// Its second run is after Pi was let go of.
		var idle []string
		if name == "provider_thread_resume.pi" {
			idle = []string{"INTRA_SESSION_IDLE_MS=300"}
		}
		h, plays := startPlaysHub(t, idle...)
		h.play(t, runner, plays, []string{name}, 1, wrong)
	}
	for _, name := range asked {
		t.Run(name, func(t *testing.T) {
			why, ran := wrong[name]
			known := playsThatFail[name]
			switch {
			case !ran:
				t.Fatal("it did not run to its end")
			case name == nestedAgentsPlay && strings.Contains(why, nestedAgentsRace):
				t.Skip(why)
			case why != "" && known == "":
				t.Fatal(why)
			case why != "":
				t.Skipf("%s: %s", known, why)
			case known != "":
				t.Fatalf("it comes out right now: take it off the list (%s)", known)
			}
		})
	}
}

// playsAsked leaves out what `-run` does, which else only leaves out the last look at each.
func playsAsked(all []string) []string {
	for _, arg := range os.Args {
		if _, one, found := strings.Cut(arg, "Recordings/"); found && strings.HasPrefix(arg, "-test.run") {
			return slices.DeleteFunc(slices.Clone(all), func(name string) bool { return !strings.Contains(name, strings.Trim(one, "^$")) })
		}
	}
	return all
}

type playsHub struct {
	*engineHub
	root string
}

func startPlaysHub(t *testing.T, more ...string) (playsHub, string) {
	t.Helper()
	test, _ := filepath.Abs("../plugins/agents/test")
	root, plays := t.TempDir(), t.TempDir()
	env := append([]string{
		"INTRA_AGENTS_MOCK=", "INTRA_CLAUDE_MANIFEST_URL=", "REPLAY_PLAYS=" + plays,
		"CLAUDE_CODE_TMPDIR=" + t.TempDir(), "CLAUDE_CONFIG_DIR=" + t.TempDir(),
		"INTRA_CLAUDE_BINARY=" + filepath.Join(test, "claude.py"),
		"INTRA_CODEX_BINARY=" + filepath.Join(test, "codex.py"),
		"INTRA_MUSE_BINARY=" + filepath.Join(test, "muse.py"),
		"INTRA_OPENCODE_BINARY=" + filepath.Join(test, "opencode.py"),
		"INTRA_KIRO_BINARY=" + filepath.Join(test, "kiro.py"),
		"INTRA_CURSOR_BINARY=" + filepath.Join(test, "cursor.py"),
		"INTRA_FX_BINARY=" + filepath.Join(test, "fx.py"),
		"INTRA_PI_BINARY=" + filepath.Join(test, "pi.py"),
		"INTRA_OTHER_AGENTS=" + filepath.Join(test, "others"),
	}, more...)
	h := startEngineHubAt(t, root, map[string][]string{"agents": env})
	h.must("threads.list", `{}`)
	return playsHub{h, root}, plays
}

func (h playsHub) database(t *testing.T) (found string) {
	t.Helper()
	_ = filepath.WalkDir(h.root, func(path string, _ os.DirEntry, _ error) error {
		if filepath.Base(path) == "threads.sqlite" {
			found = path
		}
		return nil
	})
	if found == "" {
		t.Fatal("the Agents program made no threads.sqlite")
	}
	return found
}

// play runs the plays, so many at once, and puts what is wrong with each in `wrong`.
func (h playsHub) play(t *testing.T, runner, plays string, names []string, atOnce int, wrong map[string]string) {
	t.Helper()
	if len(names) == 0 {
		return
	}
	asked, _ := json.Marshal(map[string]any{
		"url": h.run.URL, "token": h.run.Person, "db": h.database(t), "plays": plays, "work": t.TempDir(), "at_once": atOnce, "names": names})
	node := exec.Command("node", runner, string(asked))
	node.Stderr = os.Stderr
	in, _ := node.StdinPipe()
	out, _ := node.StdoutPipe()
	if err := node.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		var line struct {
			Name, Wrong, Restart string
			Ms                   int
		}
		if err := json.Unmarshal(lines.Bytes(), &line); err != nil {
			t.Errorf("the runner said %s", lines.Text())
			continue
		}
		if line.Restart != "" {
			program := h.run.Programs.Program("agents", "routes")
			before := program.PID()
			if err := syscall.Kill(before, syscall.SIGKILL); err != nil {
				t.Error(err)
			}
			until(t, "the program is gone", func() bool { return gone(before) })
			h.must("threads.list", `{}`)
			_, _ = io.WriteString(in, "started\n")
			continue
		}
		t.Logf("%5d ms  %s", line.Ms, line.Name)
		wrong[line.Name] = line.Wrong
	}
	if err := node.Wait(); err != nil {
		t.Errorf("the runner: %v", err)
	}
}

// The CLI of an app that is gone ends, also where a play holds it: 25 of them once ran on for hours.
func TestAHeldStandInEndsWithItsApp(t *testing.T) {
	t.Parallel()
	recording := recordingOf(t, "t3code/multi_turn/claude_transcript")
	plays, work := t.TempDir(), filepath.Join(t.TempDir(), "held")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	play, _ := json.Marshal(map[string]any{"recording": recording, "held": []string{"assistant"}, "permission": false})
	writeTree(t, plays, map[string]string{"held.json": string(play)})
	program, _ := filepath.Abs("../plugins/agents/test/claude.py")
	cli := exec.Command(program, "--model", "claude-sonnet-4-6")
	cli.Dir, cli.Env, cli.Stderr = work, append(os.Environ(), "REPLAY_PLAYS="+plays, "CLAUDE_CONFIG_DIR="+t.TempDir()), os.Stderr
	in, _ := cli.StdinPipe()
	if err := cli.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = cli.Wait(); close(ended) }()
	t.Cleanup(func() { _ = cli.Process.Kill(); <-ended })
	_, _ = io.WriteString(in, `{"type":"user","message":{"role":"user","content":"Respond with exactly: first fixture turn complete"}}`+"\n")
	until(t, "it is held", func() bool {
		_, err := os.Stat(filepath.Join(plays, "held.held"))
		fault, _ := os.ReadFile(filepath.Join(plays, "held.fault"))
		if len(fault) > 0 {
			t.Fatalf("the play: %s", fault)
		}
		return err == nil
	})
	_ = in.Close()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits on, and nobody is left to let it go")
	}
}
