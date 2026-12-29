#!/usr/bin/env zsh
# plugin-app.sh <plug-in> <its program> <folder>: a program that macOS knows as an app of its own (plugins/<id>/app) as that
# app in <folder>, named by its CFBundleName. Signed by nobody yet, with its entitlements: scripts/sign-bundle.sh and the
# app's own signing put our name on it and keep those.
set -eu
of="${1:?usage: plugin-app.sh <plug-in> <its program> <folder>}/app" program="$2" folder="$3"
read_plist() { plutil -extract "$1" raw -o - "$of/Info.plist"; }
app="$folder/$(read_plist CFBundleName).app"
mkdir -p "$app/Contents/MacOS"
cp "$of/Info.plist" "$app/Contents/"
mv "$program" "$app/Contents/MacOS/$(read_plist CFBundleExecutable)"
codesign --force --sign - --options runtime --entitlements "$of/entitlements.plist" "$app" 2> >(grep -v ': replacing existing signature$' >&2)
print -r -- "$app"
