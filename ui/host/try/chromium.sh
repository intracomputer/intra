#!/usr/bin/env zsh
# ui/host/try/chromium.sh <folder> [<app>]: the app, off every display, with a hub, a data folder and a profile of its
# own, used like a person (frame.m). TRY_PUT=1 only puts <app> where it is started from, and plays nothing: TRY_BUILT=1 runs
# then play it side by side. Fails when the window does not move, a button does not act or an edge does not
# resize. <app> is one build-app.sh put together, else this checkout's own is built. Its logs land in <folder>, one folder
# for each of its parts, which are played side by side, each on an app of its own. A red check leaves its picture there;
# the others are taken only with TRY_PICTURES=1.
# TRY=lists.py plays that walk instead, once: the browser's lists and tabs, with its server as the only network.
# TRY=own.py: an agent keeps the person's bookmarks, with their answer before it deletes.
# TRY=search.py: the sidebar's search, and a list longer than the window.
# TRY=extension.py is one of an extension's button in the header; it loads a second extension of its own.
# TRY=look.py: pictures of the window on made-up data, dark and light.
# TRY=several.py: several rows are picked, dragged and changed together; it records the drags, with ffmpeg. Then it quits,
#   starts again and compares the bookmarks.
# TRY=icons.py: five bookmarks show the icon they showed before the app was quit and started again. On every cut; it needs ffmpeg.
# TRY=characters.py: a lead's character stands in its place at once with nothing touched, on a Mac new to its shader. It needs ffmpeg.
# TRY=native.py is the browser's own answers: where an act landed, and its bookmarks by profile.
# TRY=uploads.py: a page asks for one file, several or a folder, and what it gets.
# TRY=full.py: a page in full screen has every key, Escape too.
# TRY=keys.py: whoever the person last used gets every plain key, a field of ours or the page. On every cut.
# TRY=picked.py: the same however the person came back to the page, one that slept too, and the window's own chords over a page. On every cut.
# TRY=players.py: the same for a video that plays, and in the private window. On every cut.
# TRY=quits.py: Command Q ends the app by itself within 5 s, and a sign-in and the page opened last are there again.
# TRY=preferences.py: the browser's settings from our page, after the app was started again, and an engine an extension holds.
# TRY=unsent.py: words typed and not sent are there after the hub or the app was killed, a window closed and Command Q.
# TRY=modes.py: a mode picked in a chat is that chat's alone, read from the hub's record: other chats, windows, a reply at work, and Command Q.
# TRY=words.py: words picked in a chat or the Shell give the keys back to the page, and é, ã and ç are written in every field. On every cut.
# TRY=menus.py: every key the Mac's menu bar tells of does what its item says, from a page, a chat and Settings. On every cut.
# TRY=travels.py: a page that loads is stopped, by Escape and by the button, and Command Left and Right go back and forward. On every cut.
# TRY=welcome.py: the welcome on a Mac that never had Intra, from its first frame to its end, with a picture of each step.
# TRY=closes.py: Command W held down closes one thing from wherever the keyboard is, and who has it next. On every cut.
# TRY=leaves.py: a page that asks before it is left: each way to close it, Leave and Cancel, closed again, and what comes back.
# TRY=marks.py: several rows marked, the one seen among them: Command W closes those, one Undo brings them back, a pinned page stays.
# TRY=windows.py: a second window and the first beside it: each shows, lights, addresses and closes its own pages, and does so
#   again after a quit. On every cut.
# TRY=kept.py: a tab keeps its own name through sleep, closing, another window, a quit and a kill, and a copy of it is a tab of its own.
# TRY=copy.py: Copy, Cut, Paste, Undo and the rest, by keys and by the Edit menu, wherever a person selects or writes. On every cut.
# TRY=failed.py: a page that cannot load says why, with Reload and a search, and what stays the browser's own.
# TRY=pointers.py: what the pointer turns into over a page, over what is ours and between them, and dividers under the hand.
# TRY=prompts.py: what a page asks (its place, notifications, to save a password) waits while a chat is in front and shows whole on the way
#   back, in a normal window, a narrow one and full screen. TRY_SIZE=normal, narrow or full, and TRY_KIND=location, notifications, password or others: one of them. On every cut.
# TRY=presses.py: what a person presses looks another way under the pointer and pressed, measured in pictures. It needs ffmpeg.
# TRY=films.py: a film and a sound where they stand: played, moved along, silenced, and one that can't be played. It needs ffmpeg.
# TRY=large.py: a film at full size: the moment and the sound it takes over and hands back, by each way to close. It needs ffmpeg.
# TRY=left.py: where a film is not to play on: stood still at full size, opened there by others, scrolled away, its chat left. It needs ffmpeg.
# TRY=web.py: a film of the web: nobody is asked before the press, then who is, what is kept, and what is refused. It needs ffmpeg.
# TRY=web_real.py, by hand alone: videos of real sites, as the Mac itself finds and trusts them. It needs the net and ffmpeg.
# TRY=front.py: what others are told by every route that reads does not depend on the window in front.
# TRY=clear.py, with TRY_LONG=1: Clear browsing data: each kind and range, a long one, two windows, a private one, Command Q in the middle, and two starts.
# TRY=private.py: a private window beside the person's own: opened from everywhere, what each lists with either in front, its cookie, and Command Q over it.
# TRY=stands.py: one hub serves the window for 90 seconds, and knows it.
# TRY=whose.py: tabs a page in an agent's tab opens are that agent's, also after Browser's program was killed.
# TRY=quiet.py: what plays in an agent's tab is silent until the person looks at it; the person's own tab of that site is not touched.
# TRY=seen.py: what an agent sees of a page's requests and records of a tab, and what it must not. It needs ffmpeg.
# TRY=fault.py: a fault in the interface leaves no white window: a new one stands there, and a third in a row asks. On every cut.
# TRY=cookies.py: the welcome brings sealed cookies and passwords over from made-up browsers, with a keychain of its own.
set -eu
setopt null_glob
here="${0:A:h}" repo="${0:A:h:h:h:h}"
usage="usage: chromium.sh <folder> [<app>]"
out="${${1:?$usage}:A}" given="${2:+${2:A}}"
work=/Volumes/IntraWork
export CHROMIUM_BUILDS="$("$repo/scripts/browser-builds.sh")"
mkdir -p "$out"

