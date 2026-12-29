#!/usr/bin/env zsh
# ui/host/try/run.sh <library> <folder> [<chat> [<press>...]]: the library in a plain off-screen window (window.m), used like
# a person, over a made-up hub (hub.py). With a chat, only pictures of it, and after each press ("Paint the tide page" pages "Open in Preview" pages). With `turns`, only
# the switch between dark and light (turn.h); with `keys`, only who has the keyboard (owner.h). Pictures land in <folder>. Exits 1 when something a person would notice is wrong.
set -eu
here="${0:A:h}"
lib="${1:?usage: run.sh <library> <folder> [<chat> [<press>...]]}" out="${2:?usage: run.sh <library> <folder>}"
"$here/window.sh" "$out"
python3 -I "$here/hub.py" "$out/window" "${lib:A}" "${out:A}" "${@:3}"
