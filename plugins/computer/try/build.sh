#!/usr/bin/env zsh
# build.sh <folder>: puts "Intra Try.app" there, the one app computer use is tried on. It opens nothing.
# Its signature names no team on purpose: what our team signed is Intra to the judge, and Intra is never used.
set -eu
from="${0:A:h}" app="${${1:?usage: build.sh <folder>}:A}/Intra Try.app"
[[ ! -e $app ]] || { print -u2 "build: $app is already there"; exit 1; }
mkdir -p "$app/Contents/MacOS"
cp "$from/Info.plist" "$app/Contents/"
clang -fobjc-arc -Wall -Werror -mmacosx-version-min=15.0 -framework Cocoa "$from/intra_try.m" -o "$app/Contents/MacOS/intra-try"
codesign --force --sign - "$app" 2>/dev/null
codesign --verify --strict "$app"
print -r -- "$app"
