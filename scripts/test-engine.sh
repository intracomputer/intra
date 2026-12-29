#!/bin/bash
# Runs a command (a hub, a plug-in's program) on a throwaway test-engine base: HOME, XDG and every
# provider CLI's config folder point inside it, and Agents serves only its scripted provider.
#   scripts/test-engine.sh <base> <command...>
# TEST_ENGINE_DEVELOPMENT=1 links the throwaway HOME's Development to the real one.
# It refuses, before the command starts, a base under the owner's homes or one it did not make. The command replaces this script (same PID).
set -euo pipefail
[[ $# -ge 2 ]] || { echo "usage: scripts/test-engine.sh <base> <command...>" >&2; exit 2; }
base=$1; shift
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
envfile=$(mktemp "${TMPDIR:-/tmp}/test-engine-env.XXXXXX")
trap 'rm -f "$envfile"' EXIT
# TEST_ENGINE_NODE names node when the caller's PATH is bare, as a shell launch's is.
"${TEST_ENGINE_NODE:-node}" "$here/test-engine.ts" env "$base" > "$envfile"
vars=()
while IFS= read -r -d '' var; do vars+=("$var"); done < "$envfile"
rm -f "$envfile"; trap - EXIT
exec env -i "${vars[@]}" "$@"
