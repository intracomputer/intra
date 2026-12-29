package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	terminalset "intra/contract/generated/terminal"
)

// What a person relies on in the Shell tab, on a real shell: the screen it draws, its size, a
// full-screen program and back, scrolling, a long paste, and its last words when it ends.
func TestTheShellTabIsARealTerminal(t *testing.T) {
	t.Parallel()
	run, call := terminalTestHub(t, true)
	do := func(route, params string) json.RawMessage {
		t.Helper()
		raw, rerr := call(run.Person, route, params)
		if rerr != nil {
			t.Fatalf("%s: %+v", route, rerr)
		}
		return raw
	}
	write := func(text string) {
		t.Helper()
		do(terminalset.RouteTerminalWrite, `{"id":"real","text":`+strconv0(text)+`}`)
	}
	read := func() terminalset.TerminalReadOutput {
		t.Helper()
		var out terminalset.TerminalReadOutput
		if err := json.Unmarshal(do(terminalset.RouteTerminalRead, `{"id":"real"}`), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	rows := func(out terminalset.TerminalReadOutput) []string {
		var all []string
		for _, line := range out.Screen.Lines {
			text := ""
			for _, run := range line {
				text += run.T
			}
			all = append(all, strings.TrimRight(text, " "))
		}
		return all
	}
	until := func(why string, seen func(terminalset.TerminalReadOutput) bool) terminalset.TerminalReadOutput {
		t.Helper()
		var out terminalset.TerminalReadOutput
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if out = read(); seen(out) {
				return out
			}
		}
		t.Fatalf("%s; the screen: %q", why, rows(out))
		return out
	}
	shows := func(line string) func(terminalset.TerminalReadOutput) bool {
		return func(out terminalset.TerminalReadOutput) bool {
			for _, row := range rows(out) {
				if row == line {
					return true
				}
			}
			return false
		}
	}

	folder := t.TempDir()
	do(terminalset.RouteTerminalStart, `{"id":"real","cwd":`+strconv0(folder)+`}`)
	write("exec /bin/sh\n")
	write("PS1='$ '; echo ready-$((40+2))\n")
	until("the shell never answered", shows("ready-42"))

	do(terminalset.RouteTerminalResize, `{"id":"real","cols":61,"rows":17}`)
	write("stty size\n")
	out := until("the shell did not get its new size", shows("17 61"))
	if out.Screen.Cols != 61 || out.Screen.Rows != 17 || len(out.Screen.Lines) != 17 {
		t.Fatalf("the grid is %dx%d with %d lines", out.Screen.Cols, out.Screen.Rows, len(out.Screen.Lines))
	}

	write("printf '\\033[1;31mred\\033[0m\\n'\n")
	until("red is not drawn red", func(out terminalset.TerminalReadOutput) bool {
		for _, line := range out.Screen.Lines {
			for _, run := range line {
				if run.T == "red" && run.Fg == "i1" && run.A == "b" {
					return true
				}
			}
		}
		return false
	})

	// A full-screen program takes the whole grid and gives the shell's screen back.
	write("printf '\\033[?1049h\\033[?1h\\033[2;3Hfull'; read x; printf '\\033[?1l\\033[?1049l'\n")
	until("no full-screen program", func(out terminalset.TerminalReadOutput) bool {
		return out.Screen.Alt && out.Screen.AppCursor && rows(out)[1] == "  full"
	})
	write("\n")
	until("the shell's screen did not come back", func(out terminalset.TerminalReadOutput) bool {
		return !out.Screen.Alt && !out.Screen.AppCursor && shows("17 61")(out)
	})

	// Dragging the window's edge, slowly and fast: the program is told of the last size, and its redraw fits it.
	program := `draw() { printf '\033[2J\033[H%s' "at $(stty size)"; }
trap draw WINCH; printf '\033[?1049h'; draw
while [ ! -e done ]; do sleep 0.05; done
printf '\033[?1049l'
`
	if err := os.WriteFile(filepath.Join(folder, "full"), []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	write("/bin/sh full\n")
	until("no full-screen program", shows("at 17 61"))
	for _, pause := range []time.Duration{40 * time.Millisecond, 0} {
		cols, rowsNow := 61, 17
		for i := 1; i <= 25; i++ {
			cols, rowsNow = 61+i, 17+i%9
			do(terminalset.RouteTerminalResize, fmt.Sprintf(`{"id":"real","cols":%d,"rows":%d}`, cols, rowsNow))
			time.Sleep(pause)
		}
		until("the program did not redraw at the last size", func(out terminalset.TerminalReadOutput) bool {
			return out.Screen.Alt && len(rows(out)) == rowsNow && rows(out)[0] == fmt.Sprintf("at %d %d", rowsNow, cols)
		})
		do(terminalset.RouteTerminalResize, `{"id":"real","cols":61,"rows":17}`)
		until("nor at the first again", shows("at 17 61"))
	}
	if err := os.WriteFile(filepath.Join(folder, "done"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	until("the shell's screen did not come back", func(out terminalset.TerminalReadOutput) bool { return !out.Screen.Alt })

	write("i=0; while [ $i -lt 100 ]; do i=$((i+1)); echo line-$i; done\n")
	until("the lines never came", shows("line-100"))
	do(terminalset.RouteTerminalScroll, `{"id":"real","delta":40}`)
	if out = read(); out.Screen.Offset != 40 || out.Screen.Cursor.Visible || shows("line-100")(out) || !shows("line-60")(out) {
		t.Fatalf("scrolled back %d of %d: %q", out.Screen.Offset, out.Screen.History, rows(out))
	}
	do(terminalset.RouteTerminalScroll, `{"id":"real","delta":-1000}`)
	if out = read(); out.Screen.Offset != 0 || !shows("line-100")(out) {
		t.Fatalf("not at the end again: %d %q", out.Screen.Offset, rows(out))
	}

	// More than a pty takes at once, to a program that starts reading late.
	paste := strings.Repeat(strings.Repeat("x", 63)+"\n", 900)
	write("stty -echo; echo qui''et; sleep 1; head -c 57600 | wc -c; stty echo\n")
	until("the shell still echoes", shows("quiet"))
	write(paste)
	until("the paste did not arrive whole", func(out terminalset.TerminalReadOutput) bool {
		for _, row := range rows(out) {
			if strings.TrimSpace(row) == fmt.Sprint(len(paste)) {
				return true
			}
		}
		return false
	})

	write("echo last-$((40+3)); exit\n")
	out = until("the ended shell still counts as running", func(out terminalset.TerminalReadOutput) bool { return !out.Alive })
	if !shows("last-43")(out) {
		t.Fatalf("its last words are lost: %q", rows(out))
	}
	if _, rerr := call(run.Person, terminalset.RouteTerminalWrite, `{"id":"real","text":"x"}`); rerr == nil || rerr.Code != unavailable {
		t.Fatalf("wrote to an ended shell: %+v", rerr)
	}
}
