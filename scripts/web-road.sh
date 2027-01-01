#!/usr/bin/env zsh
# web-road.sh: the page a phone opens (web/), on the whole road on this machine: the real hub, the relay and the accounts
# service in Miniflare, and the built page in headless Chromium. No account, no network. PICTURES=<folder> keeps what each
# state looks like. SCREEN=<folder> takes a screen scripts/web-screen.sh already built.
#
#   scripts/web-road.sh [<words of a test's name>]
set -eu
repo="${0:A:h:h}"
cd "$repo"
made="$(mktemp -d "${TMPDIR:-/tmp}/web-road.XXXXXX")"
trap 'rm -rf "$made"' EXIT
trap 'exit 143' TERM INT HUP
node scripts/gen-contract.mjs >&2
for one in relay accounts web; do
  [[ -d $one/node_modules ]] || ( cd $one && npm ci >&2 )
done
for one in relay accounts; do ( cd $one && npm run build >&2 ); done
if [[ -z ${SCREEN-} ]]; then
  export SCREEN="$made/screen"
  scripts/web-screen.sh "$SCREEN" >&2
fi
scripts/blood.sh build hub "$made/test-hub" test_hub >&2
for one in agents code files git terminal; do scripts/blood.sh build plugins/$one >&2; done
export INTRA_TEST_HUB="$made/test-hub"
node --test --test-timeout=180000 ${1:+--test-name-pattern="$1"} web/test/road.test.js
