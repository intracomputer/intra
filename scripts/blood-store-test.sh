#!/usr/bin/env zsh
# The proof of blood.sh's store limit (#2376), on a made-up copy folder: a store past the limit starts
# fresh once and the build after it passes; one another command is using stays; so does one within it. And of its
# warm start: a copy with no store begins with another checkout's, but never with one in use or a too big one. One that fell
# behind goes on from another checkout's that is nearer, and one that did not stays. And of the lists that Blood leaves beside its
# objects (blood-lists.py): those the last two runs of a command wrote or read stay, one that a command at work may have made too.
set -eu
setopt extended_glob
repo="${0:A:h:h}"
at="$(mktemp -d "${TMPDIR:-/tmp}/blood-store.XXXXXX")" at="${at:A}"  # Blood reads no packages behind a link
trap 'rm -rf "$at"' EXIT
fail() { print -u2 "blood-store-test: $1"; [[ -f $at/said ]] && cat "$at/said" >&2; exit 1; }
cp -cR "${INTRA_BLOOD_PKG_CACHE:-$HOME/Library/Caches/intra-blood/pkgs}" "$at/pkgs"
export INTRA_BLOOD_PKG_CACHE="$at/pkgs" INTRA_BLOOD_STORE_MB=100000 DEV_CACHE=0  # a kept program would leave the store alone
export INTRA_BLOOD_SPARE_GB=0 INTRA_BLOOD_MEMORY="$at/memory"  # one small program waits for no other
blood() { "$repo/scripts/blood.sh" "$@" 2>"$at/said"; }
build() { blood build "$repo/plugins/git" "$at/program" || fail "the build failed"; [[ -x $at/program ]] || fail "no program"; }
fresh() { [[ "$(<"$at/said")" == *"starts fresh"* ]]; }
# A file that only a store left alone still has; and the last measure, made old.
fill() { mkfile 200m "$store/filler"; touch -t 202001010000 "$store:h/store-size"; }

build
store=( "$at"/work/git-*/.blood/store-main ); store="$store[1]"
[[ -d $store ]] || fail "no store at $store"
build
touch -t 202001010000 "$store:h/store-size"
build

