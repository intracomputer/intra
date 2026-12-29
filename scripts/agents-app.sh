#!/usr/bin/env zsh
# agents-app.sh <app>: puts "Intra Agents" in <app>/Contents/Helpers, the app that agents and the terminal are for macOS when
# they reach for the person's files or another app (hub/blood/agents). Signed by nobody yet, with its entitlements: who
# ships the app signs it with our name and keeps those.
set -eu
repo="${0:A:h:h}" of="${0:A:h:h}/hub/blood/agents/app"
app="${1:?usage: agents-app.sh <app>}/Contents/Helpers/Intra Agents.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$of/Info.plist" "$app/Contents/"
"$repo/scripts/blood.sh" build "$repo/hub" "$app/Contents/MacOS/Intra Agents" agents
codesign --force --sign - --options runtime --entitlements "$of/entitlements.plist" "$app" 2> >(grep -v ': replacing existing signature$' >&2)
