#!/usr/bin/env zsh
# blood-memory-test.sh: the memory all Blood commands share (scripts/lib/blood-memory.py), on a stand-in for Blood that takes
# the megabytes it is told to. Each case has a book of its own, so they run side by side: about ten seconds. What a case needs to
# be so when the next one starts it waits for (on, told), and one that has to run until then is held (HOLD): on a busy Mac a second is
# not enough for a command to begin.
set -u
setopt no_bg_nice
repo=${0:A:h:h}
T=$(mktemp -d "${TMPDIR:-/tmp}/blood-memory.XXXXXX"); T=${T:A}
trap 'rm -rf "${T:?}"' EXIT
mkdir -p $T/bin
print -r -- '#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
void held(void) { char *go = getenv("HOLD"); for (int i = 0; go && access(go, F_OK) && i < 5000; i++) usleep(20000); }
int main(int n, char **a) { size_t z = atol(a[1]) << 20; if (n > 4) held(); char *p = malloc(z); for (size_t i = 0; i < z; i += 4096) p[i] = i ^ 91; held(); usleep(atof(a[2]) * 1e6); printf("done %d\n", p[4096]); return n > 3 ? atoi(a[3]) : 0; }' > $T/hold.c
cc -O0 -o $T/hold $T/hold.c || exit 1

