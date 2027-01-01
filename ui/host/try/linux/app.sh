#!/bin/sh
# app.sh <folder>: the window's library (librune_window.so) with its fonts beside it, and the host that loads it (host.c),
# into <folder>. What scripts/blood.sh wants, this wants. Then, on a display, with a hub serving <root>
# (scripts/linux-hub.sh serve '' <root>):
#   <folder>/host <folder>/librune_window.so --intra-root=<root>
set -eu
[ "$(uname -s)" = Linux ] || { echo "app.sh: this is for a Linux machine" >&2; exit 2; }
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../../../.." && pwd)"
third="$here/../../../blood-ui/linux/third_party"
out="$(realpath -m "${1:?usage: app.sh <folder>}")"
mkdir -p "$out"
"$repo/scripts/blood.sh" build ui "$out/librune_window.so"
rm -rf "$out/fonts"
"$repo/scripts/app-fonts.sh" "$out/fonts"
"$(command -v clang || command -v clang-19)" -std=c23 -O2 -Wall -Wextra -I"$third" -o "$out/host" "$here/host.c" "$third/xdg-shell-protocol.c" -ldl -lwayland-client -lxcb -lxkbcommon
