#!/usr/bin/env zsh
# Types first, before anything long is built (./dev app and qa, ./dev deploy): a type error stops the run at once and
# stands in its last lines. One check for the window, the hub and each plug-in's program; what passed with the same
# content is kept (scripts/blood.sh), so only what changed is looked at.
set -eu
setopt null_glob
repo=${0:A:h:h}
for one in "$repo/ui" "$repo/hub" "$repo"/plugins/*/program/package.blood(:h:h) "$repo"/plugins/*/blood/workspace.blood(:h:h); do
  # The browser's and computer use's programs are the Mac's alone.
  [[ $OSTYPE != darwin* && ${one:t} == (browser|computer) ]] && continue
  "$repo/scripts/blood.sh" check "$one" || { print -u2 "types: ${one#$repo/} does not check (above); nothing was built"; exit 1; }
done
