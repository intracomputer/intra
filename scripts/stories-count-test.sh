#!/usr/bin/env zsh
# How lib/stories-count.awk counts a run of the stories, on made-up ones.
set -eu
here="${0:A:h}"
at="$(mktemp -d -t stories-count-test.XXXXXX)"
trap 'rm -rf "$at"' EXIT
rc=0
count() { awk -v whole=$1 -v alone=${2-} -f "$here/lib/stories-count.awk" $at/said > $at/told; }
is() { if eval $2; then print "ok   $1"; else print "FAIL $1"; rc=1; fi; }
print -l "=\tcode\tpass\tcode/1--a-dark\t" > $at/said
is "a run where all pass is green" 'count 1 && grep -q "^code: 1 pass, 0 do not$" $at/told'
print -l "=\tcode\tfail\tcode/2--b-dark\tphase 1: no button" >> $at/said
is "one that does not pass is named with why and fails the run" '! count 1 && grep -q "^    code/2--b-dark: phase 1: no button$" $at/told'
: > $at/said
is "a run that played nothing fails" '! count 0'
# On Linux a story that only a Mac can pass is named so with its reason, and the list of them says no more than is true.
print -l "# why" "code/2--b-dark a movie" > $at/alone
print -l "=\tcode\tpass\tcode/1--a-dark\t" "=\tcode\tfail\tcode/2--b-dark\tno movie" > $at/said
is "one on the list that fails is counted as the Mac's, never as passed" 'count 1 $at/alone && grep -q "^code: 1 pass, 0 do not, 1 Mac only$" $at/told && grep -q "^Mac only: 1," $at/told && grep -q "^    code/2--b-dark: a movie$" $at/told'
print -l "=\tcode\tpass\tcode/2--b-dark\t" > $at/said
is "one on the list that passes fails the run" '! count 0 $at/alone && grep -q "^1 pass here" $at/told'
print -l "=\tcode\tpass\tcode/1--a-dark\t" > $at/said
is "one on the list that is in no story fails a whole run alone" '! count 1 $at/alone && count 0 $at/alone'
exit $rc