# The lists of old builds. Four builds of one source only read theirs, and those stay; one of no build goes.
lists="$store/k2-objects/object_receipt"
of_ours=( "$lists"/*.k2g(N:t) )
(( $#of_ours )) || fail "Blood leaves no lists any more: blood-lists.py has nothing to do"
old() { mkfile 1m "$lists/$1.k2g"; touch -t 202001010000 "$lists/$1.k2g"; }
old no-build
build
[[ ! -e $lists/no-build.k2g ]] || fail "the list of an old build stayed"
sleep 600 & holder=$!
trap 'kill $holder 2>/dev/null; rm -rf "$at"' EXIT
: > "$store:h/at-work/$holder"
sleep 1; mkfile 1m "$lists/of-the-one-at-work.k2g"; old no-build
build
[[ -e $lists/of-the-one-at-work.k2g && ! -e $lists/no-build.k2g ]] || fail "beside a command at work: its list went, or an older one stayed"
kill $holder; wait $holder 2>/dev/null || true
trap 'rm -rf "$at"' EXIT
build
[[ ! -e $lists/of-the-one-at-work.k2g ]] || fail "the list of a command that is over stayed"
for one in $of_ours; do [[ -e $lists/$one ]] || fail "a list went that every build reads: $one"; done
# Without them it is the same program.
sum="$(shasum < "$at/program")"
rm "$lists"/*.k2g
build
[[ "$(shasum < "$at/program")" == "$sum" ]] || fail "without the lists of the build before it is another program"

# The copy becomes another checkout's, and this one has none.
other="$at/work/git-other"
mkdir -p "$at/elsewhere/plugins/git"
mv "$store:h:h" "$other"
print -r -- "$at/elsewhere/plugins/git" > "$other/.from"
touch "$other/.blood/store-main/of-the-other"
build
[[ -e $store/of-the-other ]] || fail "a new checkout began with an empty store"
[[ -e $other/.blood/store-main/of-the-other && -z $store:h/warm.*(#qN) ]] || fail "the other checkout's store went, or a half copy is left"
rm -rf "$store:h:h"
INTRA_BLOOD_STORE_MB=2 blood check "$repo/plugins/git" || fail "the check failed"
[[ -d $store && ! -e $store/of-the-other ]] || fail "a store near the limit was copied"
rm -rf "$store:h:h"
perl -e 'use Fcntl ":flock"; open(my $f, ">>", $ARGV[0]); flock($f, LOCK_SH); open(my $r, ">", $ARGV[1]); close $r; sleep 600' "$other/.blood/store-use" "$at/held" &
holder=$!
trap 'kill $holder 2>/dev/null; rm -rf "$at"' EXIT
until [[ -e $at/held ]]; do sleep 0.05; done
build
[[ -d $store && ! -e $store/of-the-other ]] || fail "a store in use was copied"
kill $holder
trap 'rm -rf "$at"' EXIT
# One that another new checkout is copying is waited for.
rm -rf "$store:h:h" "$at/held"
perl -e 'use Fcntl ":flock"; open(my $f, ">>", $ARGV[0]); flock($f, LOCK_EX); for (@ARGV[1, 2]) { open(my $r, ">", $_); close $r } sleep 4; unlink $ARGV[1]' "$other/.blood/store-use" "$other/.blood/copied" "$at/held" &
until [[ -e $at/held ]]; do sleep 0.05; done
build
[[ -e $store/of-the-other ]] || fail "two new checkouts at once: the second began without the store the first was copying"
# The tests of many packages begin together in one new checkout, with a stand-in for Blood: one of them copies, once.
of="$at/work/agents-other"
mkdir -p "$at/elsewhere/plugins/agents" "$of/.blood/store-main/"{1..40}/{1..40} "$at/blood/toolchains/v$(<"$repo/plugins/blood-sdk/VERSION")"
print -r -- "$at/elsewhere/plugins/agents" > "$of/.from"
print 100 > "$of/.blood/store-size"
print -r '#!/bin/sh
echo ok' > "$at/blood/toolchains/v$(<"$repo/plugins/blood-sdk/VERSION")/blood"
chmod +x "$at"/blood/toolchains/*/blood
BLOOD_HOME="$at/blood" blood test "$repo/plugins/agents" > "$at/parts" 2>&1 || fail "the tests of many packages failed: $(<"$at/parts")"
[[ $(grep -c ': ok$' "$at/parts") -gt 5 && "$(<"$at/parts")" != *": rm:"* && "$(<"$at/parts")" != *": mv:"* ]] || fail "the parts of one command copied beside each other: $(<"$at/parts")"
rm -rf "$of"
mine=( "$at"/work/agents-*/.blood )
# Blood refuses tests while another command moves the store. They are asked for again; when that never helps, the words say so.
print -r '#!/bin/sh
[ "$1" = test ] || { echo "a red package"; [ ! -e .blood/red ] || [ $# = 2 ] && [ "$(cat .blood/red 2>/dev/null)" != "$2" ]; exit; }
n=$(cat .blood/asked 2>/dev/null || echo 0); echo $((n + 1)) > .blood/asked
[ $n -ge $(cat .blood/refused) ] || { echo "refused request: superseded K2 test selection"; echo "listed=0 picked=0 executed=0 passed=0 failed=0 skipped=0 refused=1"; exit 1; }
echo ok' > "$(print "$at"/blood/toolchains/*/blood)"
print 3 > "$mine/refused"
BLOOD_HOME="$at/blood" blood test "$repo/plugins/agents" sdk > "$at/parts" 2>&1 || fail "tests that were refused three times were not run: $(<"$at/parts")"
[[ "$(<"$at/parts")" == ok ]] || fail "tests refused and then run say more than their result: $(<"$at/parts")"
(( $(<"$mine/asked") == 4 )) || fail "tests refused three times were asked for $(<"$mine/asked") times"
rm "$mine/asked"; print 99 > "$mine/refused"
! BLOOD_HOME="$at/blood" blood test "$repo/plugins/agents" sdk > "$at/parts" 2>&1 || fail "tests that never ran passed"
[[ "$(<"$at/parts")" == *"nothing of your change"* && $(<"$mine/asked") == 5 ]] || fail "tests that never ran do not say so: $(<"$at/parts")"
# The check before the tests finds a package red: another one's tests run, its own do not and show the check's words.
print 0 > "$mine/refused"; rm "$mine/asked"; print other > "$mine/red"
BLOOD_HOME="$at/blood" blood test "$repo/plugins/agents" sdk > "$at/parts" 2>&1 && [[ "$(<"$at/parts")" == ok ]] || fail "another package's fault ends these tests: $(<"$at/parts")"
rm "$mine/asked"; print sdk > "$mine/red"
! BLOOD_HOME="$at/blood" DEV_CACHE=0 blood test "$repo/plugins/agents" sdk > "$at/parts" 2>&1 || fail "the tests of a package that does not compile passed"
[[ "$(<"$at/parts")" == "a red package" && ! -e $mine/asked ]] || fail "the tests of a package that does not compile ran: $(<"$at/parts")"
rm "$mine/red"
# And with Blood itself: a case of an enum goes and is still named. A test build of that checks the package anew for each of its tests,
# without an end when it is a large one, so none may begin.
mkdir -p "$at/tiny/program"
print 'Package { name: "program" }' > "$at/tiny/program/package.blood"
print -r 'pub enum Kept { Page, History }
pub fn name_of(k: Kept) -> str { match k { .Page => "page", .History => "history" } }
pub fn main() -> u8 { 0 }' > "$at/tiny/program/main.blood"
print -r 'test "one" { assert name_of(.Page) == "page" }' > "$at/tiny/program/main_tests.blood"
blood test "$at/tiny" > "$at/parts" || fail "a small program's test fails"
sed -i '' 's/, History }/ }/' "$at/tiny/program/main.blood"
! blood test "$at/tiny" > "$at/parts" || fail "a program that does not compile passed its tests"
[[ "$(<"$at/parts")" == *"no variant \`History\` on Kept"*"program/main.blood"* && "$(<"$at/parts")" != *listed=* ]] || fail "the tests of a program that does not compile began, or its fault is not named: $(<"$at/parts")"
rm -rf "$at"/work/tiny-*
# Another program of the workspace has a store of its own, which begins as a clone of the workspace's and leaves that one alone.
print 100 > "$mine/store-size"
print -r '#!/bin/sh
touch .blood/store-main/of-the-second
while [ $# -gt 0 ]; do [ "$1" != -o ] || cp /usr/bin/true "$2"; shift; done' > "$(print "$at"/blood/toolchains/*/blood)"
BLOOD_HOME="$at/blood" blood build "$repo/plugins/agents" "$at/second-program" mock || fail "another program of a workspace does not build"
second=( "$at"/work/agents.mock-*/.blood/store-main(N) )
[[ -e $second/of-the-second && -d $second/40/40 ]] || fail "another program of a workspace has no store of its own, or an empty one"
[[ ! -e $mine/store-main/of-the-second ]] || fail "another program of a workspace was built in the workspace's own store"
rm -rf "$second:h:h"
[[ -d $mine/store-main/40/40 && ! -e $mine/store-main/store-main && -z $mine/warm.*(#qN) ]] || fail "the parts of one command left a broken copy"
rm -rf "$mine:h"

# A checkout that writes its store all the time, a new one beginning beside it over and over, and a stand-in for Blood that writes
# in pairs: a store copied while it was written has half of one.
print -r '#!/bin/sh
mkdir -p .blood/store-main
for n in 1 2 3 4; do touch .blood/store-main/$$.$n.one; sleep 0.05; touch .blood/store-main/$$.$n.two; done' > "$(print "$at"/blood/toolchains/*/blood)"
mkdir -p "$at/second/plugins" "$at/second/contract"
cp -cR "$repo/scripts" "$at/second/"
cp -cR "$repo/contract/generated" "$at/second/contract/"
cp -cR "$repo/plugins/"{blood-sdk,blood-git,git} "$at/second/plugins/"
halves() { local one; for one in "$1"/*.one(N); do [[ -e ${one%one}two ]] || print -r -- "$one"; done; }
mv "$other" "$at/other-away"; mv "$store:h:h" "$at/store-away"
BLOOD_HOME="$at/blood" "$at/second/scripts/blood.sh" check "$at/second/plugins/git" >/dev/null 2>"$at/said" || fail "the stand-in failed"
writer=( "$at"/work/git-*/.blood ); writer="$writer[1]"
( for i in {1..12}; do print 100 > "$writer/store-size"; BLOOD_HOME="$at/blood" "$at/second/scripts/blood.sh" check "$at/second/plugins/git" || exit 1; done ) >"$at/first" 2>&1 &
first=$! copied=0
while kill -0 $first 2>/dev/null; do
  rm -rf "$store:h:h"
  BLOOD_HOME="$at/blood" blood check "$repo/plugins/git" || fail "a new checkout beside one that writes failed"
  [[ -z "$(halves "$store")" ]] || fail "a store was copied while it was written: $(halves "$store")"
  (( $(ls "$store" | wc -l) <= 8 )) || (( ++copied ))
done
wait $first || fail "the checkout that writes failed: $(<"$at/first")"
(( copied )) || fail "no new checkout copied the store between two writes, so this proved nothing"
rm -rf "$writer:h" "$store:h:h"; mv "$at/other-away" "$other"; mv "$at/store-away" "$store:h:h"

# A store that fell behind main, and another checkout's that made just this. In turn: its own is as near; the other's is in use; it is free.
behind() { sed -i '' -E 's/": "[0-9a-f]{16}"/": "0"/g' "$store:h"/went/*; }
rm -f "$store/of-the-other"; touch "$store/of-this-one"
cp -cR "$store:h/went" "$other/.blood/"
build
[[ -e $store/of-this-one ]] || fail "a store as near as another checkout's went"
behind; rm -f "$at/held"
perl -e 'use Fcntl ":flock"; open(my $f, ">>", $ARGV[0]); flock($f, LOCK_SH); open(my $r, ">", $ARGV[1]); close $r; sleep 600' "$other/.blood/store-use" "$at/held" &
holder=$!
trap 'kill $holder 2>/dev/null; rm -rf "$at"' EXIT
until [[ -e $at/held ]]; do sleep 0.05; done
build
[[ -e $store/of-this-one ]] || fail "a store that fell behind went, and there was no other to take"
kill $holder
trap 'rm -rf "$at"' EXIT
behind
build
[[ -e $store/of-the-other && ! -e $store/of-this-one ]] || fail "a store that fell behind was gone on with, and a nearer one was there"
[[ -e $other/.blood/store-main/of-the-other ]] || fail "the nearer store went from its checkout"
for i in {1..60}; do [[ -n $store:h/behind.*(#qN) ]] || break; sleep 0.5; done
[[ -z $store:h/behind.*(#qN) ]] || fail "the store that fell behind is left"

rm -rf "$other"

# Two commands at once, and the store passes the limit meanwhile. The first has a stand-in for Blood that works until
# the second is over, so they overlap however fast they are.
print -r '#!/bin/sh
touch .blood/began
until [ -e .blood/end ]; do sleep 0.05; done
while [ $# -gt 0 ]; do [ "$1" != -o ] || cp /usr/bin/true "$2"; shift; done' > "$(print "$at"/blood/toolchains/*/blood)"
BLOOD_HOME="$at/blood" "$repo/scripts/blood.sh" build "$repo/plugins/git" "$at/other" >"$at/first" 2>&1 &
first=$!
until [[ -e $store:h/began ]]; do kill -0 $first 2>/dev/null || fail "the first command ended early: $(<"$at/first")"; sleep 0.05; done
trap 'touch "$store:h/end"; wait $first 2>/dev/null; rm -rf "$at"' EXIT
export INTRA_BLOOD_STORE_MB=$(( $(<"$store:h/store-size") + 100 ))
fill
build
fresh && fail "a store in use was started fresh"
[[ -f $store/filler ]] || fail "a store in use went"
touch "$store:h/end"
wait $first || fail "the command beside it failed: $(<"$at/first")"
trap 'rm -rf "$at"' EXIT
[[ "$(<"$at/first")" == *"starts fresh"* ]] && fail "the first command started a store in use fresh"

# What a command started may outlive it for some seconds, and uses the store too.
for i in {1..60}; do lsof -t "$store:h/store-use" >/dev/null 2>&1 || break; sleep 0.5; done
touch "$store:h/pkgs-stay"
build
fresh || fail "a store past the limit was kept"
[[ ! -e $store/filler && -d $store ]] || fail "the store is not a fresh one"
[[ -e $store:h/pkgs-stay && -z $store:h/old-store.*(#qN) ]] || fail "more than the store went, or the old one is left"
build
fresh && fail "a fresh store was started fresh again"

# All stores together. Six of other checkouts, 1 the oldest, and this one, which counts among the three that stay.
export INTRA_BLOOD_STORE_MB=100000
others() {
  local n
  for n in {1..6}; do
    mkdir -p "$at/work/git-$n/.blood/store-main" "$at/others"
    print -r -- "$at/others" > "$at/work/git-$n/.from"
    print -r -- 100000 > "$at/work/git-$n/.blood/store-size"
    touch -t 2020010${n}0000 "$at/work/git-$n/.from"
  done
}
left() { print -r -- "$at"/work/git-?/.blood/store-main(N:h:h:t:s/git-/) | tr -d ' \n'; }
# The commands that clean up go on by themselves after the build.
trimmed() { perl -e 'use Fcntl ":flock"; open(my $f, ">>", $ARGV[0]); flock($f, LOCK_EX)' "$at/work/.trim"; }
cleans() {
  touch -t 202001010000 "$store:h/store-size"
  export INTRA_BLOOD_STORES_MB=$1
  build
  until [[ -e $at/work/.trim ]]; do sleep 0.05; done
  sleep 0.3; trimmed
}
others; : > "$at/work/git-6/.from"  # one that is just being written
cleans 100000000
[[ -d $at/work/git-6/.blood/store-main ]] || fail "a copy went whose .from was just being written"
others; cleans 590000
[[ $(left) == 23456 ]] || fail "past the limit of all, 1 should go and no more; left are $(left)"
rm -f "$at"/work/git-?/.blood/store-own(N); others
for n in {1..6}; do print 1000 > "$at/work/git-$n/.blood/store-own"; done
cleans 590000
[[ $(left) == 123456 ]] || fail "clones of one store were counted as if each held all of it: left are $(left)"
rm -f "$at"/work/git-?/.blood/store-own; others; cleans 590000
[[ $(left) == 23456 ]] || fail "past the limit of all, 1 should go again: left are $(left)"
[[ -f $at/work/git-1/.from && -z $at/work/git-1/.blood/old-store.*(#qN) ]] || fail "more than the store went, or its files are still there"
others
rm -f "$at/held"
perl -e 'use Fcntl ":flock"; open(my $f, ">>", $ARGV[0]); flock($f, LOCK_SH); open(my $r, ">", $ARGV[1]); close $r; sleep 600' "$at/work/git-2/.blood/store-use" "$at/held" &
holder=$!
trap 'kill $holder 2>/dev/null; rm -rf "$at"' EXIT
until [[ -e $at/held ]]; do sleep 0.05; done
cleans 1
[[ $(left) == 256 && -d $store ]] || fail "the one in use and the last used should stay; left are $(left)"
kill $holder
trap 'rm -rf "$at"' EXIT
# Two commands at once take one store too many away, not two.
others
touch -t 202001010000 "$store:h/store-size"
export INTRA_BLOOD_STORES_MB=590000
"$repo/scripts/blood.sh" build "$repo/plugins/git" "$at/other" >/dev/null 2>&1 & first=$!
cleans 590000
wait $first; sleep 0.3; trimmed
[[ $(left) == 23456 ]] || fail "two at once: left are $(left)"
# A command that begins to use a store while that one is counted keeps it. The counting is held until
# the command has the store; that one closes what it was born with, trim's own lock among it.
others; touch -t 202001010001 "$at/work/git-1/.blood/store-size"; mkdir "$at/slow"
print -r -- '#!/bin/zsh
if [[ $* == *blood-size.py*git-1/* && ! -e '"${(q)at}"'/held ]]; then
  perl -e '"'"'use Fcntl ":flock"; use POSIX (); POSIX::close($_) for 3..255; open(my $f, ">>", $ARGV[0]); flock($f, LOCK_SH); open(my $h, ">", $ARGV[1]); close $h; sleep 1 while -e $ARGV[1]'"'"' '"${(q)at}"'/work/git-1/.blood/store-use '"${(q)at}"'/held </dev/null >/dev/null 2>&1 &!
  until [[ -e '"${(q)at}"'/held ]]; do sleep 0.02; done
fi
exec '"$(whence -p python3)"' "$@"' > "$at/slow/python3"
chmod +x "$at/slow/python3"
rm -f "$at/held"
PATH="$at/slow:$PATH" cleans 1
[[ -e $at/held ]] || fail "the store was not counted, so nothing was tried"
[[ -d $at/work/git-1/.blood/store-main ]] || fail "a store went that a command began to use while it was counted"
rm "$at/held"
# What a command added after its store was measured is counted once it is over.
others; print -r -- 1 > "$at/work/git-1/.blood/store-size"; mkfile 3m "$at/work/git-1/.blood/store-main/late"
touch -t 202001010001 "$at/work/git-1/.blood/store-size"
cleans 100000000
(( $(<"$at/work/git-1/.blood/store-size") >= 3 )) || fail "a store that grew after it was measured kept its old size"
print "blood-store-test: ok"
