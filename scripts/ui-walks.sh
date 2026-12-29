#!/usr/bin/env zsh
# ui-walks.sh [<walk>...]: the walks of the real app (ui/host/try/chromium.sh), all or those named: app off every display, a hub
# and a profile of its own for each. A walk is a file there that says TRY=<itself>; `chromium` is the one without a name.
# INTRA_WALKS (4) play side by side: with more, `chromium` alone takes as long. What each said and its pictures stay in a folder that is named when one fails.
set -eu
setopt extended_glob
repo="${0:A:h:h}" try="${0:A:h:h}/ui/host/try"
walks=(chromium cookies)  # the two that take longest begin
for file in "$try"/*.py; do ! grep -q "TRY=${file:t}" "$file" || (( ${walks[(Ie)${file:t:r}]} )) || walks+=("${file:t:r}"); done
for one in "$@"; do (( ${walks[(Ie)$one]} )) || { print -u2 "ui-walks: no walk is named $one: ${walks[*]}"; exit 2; }; done
(( ! $# )) || walks=("$@")
runs="${INTRA_RUN_ROOT:-/Volumes/IntraWork/runs}"  # what a failed or killed run leaves there goes a day later (scripts/reap.sh)
[[ -n ${INTRA_RUN_DIR:-} || ! -d $runs ]] || export TMPDIR="$runs"
at="$(mktemp -d "${TMPDIR:-/tmp}/ui-walks.XXXXXX")"
"$repo/scripts/build-branch-app.sh"
export TRY_BUILT=1  # once: another build would change the app under the walks that play
play() {
  local one="$1" from=$SECONDS rc=0
  if [[ $one == chromium ]]; then "$try/chromium.sh" "$at/$one"; else TRY=$one.py "$try/chromium.sh" "$at/$one"; fi > "$at/$one.txt" 2>&1 || rc=$?
  print -r -- "$rc" > "$at/$one.rc"
  if (( rc )); then print "FAIL $one ($(( SECONDS - from ))s)"; tail -40 "$at/$one.txt"; else
    print "PASS $one ($(( SECONDS - from ))s)"; grep "^KNOWN" "$at/$one.txt" || true
    rm -rf "$at/$one"/*(DN)  # its films and pictures; the folder itself says that it was played
  fi
}
# Each takes the next that nobody has: making its folder is taking it.
lanes=()
for (( n = 1; n <= ${INTRA_WALKS:-4}; n++ )); do
  ( for one in $walks; do ! mkdir "$at/$one" 2>/dev/null || play "$one"; done ) & lanes+=($!)
done
for one in $lanes; do wait $one || true; done
bad=()
for one in $walks; do [[ -f $at/$one.rc && "$(<"$at/$one.rc")" == 0 ]] || bad+=($one); done
(( ! $#bad )) || { print -u2 "ui-walks: failed: ${bad[*]} (all of it: $at)"; exit 1; }
rm -rf "$at"