# macOS shows a window the first time it starts an app folder it has not checked. So the one started is this checkout's
# own, or one from the shared pool of checked ones, which build-branch-app.sh takes and fills in place.
key=$(printf %s "$("$repo/scripts/branch-app-dir.sh")" | shasum -a 256 | cut -c1-12)
app="$work/intra-apps-v2/stable-$key/Intra.app"
# TRY_BUILT=1: it is built already, and others play with it now (scripts/ui-walks.sh, deploy.sh).
[[ -z ${TRY_BUILT:-} || -d $app ]] || { print -u2 "chromium.sh: TRY_BUILT, but no app at $app"; exit 1; }
[[ -n $given${TRY_BUILT:-} && -d $app ]] || "$repo/scripts/build-branch-app.sh"
if [[ -n $given ]]; then
  rm -f "${app:h}/.synced-app-key" "$("$repo/scripts/branch-app-dir.sh")/.app-stamp"
  cp "$given/Contents/Info.plist" "$out/Info.plist"
  plutil -replace LSBackgroundOnly -bool true "$out/Info.plist"
  rsync -a --delete --exclude=/Contents/Info.plist "$given/" "$app/"
  cp "$out/Info.plist" "$app/Contents/Info.plist"
  # Its signature is of the list it came with, and the hub knows its window by a signature that holds.
  cmp -s "$out/Info.plist" "$given/Contents/Info.plist" || codesign --force --sign - "$app" 2>/dev/null
fi
[[ -z ${TRY_PUT:-} ]] || { [[ -n $given ]] || { print -u2 "$usage"; exit 2; }; exit 0; }