# In a case: its own toolchain and book, and a Mac of 400 MB.
begin() { C=$T/$1; mkdir -p $C/v1; cp $T/hold $C/v1/blood; export INTRA_BLOOD_MEMORY=$C/book INTRA_BLOOD_PRETEND_GB=0.4 INTRA_BLOOD_SPARE_GB=0.001 INTRA_BLOOD_LOOK_GB=0.25; mkdir $C/book; }
took() { local one runs=(); for one in "${@:2}"; do runs+=($(( one * 1048576. ))); done; print $runs > $C/book/last-$1; }  # what it took in its last runs, in MB
hold() { python3 -I $repo/scripts/lib/blood-memory.py $1 $C/v1/blood "${@:2}" 3>&2; }
soon() { local by=$((SECONDS + 60)); while (( SECONDS < by )); do "$@" && return; sleep .05; done; print -u2 "never came: $*"; return 1; }
says() { grep -qsE "$1" $C/book/*[0-9](N) /dev/null; }
on() { local one; for one in "${@:2}"; do soon says "\"name\": \"$one\".*\"pid\": $([[ $1 == run ]] && print '[1-9]' || print '0\}')"; done; }  # run|wait <name>...
told() { local one; for one; do soon grep -qs waits $C/$one; done; }  # it said that it waits
is() { [[ $2 == ${~3} ]] && print "PASS $1" || { print "FAIL $1: wanted $3, got $2"; return 1; } }

waits() {
  begin waits; took a 200; took b 200; took c 200
  HOLD=$C/go hold a 150 0 > $C/a 2>&1 & HOLD=$C/go hold b 150 0 > $C/b 2>&1 & on run a b
  hold c 150 0 > $C/c 2>&1 & told c; touch $C/go; wait
  is "two that fit run together, and the third waits and says so once" "$(grep -c waits $C/a $C/b $C/c | paste -sd' ' - | sed "s|$C/||g") $(tail -1 $C/c)" "a:0 b:0 c:1 done 91"
}
spare() {
  begin spare; export INTRA_BLOOD_SPARE_GB=0.1; took a 100; took b 150; took c 250
  HOLD=$C/go hold a 100 0 > $C/a 2>&1 & on run a; hold b 150 0 > $C/b 2>&1; hold c 200 0 > $C/c 2>&1 & told c; touch $C/go; wait
  is "what would leave the Mac too little waits, what leaves it enough does not" "$(grep -c waits $C/b $C/c | sed 's/.*://' | paste -sd' ' -) $(tail -1 $C/c)" "0 1 done 91"
}
big() {
  begin big; local rc=0
  hold a 300 2 > $C/a 2>&1 || rc=$?
  is "a big process says so once and goes on" "$rc $(paste -sd' ' - < $C/a)" "0 blood: a: one process passed 0.25 GB; it goes on, but look at why done 91"
}
together() {
  begin together; local one; local -a six=(a b c d e f); for one in $six; do took $one 20; done
  for one in $six; do HOLD=$C/go hold $one 10 0 > $C/$one 2>&1 & done; on run $six; touch $C/go; wait
  is "as many run together as the memory holds: none waits for a place" "$(cat $C/$^six | sort -u)" "done 91"
}
behind() {
  begin behind; export INTRA_BLOOD_PRETEND_GB=8; took a 3000; took b 6000; took c 3000
  HOLD=$C/go hold a 10 0 0 late > $C/a 2>&1 & on run a; HOLD=$C/go hold b 10 0 > $C/b 2>&1 & told b
  hold c 10 0 > $C/c 2>&1; touch $C/go; wait
  is "one that fits begins, whatever waits before it" "$(<$C/c) $(tail -1 $C/b)" "done 91 done 91"
}
patient() {
  begin patient; export INTRA_BLOOD_PRETEND_GB=8 INTRA_BLOOD_PATIENT_S=0.1; took a 3000; took b 6000; took c 3000
  HOLD=$C/go hold a 10 0 0 late > $C/a 2>&1 & on run a; HOLD=$C/b-go hold b 10 0 0 late > $C/b 2>&1 & told b; sleep .2
  hold c 10 0 > $C/c 2>&1 & told c; touch $C/go; on run b; touch $C/b-go; wait
  is "one that has waited long is passed by none that came later" "$(head -1 $C/c) $(tail -1 $C/b) $(tail -1 $C/c)" "blood: c waits: b has waited longer done 91 done 91"
}
small() {
  begin small; local one; local -a six=(a b c d e f); for one in $six; do { hold $one 300 1; for _ in 1 2 3; do hold $one 10 .4; done; } > /dev/null 2>&1 & done; wait
  for one in $six; do HOLD=$C/go hold $one 10 0 > $C/$one 2>&1 & done; on run $six; touch $C/go; wait
  is "six that took much once, after a join, and little three times since run together" "$(cat $C/$^six | sort -u)" "done 91"
}
grows() {
  begin grows; took a 50; took b 50; took c 50
  export HOLD=$C/go
  hold a 200 5 0 late > $C/a 2>&1 & on run a; hold b 200 5 0 late > $C/b 2>&1 & on run b; hold c 200 5 0 late > $C/c 2>&1 & on run c; touch $C/go; wait
  is "of three that grew over what the Mac has the youngest starts again, and all end well" "$(tail -qn1 $C/a $C/b $C/c | paste -sd' ' -) $(grep -c 'starts again' $C/a) $(grep -c 'starts again' $C/c)" "done 91 done 91 done 91 0 1"
}
unknown() {
  begin unknown; took a 200; took x-1 230; took b 20
  HOLD=$C/go hold a 150 0 > $C/a 2>&1 & on run a
  hold "x 2" 20 0 > $C/x 2>&1 & hold new 20 0 > $C/new 2>&1 & told x new; hold b 20 0 > $C/b 2>&1; touch $C/go; wait
  is "one never seen counts as its package's greatest, or as much as one may take" "$(grep -c waits $C/x $C/new $C/b | sed 's/.*://' | paste -sd' ' -) $(grep -o 'about 0.[0-9]* GB' $C/x)" "1 1 0 about 0.2 GB"
}
quick() {
  begin quick; took a 200; hold b 10 0 > /dev/null 2>&1
  HOLD=$C/go hold a 150 0 > $C/a 2>&1 & on run a; hold b 10 0 > $C/b 2>&1; touch $C/go; wait
  is "one that is over at once is known the next time" "$(<$C/b)" "done 91"
}
alone() {
  begin alone; took a 900; local rc=0
  hold a 10 0 4 > $C/a 2>&1 || rc=$?
  is "one alone always runs, its exit is its own, and it leaves the book" "$rc $(ls $C/book | paste -sd' ' -)" "4 last-a lock"
}
killed() {
  begin killed; took a 240; took b 240
  hold a 200 30 > $C/a 2>&1 & local a=$!; on run a
  pkill -TERM -P $a; kill $a 2>/dev/null; hold b 200 0 > $C/b 2>&1; wait $a
  is "a stopped command takes its process along, and frees its place" "$(tail -1 $C/b) $(pgrep -f "$C/v1/blood 200 30" | wc -l | tr -d ' ')" "done 91 0"
}
orphans() {
  begin orphans; took a 240; took b 240
  sleep 90 & export INTRA_BLOOD_RUN=$!
  hold a 200 90 > $C/a 2>&1 & on run a; hold b 200 90 > $C/b 2>&1 & on wait b; local n=$SECONDS; kill $INTRA_BLOOD_RUN; wait
  is "one running and one waiting end with the script that started them" "$((SECONDS - n < 40)) $(pgrep -f "$C/v1/blood 200 90" | wc -l | tr -d ' ') $(grep -c done $C/a $C/b | sed 's/.*://' | paste -sd' ' -)" "1 0 0 0"
}
hung() {
  begin hung; local rc=0; export INTRA_BLOOD_HUNG_S=0.01 INTRA_BLOOD_LOOK_GB=9
  hold slow 1 3 > $C/slow 2>&1  # long by the clock, and it does next to nothing
  hold "test ui/app" 300 90 > $C/a 2>&1 || rc=$?  # filling its memory is work
  is "one that never ends is ended, by processor and not by the clock, as Blood's fault and by its name" "$rc $(tail -1 $C/slow) $(<$C/a)" "124 done 91 blood: test ui/app: Blood itself hung and was stopped*nothing of your change*"
}
want() { zsh -c 'python3 -I '$repo'/scripts/lib/blood-memory.py --want k $$ & until grep -qs done '$C/$1'; do sleep .1; done; kill $!' & }  # until <name> is made
asks() { grep -qs '"key": "k"' $C/book/takes-*[0-9](N) /dev/null; }
marks() {
  begin marks; local one; for one in a b; do took $one 240; done
  HOLD=$C/go hold a 20 0 > $C/a 2>&1 & on run a; INTRA_BLOOD_KEY=k hold b 20 0 > $C/b 2>&1 & on wait b
  want b; soon asks
  local says=$(python3 -c 'import glob, json, os; os.chdir(os.environ["INTRA_BLOOD_MEMORY"]); print(*sorted(f"{e["name"]} {e["key"]} {bool(e["pid"])}" for e in map(json.load, map(open, filter(str.isdigit, os.listdir())))), *(json.load(open(p))["key"] for p in glob.glob("takes-*[0-9]")))'); touch $C/go; wait
  hold a 1 0 > /dev/null 2>&1
  is "the book says who waits, and for what another one makes; nothing of it stays" "$says $(ls $C/book | grep -Ec '^[0-9]|^takes-')" "a None True b k False k 0"
}
cases=(marks waits together small quick behind patient spare big grows unknown alone killed orphans hung) pids=() rc=0
for one in $cases; do $one & pids+=($!); done
for one in $pids; do wait $one || rc=1; done
exit $rc
