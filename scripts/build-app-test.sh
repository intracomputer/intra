#!/usr/bin/env zsh
# build-app-test.sh: build-app.sh puts a browser and a hub together only when that hub knows the start that browser
# asks for. The browsers and the hubs are made up here.
set -eu
repo=${0:A:h:h}
T=$(mktemp -d "${TMPDIR:-/tmp}/build-app-test.XXXXXX"); T=${T:A}
trap 'rm -rf "${T:?}"' EXIT
fails=0
print 'int IntraSetHubStarter(void) { return 0; } int ChromeMain(void) { return 0; }' > $T/new.c
print 'int ChromeMain(void) { return 0; }' > $T/old.c
for age in old new; do
  in="$T/$age/Chromium.app/Contents/Frameworks/Chromium Framework.framework/Versions/A"
  mkdir -p "$in" "$T/$age/Chromium.app/Contents/MacOS" $T/$age/bundle
  ln -s A "${in:h}/Current"
  xcrun clang -dynamiclib -o "$in/Chromium Framework" $T/$age.c
  mkdir "$in/Resources"; plutil -create xml1 "$in/Resources/Info.plist"
  print '#!/bin/sh' > "$T/$age/Chromium.app/Contents/MacOS/Chromium"; chmod +x "$T/$age/Chromium.app/Contents/MacOS/Chromium"
  plutil -create xml1 "$T/$age/Chromium.app/Contents/Info.plist"
  plutil -insert CFBundleExecutable -string Chromium "$T/$age/Chromium.app/Contents/Info.plist"
  print '#!/bin/sh' > $T/$age/bundle/hub; chmod +x $T/$age/bundle/hub
  print 7.8.9 > $T/$age/bundle/app-version; print 0123456789ab 1766448000 > $T/$age/bundle/version
done
grep -o 'hub: only Intra starts it this way' "$repo/hub/blood/main/starter.blood" >> $T/new/bundle/hub
xcrun clang -dynamiclib -o $T/window.dylib $T/old.c

goes() {  # goes <browser> <hub> <the exit status> [<words it says>]
  local rc=0 out app=$T/made/$1-$2/Intra.app
  out=$("$repo/scripts/build-app.sh" $T/$1/Chromium.app $T/$2/bundle $app $T/window.dylib 2>&1) || rc=$?
  [[ $out != *made-up-key* ]] || { print -u2 "FAIL: the key is told"; fails=$(( fails + 1 )); }
  if (( rc == $3 )) && [[ $out == *"${4-}"* ]] && { (( rc == 0 )) || [[ ! -e $app ]]; }; then return; fi
  print -u2 "FAIL: a browser that is $1 with a hub that is $2: exit $rc, said: $out"; fails=$(( fails + 1 ))
}
export INTRA_GOOGLE_KEY=$T/key
goes old old 0 "no Google key"
print 'GOOGLE_API_KEY=made-up-key-of-a-test-0123' > $T/key
goes old new 0
goes new new 0
goes new old 1 "merge main first"
said() { plutil -extract $1 raw "$T/made/new-new/Intra.app/Contents/Info.plist"; }
[[ $(said CFBundleShortVersionString) == 7.8.9 && $(said CFBundleVersion) == 1766448000 ]] || { print -u2 "FAIL: the app does not say its bundle's version"; fails=$(( fails + 1 )); }
kept() { plutil -extract GOOGLE_API_KEY raw "$T/made/$1/Intra.app/Contents/Frameworks/Chromium Framework.framework/Versions/A/Resources/Info.plist" 2>/dev/null; }
[[ $(kept new-new) == made-up-key-of-a-test-0123 && -z $(kept old-old) ]] || { print -u2 "FAIL: the key is not where Chromium looks for it"; fails=$(( fails + 1 )); }
count=$T/made/new-new/Intra.app/Contents/Resources/intra/count
[[ ! -e $count ]] || { print -u2 "FAIL: an app that is not for the public would be counted"; fails=$(( fails + 1 )); }
rm -r $T/made/new-new; INTRA_COUNT=https://count.example/v1/day goes new new 0
[[ $(<$count) == https://count.example/v1/day ]] || { print -u2 "FAIL: the app does not say where it is counted"; fails=$(( fails + 1 )); }
rm -r $T/made/new-new; print 7.8 > $T/new/bundle/app-version
goes new new 1 "the bundle says version"
print 7.8.9 > $T/new/bundle/app-version
xcrun clang -dynamiclib -install_name /opt/madeup/libmadeup.dylib -o $T/libmadeup.dylib $T/old.c
xcrun clang -dynamiclib -o $T/window.dylib $T/new.c $T/libmadeup.dylib
goes new new 1 "/opt/madeup/libmadeup.dylib"
(( fails == 0 )) && print "build-app-test: all pass" || { print -u2 "build-app-test: $fails failed"; exit 1; }
