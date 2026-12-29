#!/usr/bin/env zsh
# The proof of the tests' limits (scripts/lib/limit.py), on a made-up test program run as the hub's (scripts/hub-run.py), with limits
# of seconds: one that waits for what never comes ends soon and says where it stood, so does one that moves and never arrives, one that
# gets no processor for longer than both passes, all that a test started goes with it, and the others go on beside them.
set -eu
setopt null_glob
repo="${0:A:h:h}"
at="$(mktemp -d "${TMPDIR:-/tmp}/limit-test.XXXXXX")" at="${at:A}" spins=()
trap 'kill -KILL $spins 2>/dev/null; rm -rf "$at"' EXIT
print 'module limits\n\ngo 1.21' > "$at/go.mod"
cat > "$at/limits_test.go" <<'GO'
package limits

import ("fmt"; "net"; "os"; "os/exec"; "syscall"; "testing"; "time")

func answer(from net.Conn) { from.Read(make([]byte, 1)) }
func TestStuck(t *testing.T) { left(t, "stuck"); silent, _ := net.Listen("tcp", "127.0.0.1:0"); call, _ := net.Dial("tcp", silent.Addr().String()); answer(call) }
func TestNeverArrives(t *testing.T) { for { for from := time.Now(); time.Since(from) < 30*time.Millisecond; {}; time.Sleep(100 * time.Millisecond) } }
func TestLooksAgainForever(t *testing.T) { for { time.Sleep(50 * time.Millisecond) } }
func TestStarved(t *testing.T) {
	os.WriteFile(os.Getenv("LEFT")+"/pid", []byte(fmt.Sprintln(os.Getpid())), 0o644)
	for { if _, err := os.Stat(os.Getenv("LEFT") + "/held"); err == nil { break } }
	var used syscall.Rusage
	for used.Utime.Sec < 1 { syscall.Getrusage(0, &used) }
}
func TestWorks(t *testing.T) { left(t, "works") }
func TestLeftOut(t *testing.T) { t.Skip("not here") }
func TestRed(t *testing.T) { t.Error("two is not three") }
// A process in a group of its own, whose parent is gone.
func left(t *testing.T, name string) {
	one := exec.Command("/bin/sh", "-c", "python3 -c 'import os, sys, time; print(os.getpid(), file=open(sys.argv[1], \"w\")); time.sleep(300)' "+os.Getenv("LEFT")+"/"+name+" &")
	one.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := one.Run(); err != nil { t.Fatal(err) }
	for { if out, _ := os.ReadFile(os.Getenv("LEFT") + "/" + name); len(out) > 1 { return }; time.Sleep(10 * time.Millisecond) }
}
GO
( cd "$at" && go test -c -o t . )
fails=0
# says <what> <a test of it>
says() { if eval "$2"; then print "PASS $1"; else print -u2 "FAIL $1"; fails=$((fails + 1)); fi; }
export LEFT="$at" INTRA_LIMIT_HUB="2 5 60"
mkdir "$at/said" "$at/starved"
"$repo/scripts/hub-run.py" made-up "$at/t" "$at/said" 8 TestStuck TestNeverArrives TestLooksAgainForever TestWorks TestLeftOut TestRed > "$at/out" && rc=0 || rc=$?
out="$(<"$at/out")"
says "a run with a red test is red" "(( $rc ))"
says "a stuck test ends, and says where it stood" '[[ $out == *"FAIL: TestStuck ("*"stood still for 2 s"*"it stood at: IO wait, in answer (limits_test.go:5), from TestStuck (limits_test.go:6)"* ]]'
says "one that only looks again and again ends too" '[[ $out == *"FAIL: TestLooksAgainForever ("*"stood still for 2 s"* ]]'
says "one that moves and never arrives ends" '[[ $out == *"FAIL: TestNeverArrives ("*"over its 5 s"* ]]'
says "the others go on, and each is counted" '[[ $out == *"made-up: 1 passed, 1 skipped, 4 failed, of 6"*"  TestLeftOut"* && $out == *"two is not three"* ]]'
says "the slowest are named" '[[ $out == *"slowest: TestNeverArrives 5."* ]]'
for one in stuck works; do says "what $one started is gone" "! kill -0 $(<"$at/$one") 2>/dev/null"; done
# Every processor is taken by programs behind all others, and the test is held behind those for longer than any limit but the hard one.
for one in {1..$(( $(sysctl -n hw.ncpu) + 2 ))}; do nice -n 19 perl -e 'alarm 20; 1 while 1' & spins+=($!); done
"$repo/scripts/hub-run.py" made-up "$at/t" "$at/starved" 1 TestStarved > "$at/out" 2>&1 & run=$!
until [[ -s $at/pid ]]; do sleep 0.05; done
taskpolicy -b -p "$(<"$at/pid")"; touch "$at/held"
sleep 7
taskpolicy -B -p "$(<"$at/pid")" 2>/dev/null || true
wait $run && rc=0 || rc=$?
says "one that gets no processor passes" "(( ! $rc ))"
took="${$(<"$at/out")##*of 1 \(}"
says "and it got none for long: ${took%%\)*}" "(( ${took%%s*} >= 7 ))"
(( ! fails )) && print "limit-test: all pass" || { print -u2 "limit-test: $fails failed"; print -ru2 -- "$out"; exit 1; }
