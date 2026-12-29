#!/usr/bin/env zsh
# app-fonts.sh <folder>: fills <folder> with all the window reads beside its library: the kit's fonts, the icons as two
# fonts, the file icons, the art of empty pages and the library that draws diagrams. An app has it at
# Contents/Resources/fonts; the off-screen window and the stories have one of their own.
set -eu
repo="${0:A:h:h}" out="${1:?usage: app-fonts.sh <folder>}"
mkdir -p "$out"
rsync -a "$repo"/ui/assets/fonts/ "$out/"
rsync -a --delete "$repo"/ui/assets/{file-icons,empty-art} "$out/"
python3 -I "$repo/scripts/lib/blood-icons.py" "$repo" "$out" --fonts
python3 -I "$repo/scripts/lib/blood-mermaid.py" "$repo" "$out"
