#!/usr/bin/env zsh
# line-road.sh: the line's tests (relay/LINE.md): the browser's half on the published vectors, then the whole road on this machine: the
# real hub, the relay and the accounts service in Miniflare, a client in Node and one in headless Chromium, and a second hub that the
# first one calls. No account, no network.
#
#   scripts/line-road.sh [<words of a test's name>]
set -eu
repo="${0:A:h:h}"
cd "$repo"
made="$(mktemp -d "${TMPDIR:-/tmp}/road.XXXXXX")"
trap 'rm -rf "$made"' EXIT
trap 'exit 143' TERM INT HUP
node scripts/gen-contract.mjs >&2
for one in relay accounts; do
  [[ -d $one/node_modules ]] || ( cd $one && npm ci >&2 )
  ( cd $one && npm run build >&2 )
done
scripts/blood.sh build hub "$made/test-hub" test_hub >&2
for one in agents code files git tasks terminal; do scripts/blood.sh build plugins/$one >&2; done
export INTRA_TEST_HUB="$made/test-hub"
node --test --test-timeout=240000 ${1:+--test-name-pattern="$1"} ui/webline/test/line.test.js ui/webline/test/road.test.js ui/webline/test/far.test.js
