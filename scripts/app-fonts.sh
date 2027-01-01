#!/usr/bin/env zsh
# app-fonts.sh <folder>: fills <folder> with all the window reads beside its library (scripts/lib/app-fonts.py). An app has it
# at Contents/Resources/fonts; the off-screen window and the stories have one of their own.
set -eu
exec python3 -I "${0:A:h}/lib/app-fonts.py" "${0:A:h:h}" "${1:?usage: app-fonts.sh <folder>}"
