#!/usr/bin/env zsh
# build-app.sh <browser> <bundle> <app> [<library>]: assembles <app>, an Intra.app that does not exist yet, from this
# checkout. <browser> is a built Chromium.app, cloned; <bundle> what build-intra-bundle.sh made. The window is one
# library, which Chromium loads when it starts (Contents/Frameworks), with its fonts and art in Contents/Resources/fonts;
# it is built here unless <library> names one. The app and its helpers get the bundle's version (VERSION, one source for
# the browser, Settings and the update file) and, as the build number a newer release must exceed, its commit's time.
# A library that asks for one that is not the Mac's makes no app. Only the library is signed: whoever ships an app signs it whole.
set -eu
repo="${0:A:h:h}"
usage="usage: build-app.sh <browser> <bundle> <app> [<library>]"
browser="${${1:?$usage}:A}" bundle="${${2:?$usage}:A}" app="${${3:?$usage}:A}" library="${4:-}"
"$repo/scripts/app-exe.sh" "$browser" > /dev/null || { print -u2 "build-app: no browser at $browser"; exit 1; }
[[ -x $bundle/hub ]] || { print -u2 "build-app: no bundle at $bundle"; exit 1; }
[[ ! -e $app ]] || { print -u2 "build-app: $app is already there"; exit 1; }
# A browser that has its hub started by the hub's own `starter` never gets one from a hub without it.
framework=("$browser"/Contents/Frameworks/*.framework/Versions/Current/*\ Framework(N))
(( $#framework == 1 )) || { print -u2 "build-app: no framework in $browser"; exit 1; }
exports=$(xcrun dyld_info -exports "$framework[1]")
if [[ $exports == *_IntraSetHubStarter* ]] && ! grep -aqF "only Intra starts it this way" "$bundle/hub"; then
  print -u2 "build-app: merge main first: this browser needs a hub from the commit that added hub/blood/main/starter.blood, or later"
  exit 1
fi

version=$(<"$bundle/app-version") build=${"$(<"$bundle/version")"#* }
[[ $version == <->.<->.<-> && $build == <-> ]] || { print -u2 "build-app: the bundle says version '$version', build '$build'"; exit 1; }

mkdir -p "${app:h}"
/bin/cp -c -R -p "$browser" "$app"
# The browser's own build may have left a bundle in there: only what is new stays.
rsync -a --delete "$bundle/" "$app/Contents/Resources/intra/"
"$repo/scripts/app-fonts.sh" "$app/Contents/Resources/fonts"
"$repo/scripts/agents-app.sh" "$app"
# The parts of the browser that are apps say the version too: each reads its own.
for plist in "$app/Contents/Info.plist" "$app"/Contents/Frameworks/*.framework/Versions/Current/Helpers/*.app/Contents/Info.plist(N); do
  plutil -replace CFBundleShortVersionString -string "$version" "$plist"
  plutil -replace CFBundleVersion -string "$build" "$plist"
done
to="$app/Contents/Frameworks/librune_window.dylib"
if [[ -n $library ]]; then /bin/cp -c "$library" "$to"; else "$repo/scripts/blood.sh" build "$repo/ui" "$to"; fi
python3 -I "$repo/scripts/lib/linked.py" "$to" || { rm -rf "$app"; print -u2 "build-app: the window asks for what is not there (above)"; exit 1; }
codesign --force --sign - "$to" 2>/dev/null
codesign --verify --strict "$to"