walk="$here/${TRY:-chromium.py}"
# Ends the run as $1 says, and fails it when a part its walk names was never played, or the walk names none.
ends() {
  python3 -I - "$walk" "$out/parts" <<'END' || exit 1
import ast, sys
named = next((ast.literal_eval(s.value) for s in ast.parse(open(sys.argv[1]).read()).body if isinstance(s, ast.Assign) and getattr(s.targets[0], "id", "") == "PARTS"), None)
played = open(sys.argv[2]).read().splitlines()
if not named: sys.exit("FAIL this walk names no PARTS: nobody would know that one was skipped")
for one in named:
    if one not in played: print(f"FAIL never played to its end: {one}")
for one in sorted(set(played) - set(named)): print(f"FAIL played, but not among its PARTS: {one}")
sys.exit(set(played) != set(named))
END
  exit $1
}
if [[ -z ${TRY:-}${WALK_PART:-} ]]; then
  "$repo/scripts/drive-lib.sh" > /dev/null  # once, not by each
  parts=(window chats pages left) kids=()
  trap 'for one in $kids; do pkill -TERM -P $one; kill $one; done 2>/dev/null; exit 143' INT TERM
  for one in $parts; do
    mkdir -p "$out/$one"
    WALK_PART=$one TRY_BUILT=1 "$here/chromium.sh" "$out/$one" > "$out/$one/walk.log" 2>&1 & kids+=($!)
  done
  green=() red=() rc=0
  for i in {1..$#parts}; do
    if wait $kids[i]; then green+=($parts[i]); else red+=($parts[i]) rc=1; fi
  done
  # The red ones last: who shows the end of this shows them.
  for one in $green $red; do print -r -- "== $one"; cat "$out/$one/walk.log"; done
  (( ! rc )) || print "FAIL red: $red (all of it: $out)"
  : > "$out/parts"
  for one in $parts; do cat "$out/$one/parts" >> "$out/parts" 2>/dev/null || :; done
  ends $rc
fi
clang -dynamiclib -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework AppKit -framework QuartzCore \
  "${FRAME:-$here/frame.m}" -o "$out/frame.dylib"
with=
if [[ ${TRY:-} == web.py ]]; then
  clang -dynamiclib -fobjc-arc -Wall -Wextra -I"$repo/ui/blood-ui/mac" -framework Foundation -framework Network -framework Security "$here/web.m" -o "$out/web.dylib"
  with=":$out/web.dylib"
fi
if [[ ${TRY:-} == prompts.py ]]; then
  clang -dynamiclib -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework Foundation -framework CoreLocation -framework UserNotifications "$here/prompts.m" -o "$out/prompts.dylib"
  with=":$out/prompts.dylib"
fi
if [[ ${TRY:-} == *characters.py ]]; then
  clang -dynamiclib -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework Foundation -framework Metal "$here/new_mac.m" -o "$out/new_mac.dylib"
  with=":$out/new_mac.dylib"
fi
run=$(mktemp -d "$work/runs/window.XXXXXX")  # short: a socket lives in it
: > "$out/parts"
trap '"$here/end-hubs.sh" "$run/app/root"; cp "$run"/app/frame.log "$run"/app/browser.log "$run"/app/*.png "$out" 2>/dev/null; rm -rf "$run"' EXIT
mkdir "$run/home" "$run/tmp"
cap=240; [[ ${TRY_LONG:-} != 1 ]] || cap=600  # cookies.py then waits the five minutes nobody answers
[[ ${TRY:-} != *several.py ]] || cap=480  # its films took 237 s on a Mac at a load of 120
# No switch that makes the browser faster or kinder than the owner's: one that spared pages out of sight hid that Forward hangs (#2909).
start() {  # one start of the app on this run's data, with what is said for it alone
  env "$@" HOME="$run/home" TMPDIR="$run" MAC_CHROMIUM_TMPDIR="$run/tmp" INTRA_HUB_PORT=0 DEV_HUB_PORT=0 APP="$app" NO_SIGN=1 WALK_EXIT_GRACE=15 ENGINE_DIR="$repo" \
    DRIVE="$walk" TRY_OUT="$out" TRY_PORT="${port:-}" DRIVE_LIB="$("$repo/scripts/drive-lib.sh"):$out/frame.dylib$with" DRIVE_URLS="${urls-about:blank}" \
    DRIVE_FLAGS="--disable-gpu ${second:-} ${port:+--proxy-server=127.0.0.1:$port}" \
    python3 -I "$repo/scripts/dev-launch.py" wait "$cap" - -- "$repo/ui/host/try/walk.sh" "$run/app"
}
if [[ -n ${TRY:-} ]]; then
  [[ ${TRY:t} != extension.py ]] || second="--load-extension=$here/fixtures/extension-bar --disable-features=DisableLoadExtensionCommandLineSwitch"
  [[ ${TRY:t} != prompts.py ]] || export DRIVE_ASKS=1
  # A name nobody has is only that when the browser asks for it itself: the walk's proxy would answer for it.
  [[ ${TRY:t} != failed.py ]] || second="--proxy-bypass-list=*.invalid"
  port=$(python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
  none=(DRIVE_ENV=INTRA_CLAUDE_BINARY=/nonexistent/claude)  # no provider runs; the mock does not keep it from asking claude its version (#2534)
  [[ ${TRY:t} != welcome.py ]] || none+=(DRIVE_NEW=1)
  # By its name: the signed app's walks are given by a path, and were never started again (2026-12-24).
  [[ ${TRY:t} == (characters|clear|held|icons|kept|keys|modes|preferences|private|quits|several|unsent|windows).py ]] || { rc=0; start DRIVE_KEEP=0 $none || rc=$?; ends $rc; }
  # All starts are played also when the first one finds something: its rows are one table. The walk quit the app itself.
  rc=0; start DRIVE_KEEP=1 $none || rc=$?
  rm -f "$run/app/root/hub"
  more=; [[ ${TRY:t} != (clear|kept|preferences).py ]] || more=1
  urls=; start DRIVE_REUSE=1 DRIVE_KEEP=${more:-0} WALK_AGAIN=1 $none || rc=$?  # with no address, as the person starts it: one is a page in front
  if [[ -n $more ]]; then  # kept.py was killed, clear.py quit; so did preferences.py, and the person has added an extension since
    [[ ${TRY:t} != preferences.py ]] || second="--load-extension=$here/fixtures/extension-search --disable-features=DisableLoadExtensionCommandLineSwitch"
    rm -f "$run/app/root/hub"; start DRIVE_REUSE=1 WALK_AGAIN=2 $none || rc=$?
  fi
  ends $rc
fi
[[ $WALK_PART == left ]] || { rc=0; start DRIVE_KEEP=0 || rc=$?; exit $rc; }
start DRIVE_KEEP=1 || exit $?
# Quit, and started again on the same data: the window comes back as it was left.
mv "$run/app/frame.log" "$out/frame-first.log"
rm -f "$run/app/go"
start DRIVE_REUSE=1 WALK_AGAIN=1 || exit $?
