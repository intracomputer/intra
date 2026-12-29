#!/usr/bin/env zsh
# ui-native-tests.sh: the window's tests that are in C and Objective-C and need no app: the table and the shell core Blood's UI
# stands on, and what a page of Code's Preview (sites.sh) and the small app of an MCP server (apps.sh) can reach. And what keeps a test's
# app unseen and from the front (away.h, front.h), on windows of 1 x 1 px that no display shows.
set -u
repo="${0:A:h:h}"
at="$(mktemp -d "${TMPDIR:-/tmp}/ui-native.XXXXXX")"
trap 'rm -rf "$at"' EXIT
c() { clang -std=c2x -O1 -g -Wall -Werror -pthread "$repo/ui/blood-ui/$1" -o "$at/${1:r}" && "$at/${1:r}"; }
typeset -A ran
c ui_host_table_test.c > "$at/table" 2>&1 & ran+=(table $!)
c ui_shell_core_test.c > "$at/core" 2>&1 & ran+=(core $!)
"$repo/ui/host/try/sites.sh" > "$at/sites" 2>&1 & ran+=(sites $!)
"$repo/ui/host/try/apps.sh" > "$at/apps" 2>&1 & ran+=(apps $!)
"$repo/ui/host/try/window.sh" "$at/plain" > "$at/unseen" 2>&1 & ran+=(unseen $!)
bad=0
for one in ${(ko)ran}; do
  if wait $ran[$one]; then print "PASS $one"; else print "FAIL $one"; cat "$at/$one"; bad=1; fi
done
exit $bad
