#!/usr/bin/env zsh
# Delivers HEAD's bundle to a running Intra without a quit: builds it at <sha> (once, into the shared content-addressed
# cache below) and clones it into <home>/plugins/<sha>/, then renames a fresh link over <home>/plugins/current. The hub
# serves the new plug-ins within a tenth of a second, and hands over to a new hub or contract once no thread runs.
# Every Mach-O is signed with the Developer ID (scripts/sign-bundle.sh): the hub admits nothing else. The new version
# shares every file and folder the served one holds unchanged, so it costs only what changed; the hub keeps the newest
# five versions besides current. Run it from a checkout whose HEAD is <sha>, and only through scripts/deploy.sh: the
# window he runs must speak this bundle's routes.
#
#   scripts/deliver-plugins.sh <engine sha> <home>
[ -z "${INTRA_BG-}" ] && exec "${0:A:h}/bg.sh" "$0" "$@"
set -eu

[[ $# -eq 2 ]] || { echo "usage: scripts/deliver-plugins.sh <engine sha> <home>" >&2; exit 2; }
repo="${0:A:h:h}"
# contract/generated is a gitignored build product: regenerate it (hash-fast) before the
# catalogue copies below read it, so a clean clone delivers current.
node "$repo/scripts/gen-contract.mjs"
home="${2:A}"
sha="$(git -C "$repo" rev-parse --verify "$1^{commit}")"
if [[ "$(git -C "$repo" rev-parse HEAD)" != "$sha" || -n "$(git -C "$repo" status --porcelain --untracked-files=no)" ]]; then
  echo "deliver-plugins: $repo is not a clean checkout of $sha" >&2
  exit 1
fi
version="$(git -C "$repo" rev-parse --short=12 "$sha")"
building=""
trap '[[ -z $building ]] || rm -rf "$building"' EXIT
with_timeout=""
for cand in "$HOME/Development/intra/ops/bin/with-timeout"; do
  [ -x "$cand" ] && { with_timeout=$cand; break; }
done
run_bounded() {
  local label=$1 cap=$2; shift 2
  echo "deliver-plugins: $label (budget ${cap}s)"
  if [ -n "$with_timeout" ]; then
    "$with_timeout" --step "deliver-plugins: $label" "$cap" "$@"
  else
    "$@"
  fi
}

# The built, signed, share-guarded bundle is also kept in a shared cache keyed by its inputs:
# the engine commit (the content address of every tracked bundle input at that commit) and
# the arch. A delivery whose key is cached clones it into the home (APFS
# copy-on-write where the volume allows) instead of rebuilding, re-signing and share-guarding
# — and skipping share-guard on a clone is exact, because the cached bytes already passed it
# and no hub share runs over a clone to undo it. A second land of the same tip, concurrent
# lands delivering one tip, and a delivery to a fresh home all reuse the one build. Building
# stays lock-free: each builder uses a unique staging name, the first rename into the cache
# wins, losers discard theirs and clone the winner's.
deliveries="$home/plugins"
mkdir -p "$deliveries"

if [[ -n "${INTRA_BUNDLE_CACHE-}" ]]; then
  bundle_cache_root="$INTRA_BUNDLE_CACHE"
elif [[ -n "${HOME-}" ]]; then
  bundle_cache_root="$HOME/Library/Caches/intra-bundle"
else
  bundle_cache_root="$home/.bundle-cache"
fi
bundles_cache="$bundle_cache_root/bundles"
mkdir -p "$bundles_cache"
cache_key="$sha-$(uname -m)"
cache_entry="$bundles_cache/$cache_key"

if [[ ! -d "$deliveries/$version" ]]; then
  if [[ ! -d "$cache_entry" ]]; then
    building="$bundles_cache/.$cache_key.building.$$"
    # Explicit exits, never set -e alone: a timed-out or failed step must fail this run
    # non-zero and deliver nothing (2026-12-17: a 1410s bundle timeout still exited 0 and
    # delivered nothing, because the caller's unchecked steps logged success past it).
    run_bounded "build bundle $version" 600 "$repo/scripts/build-intra-bundle.sh" "$building" \
      || { echo "deliver-plugins: FAIL: bundle build failed or timed out; nothing delivered" >&2; exit 1; }
    run_bounded "sign bundle $version" 180 "$repo/scripts/sign-bundle.sh" "$building" \
      || { echo "deliver-plugins: FAIL: bundle signing failed or timed out; nothing delivered" >&2; exit 1; }
    # After signing, so what is shared is signed. The served hub does it: admitted already, it
    # runs where a new one would be quarantined. One older than share cannot, and this version is
    # whole. share-guard then puts back any runnable file an older hub shared over (its by-digest
    # share can link a re-signed program over this one), failing before anything is moved into place.
    run_bounded "share-guard $version" 120 "$repo/scripts/share-guard.sh" "$deliveries/current" "$building" \
      || { echo "deliver-plugins: FAIL: share-guard failed or timed out; nothing delivered" >&2; exit 1; }
    # A concurrent land in this checkout (reset --hard to a newer tip) mid-build would pair
    # this folder's name with another tip's tree, version file included: refuse rather than
    # publish a bundle that is not $sha. The merge stands; the next land delivers the tip.
    if [[ "$(git -C "$repo" rev-parse HEAD)" != "$sha" ]]; then
      echo "deliver-plugins: $repo moved off $sha during the build; discarding it (deliver again to ship the new tip)" >&2
      exit 1
    fi
    if perl -e 'rename($ARGV[0], $ARGV[1]) or exit 1' "$building" "$cache_entry" 2>/dev/null; then
      building=""
    elif [[ ! -d "$cache_entry" ]]; then
      echo "deliver-plugins: failed to publish bundle cache $cache_entry" >&2; exit 1
    else
      rm -rf "$building"; building=""
    fi
  fi
  # Clone the cached bundle into this home and rename it into place in one step; a
  # concurrent delivery of the same version publishes first and ours is discarded.
  building="$deliveries/.$version.building.$$"
  if ! cp -c -R "$cache_entry" "$building" 2>/dev/null; then
    rm -rf "$building"
    cp -R "$cache_entry" "$building"
  fi
  if perl -e 'rename($ARGV[0], $ARGV[1]) or exit 1' "$building" "$deliveries/$version" 2>/dev/null; then
    building=""
  elif [[ ! -d "$deliveries/$version" ]]; then
    echo "deliver-plugins: failed to publish $deliveries/$version" >&2; exit 1
  else
    rm -rf "$building"; building=""
  fi
  # Keep the newest five cached bundles; an entry younger than two minutes may still be
  # cloned from by a concurrent delivery, so it stays whatever its age rank.
  kept_cache=0
  for d in $(ls -t "$bundles_cache" 2>/dev/null | grep -E '^[0-9a-f]{40}-' || true); do
    [[ "$d" == "$cache_key" ]] && continue
    kept_cache=$((kept_cache + 1))
    if (( kept_cache > 5 )) && [[ -n "$(find "$bundles_cache/$d" -maxdepth 0 -mmin +2 2>/dev/null)" ]]; then
      rm -rf "$bundles_cache/$d"
    fi
  done
fi

link="$deliveries/.current.$$"
rm -f "$link"
ln -s "$version" "$link"
perl -e 'rename($ARGV[0], $ARGV[1]) or die "deliver-plugins: $!\n"' "$link" "$deliveries/current"
echo "deliver-plugins: $deliveries/current is $version at $(perl -MTime::HiRes=time -e 'printf "%.3f", time')"
