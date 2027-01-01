#!/usr/bin/env zsh
# ui-native-tests.sh: what a page of Code's Preview (sites.sh) and the small app of an MCP server (apps.sh) can reach, in
# Objective-C, with no app and no window shown.
set -u
repo="${0:A:h:h}"
at="$(mktemp -d "${TMPDIR:-/tmp}/ui-native.XXXXXX")"
trap 'rm -rf "$at"' EXIT
typeset -A ran
"$repo/ui/host/try/sites.sh" > "$at/sites" 2>&1 & ran+=(sites $!)
"$repo/ui/host/try/apps.sh" > "$at/apps" 2>&1 & ran+=(apps $!)
bad=0
for one in ${(ko)ran}; do
  if wait $ran[$one]; then print "PASS $one"; else print "FAIL $one"; cat "$at/$one"; bad=1; fi
done
exit $bad
