#!/usr/bin/env zsh
# The hub's and the `intra` command's black-box tests (hub/*_test.go, hub/command), on the programs built from this
# checkout. They are written in Go and hold none of the hub: they start its programs and speak to them.
#
#   scripts/hub-tests.sh <pattern>           those the pattern names (go test -run) in a file of scripts/tests-that-stay.txt: a chat
#                                            runs no other (./dev check --full runs all)
#   scripts/hub-tests.sh speed [<folder>...]   how fast this hub is, beside others (`test-hub` and `intra` in a folder), in
#                                            about a minute. On a busy Mac it says nothing: it refuses over a load of 20
#
# Each test is a process of its own under a limit (scripts/hub-run.py). HUB_TEST_PARTS (default 16) is how many run at once.
set -eu
setopt extended_glob no_bg_nice
repo="${0:A:h:h}"
(( $# )) || { print -u2 "hub-tests: tests run by name: scripts/hub-tests.sh '^TestName$' (a pattern of go test -run)"; exit 2; }
others=()
if [[ ${1-} == speed ]]; then
  load=${$(sysctl -n vm.loadavg)[2]}
  (( load < 20 )) || { print -u2 "hub-tests: the Mac is busy (load $load): measure under 20"; exit 3; }
  for folder in "${@:2}"; do others+=("${folder:A}"); done
fi
cd "$repo"
# All that a test puts in the temp folder goes with the run. A run that is killed leaves it where scripts/reap.sh looks.
runs="${INTRA_RUN_ROOT:-/Volumes/IntraWork/runs}"
[[ -n ${INTRA_RUN_DIR:-} || ! -d $runs ]] || export TMPDIR="$runs"
work="$(mktemp -d "${TMPDIR:-/tmp}/hub.XXXXXX")"  # short: a socket lives in it
export TMPDIR="$work"
trap 'rm -rf "$work"' EXIT
trap 'exit 143' TERM INT HUP

# Each is made once for all checkouts (scripts/blood.sh); here they are only fetched, all at once.
node scripts/gen-contract.mjs >&2
made="$work/made" pids=()
mkdir -p "$made/app" "$made/tests"
# As in the app: the command and the contract beside the hub.
ln -s "$repo/contract" "$made/app/contract"
build() { scripts/blood.sh build "$@" >&2 & pids+=($!); }
# The hub's four share one copy, so they go one after the other.
( for one in "$made/app/hub" "$made/app/intra command" "$made/tests/test-hub test_hub" "$made/app/agents agents"; do scripts/blood.sh build hub ${=one} >&2 || exit 1; done ) & pids+=($!)
# The tests start the plug-ins' programs from the checkout's own folders.
# The browser's and computer use's programs are the Mac's alone.
for manifest in plugins/*/program/package.blood(N) plugins/*/blood/workspace.blood(N); do
  [[ $OSTYPE != darwin* && ${manifest:h:h:t} == (browser|computer) ]] || build "${manifest:h:h}"
done
for pid in $pids; do wait $pid || exit 1; done
ln "$made/app/intra" "$made/tests/intra"

export INTRA_HUB_PROGRAM="$made/app/hub" INTRA_CLI_PROGRAM="$made/app/intra" INTRA_TEST_HUB="$made/tests/test-hub" INTRA_AGENTS_PROGRAM="$made/app/agents"
if [[ ${1-} == speed ]]; then
  export INTRA_SPEED="${(j|:|)${:-$made/tests}}${others:+:${(j|:|)others}}"
  print "this checkout's${others:+, then ${(j:, :)others}}"
  cd hub && go test -count=1 -v -run '^TestHubSpeed$' .
  exit
fi
# A build tag nobody sets once kept twelve tests from running, and every run said it passed.
left=$(cd hub && go list -f '{{join .IgnoredGoFiles " "}}' ./... | xargs)
[[ -z $left ]] || { print -u2 "hub-tests: go leaves out $left: take its build tag off, or its tests never run"; exit 1; }
for one in GOCACHE GOMODCACHE GOPATH; do export $one="$(go env $one)"; done  # once, not by every test
# What can't compile anywhere but on a Mac is taken for deleted elsewhere: the script rooms are the browser's program.
overlay=()
if [[ $OSTYPE != darwin* ]]; then
  print -r -- "{\"Replace\":{\"$repo/hub/browser_room_test.go\":\"\"}}" > "$work/overlay.json"
  overlay=(-overlay="$work/overlay.json")
fi
rc=0 found=0
for package in . ./command; do
  name="hub${package#.}" program="$work/${${package:t}/#./hub}.test"
  ( cd hub && go vet $overlay "$package" && go test $overlay -c -o "$program" "$package" ) || exit 1
  tests=(${(f)"$(cd "hub/$package" && "$program" -test.list "${1:-.}" | grep '^Test' || true)"})
  if [[ ${INTRA_TESTS_WHOLE:-} != 1 ]]; then
    stays=(${(f)"$(cd "$repo" && grep -h '^func Test' $(grep '^hub/.*_test\.go$' scripts/tests-that-stay.txt) | sed -E 's/^func (Test[A-Za-z0-9_]*).*/\1/')"})
    tests=(${tests:*stays})
  fi
  (( ${#tests} )) || continue
  (( found += ${#tests} ))
  mkdir "$program.said"
  ( cd "hub/$package" && exec "$repo/scripts/hub-run.py" "$name" "$program" "$program.said" "${HUB_TEST_PARTS:-16}" "${tests[@]}" ) || rc=1
done
(( found )) || { print -u2 "hub-tests: no test that a chat may run is named so: drive it in the test app (./dev qa up). Only the tests of security checks, the person's data and the updater run while a change is made (scripts/tests-that-stay.txt)."; exit 2; }
exit $rc
