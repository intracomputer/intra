#!/bin/sh
# branch-app-dir.sh [<checkout>]: prints where this checkout's, or that one's, private app lives (./dev app builds it, ./dev qa and
# serve run it). A slice checkout (work/<slice>/<checkout>) keeps it beside itself as
# <slice>/branch-app, where ops' disk budget and retire find it; any other checkout (a
# worktree, whose parent folder holds every other worktree of the project) gets its own
# branch-app-<checkout> beside it, so two checkouts never build into one app.
repo=$(cd "${1:-$(dirname "$0")/..}" && pwd -P)
parent=$(dirname "$repo")
if [ "$(basename "$(dirname "$parent")")" = work ]; then
  echo "$parent/branch-app"
else
  echo "$parent/branch-app-$(basename "$repo")"
fi
