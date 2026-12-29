#!/bin/sh
# chromium-snapshot.sh: the published Chromium browser snapshot. An app names its own in Contents/Resources/chromium-snapshot.
#
#   chromium-snapshot.sh published [builds-dir]
#       Prints the snapshot name behind <builds-dir>/current (default
#       what browser-builds.sh prints), the symlink
#       chromium/build-release.sh flips after a successful build. Exit 3 when no
#       snapshot is published there at all; exit 1 when one is present but unusable
#       (current is not a publisher's symlink, its Chromium.app is gone, or the name
#       carries -dirty-: built from an uncommitted tree, never shipped; or it is marked as a background app).
#   chromium-snapshot.sh newer <installed> <published> [chromium-src]
#       Exit 0 when <published> should be staged over <installed>: they differ, and
#       (when both resolve in the chromium repo) <installed> is an ancestor of
#       <published>. Unknown installed stages; equal or a rollback/divergent published
#       does not. When ancestry cannot be checked (a name does not resolve), differing
#       stages.
set -eu

case ${1:-} in
  published)
    builds=${2:-$("$(dirname "$0")/browser-builds.sh")}
    [ -e "$builds/current" ] || { echo "chromium-snapshot: no published browser snapshot at $builds/current" >&2; exit 3; }
    target=$(readlink "$builds/current" 2>/dev/null || true)
    name=$(basename "$target" 2>/dev/null || true)
    case "$name" in
      ""|current) echo "chromium-snapshot: cannot read the snapshot name behind $builds/current (it is not a symlink a publisher flipped)" >&2; exit 1 ;;
      *-dirty-*) echo "chromium-snapshot: refusing dirty browser snapshot $name (built from an uncommitted Chromium tree)" >&2; exit 1 ;;
    esac
    [ -d "$builds/current/Chromium.app" ] || { echo "chromium-snapshot: no Chromium.app in the published snapshot at $builds/current" >&2; exit 1; }
    # Only a test copy carries this key (build-branch-app.sh): macOS opens such an app with no Dock
    # icon and no window, so to the person it never opened (#1996).
    if [ "$(plutil -extract LSBackgroundOnly raw "$builds/current/Chromium.app/Contents/Info.plist" 2>/dev/null)" = true ]; then
      echo "chromium-snapshot: refusing browser snapshot $name: its Info.plist has LSBackgroundOnly, which only a test copy may carry" >&2; exit 1
    fi
    printf '%s\n' "$name"
    ;;
  newer)
    installed=${2-}; published=${3:?usage: chromium-snapshot.sh newer <installed> <published> [chromium-src]}
    src=${4:-${CHROMIUM_SRC:-$HOME/Development/intra/chromium/dev}}
    [ "$installed" != "$published" ] || exit 1
    [ -n "$installed" ] || exit 0
    if git -C "$src" rev-parse --verify -q "$installed^{commit}" >/dev/null 2>&1 \
       && git -C "$src" rev-parse --verify -q "$published^{commit}" >/dev/null 2>&1; then
      git -C "$src" merge-base --is-ancestor "$installed" "$published" 2>/dev/null
      exit $?
    fi
    exit 0
    ;;
  *)
    echo "usage: chromium-snapshot.sh published [builds-dir] | newer <installed> <published> [chromium-src]" >&2
    exit 2
    ;;
esac
