#!/bin/zsh
# run-folder-test.sh: a ./dev run that passed leaves no folder under the runs root, one that failed leaves its own
# (scripts/reap.sh takes it a day later: reap-test.sh), and a process started outside the run gets a TMPDIR that stays.
set -u
repo=${0:A:h:h}
T=$(mktemp -d "${TMPDIR:-/tmp}/run-folder.XXXXXX"); T=${T:A}
trap 'rm -rf "${T:?}"' EXIT
fails=0
ok() { print "PASS $1"; }
bad() { print "FAIL $1"; fails=$(( fails + 1 )); }
left() { print -rl -- "$1"/*-*(N/); }
dev() { env -u INTRA_RUN_DIR DEV_REAP=0 INTRA_RUN_ROOT="$1" "$repo/dev" "${@:2}" > "$1.log" 2>&1; }

# At once, each on a root of its own.
dev "$T/passes" setup & passes=$!
dev "$T/fails" check --no-such-word & fails_pid=$!
run=$(env INTRA_RUN_ROOT="$T/detach" python3 "$repo/scripts/run-guard.py" start $$ test)
env INTRA_RUN_DIR="$run" TMPDIR="$run/tmp" python3 "$repo/scripts/run-guard.py" detach -- sh -c 'printf %s "$TMPDIR" > "$0.new"; mv "$0.new" "$0"' "$T/tmpdir"

wait $passes && ok "./dev setup passes" || { bad "./dev setup failed"; tail -5 "$T/passes.log"; }
[[ -d $T/passes/keep ]] && ok "it had its folder under the root" || bad "it made no folder under the root"
[[ -z $(left "$T/passes") ]] && ok "a run that passed leaves nothing" || bad "a run that passed left $(left "$T/passes")"
wait $fails_pid && bad "./dev check --no-such-word passed" || ok "./dev check --no-such-word fails"
[[ $(left "$T/fails" | wc -l) -eq 1 ]] && ok "a run that failed leaves its folder" || bad "a run that failed left: $(left "$T/fails")"
for i in {1..100}; do [[ -f $T/tmpdir ]] && break; sleep 0.1; done
at=$(<"$T/tmpdir")
[[ -n $at && $at != $run/* && -d $at ]] && ok "work outside the run has a TMPDIR that stays" || bad "work outside the run has TMPDIR '$at'"
(( fails == 0 )) || { print "run-folder-test: $fails failure(s)"; exit 1; }
print "run-folder-test: all pass"
