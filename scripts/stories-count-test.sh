#!/usr/bin/env zsh
# How lib/stories-count.awk counts a run of the stories, on made-up ones.
set -eu
here="${0:A:h}"
at="$(mktemp -d -t stories-count-test.XXXXXX)"
trap 'rm -rf "$at"' EXIT
rc=0
# A story that is played no more is said once all are played, and goes with --keep.
count() { awk -v whole=$1 -v keep="$2" -v passed=$at/was -v later=$at/later -f "$here/lib/stories-count.awk" $at/said > $at/told; }
print -l "code/1--a-dark 5" "code/2--b-dark 6" > $at/was; print "=\tcode\tpass\tcode/1--a-dark\t5\t" > $at/said
is() { if eval $2; then print "ok   $1"; else print "FAIL $1"; rc=1; fi; }
is "a story that is gone fails a whole run, which names it" '! count 1 "" && grep -q "^    code/2--b-dark$" $at/told && [[ $(wc -l < $at/later) -eq 2 ]]'
is "a run of some says nothing of the others" 'count 0 "" && [[ $(wc -l < $at/later) -eq 2 ]]'
is "--keep lets it go" 'count 1 --keep && [[ $(<$at/later) == "code/1--a-dark 5" ]]'
# On Linux a story that only a Mac can pass is named so with its reason, and the list of them says no more than is true.
linux() { awk -v whole=$1 -v keep="" -v alone=$at/alone -v passed=/dev/null -v later=$at/later -f "$here/lib/stories-count.awk" $at/said > $at/told; }
print -l "# why" "code/2--b-dark a movie" > $at/alone
print -l "=\tcode\tpass\tcode/1--a-dark\t5\t" "=\tcode\tdiffer\tcode/2--b-dark\t\t" > $at/said
is "one on the list that fails is counted as the Mac's, never as passed" 'linux 1 && grep -q "^code: 1 pass, 0 of them look different, 0 differ, 1 Mac only$" $at/told && grep -q "^Mac only: 1," $at/told && grep -q "^    code/2--b-dark: a movie$" $at/told && ! grep -q "2--b" $at/later'
print -l "=\tcode\tpass\tcode/2--b-dark\t5\t" > $at/said
is "one on the list that passes fails the run" '! linux 0 && grep -q "^1 pass here" $at/told'
print -l "=\tcode\tdiffer\tcode/1--a-dark\t\t" "=\tcode\tdiffer\tcode/2--b-dark\t\t" > $at/said
is "one that fails and is not on the list fails the run" '! linux 1 && grep -q "^1 do not pass:$" $at/told'
print -l "=\tcode\tpass\tcode/1--a-dark\t5\t" > $at/said
is "one on the list that is in no story fails a whole run alone" '! linux 1 && linux 0'
exit $rc
