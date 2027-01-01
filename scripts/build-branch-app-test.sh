#!/usr/bin/env zsh
# build-branch-app-test.sh: a checkout gets its app also when the others take its bundle out of the shared cache while it
# waits for its window's build, and nothing but folders is ever left in the caches. Builds, browser and caches are made up here.
set -eu
repo=${0:A:h:h}
T=$(mktemp -d "${TMPDIR:-/tmp}/build-branch-app-test.XXXXXX"); T=${T:A}
trap 'rm -rf "${T:?}"' EXIT

# checkout <case>: one with its own caches, a published browser and an app folder that macOS has checked. Its parts are made at once.
checkout() {
  local at=$T/$1 name; local s=$at/repo/scripts mac
  mkdir -p $s $at/builds/one/Chromium.app/Contents/MacOS $at/work/intra-bundles-v2 $at/work/intra-apps-v2/0ld/Intra.app/Contents/MacOS
  cp "$repo"/scripts/{build-branch-app.sh,branch-app-dir.sh,app-exe.sh,claim.py,trash-drain.py} $s/
  ln -s one $at/builds/current
  for mac in $at/builds/one/Chromium.app/Contents/MacOS $at/work/intra-apps-v2/0ld/Intra.app/Contents/MacOS; do print '#!/bin/sh' > $mac/Chromium; chmod +x $mac/Chromium; done
  plutil -create xml1 $at/builds/one/Chromium.app/Contents/Info.plist
  plutil -insert CFBundleExecutable -string Chromium $at/builds/one/Chromium.app/Contents/Info.plist
  touch $at/work/intra-apps-v2/0ld/.stable-pool
  print "#!/bin/sh\necho $at/builds" > $s/browser-builds.sh
  print '#!/bin/sh\ncase $1 in bundle) echo b0b0-quick;; *) echo a0a0;; esac' > $s/app-key.sh
  print "#!/bin/sh\necho made >> $at/bundles-made; mkdir -p \"\$1\"; echo made > \"\$1/hub\"; chmod +x \"\$1/hub\"" > $s/build-intra-bundle.sh
  # The window's build: its turn comes once the bundle is there, and with `taken` the others have pruned that by then.
  print "#!/bin/sh\nif [ -e $at/taken ]; then n=0; until [ -x $at/work/intra-bundles-v2/b0b0-quick/hub ] || [ \$n = 100 ]; do sleep 0.1; n=\$((n + 1)); done
mv $at/work/intra-bundles-v2/b0b0-quick $at/pruned; fi\necho window > \"\$3\"" > $s/blood.sh
  print '#!/bin/sh\n[ -x "$2/hub" ] || { echo "build-app: no bundle at $2" >&2; exit 1; }
mkdir -p "${3%/*}"; cp -R "$1" "$3"; mkdir -p "$3/Contents/Resources" "$3/Contents/Frameworks"; cp -R "$2" "$3/Contents/Resources/intra"; cp "$4" "$3/Contents/Frameworks/librune_window.dylib"' > $s/build-app.sh
  chmod +x $s/*.sh
  git -C $at/repo init -q; git -C $at/repo -c user.name=t -c user.email=t@t.test commit -q --allow-empty -m one
}
cached() { mkdir -p $T/$1/work/intra-bundles-v2/b0b0-quick; print cached > $T/$1/work/intra-bundles-v2/b0b0-quick/hub; chmod +x $T/$1/work/intra-bundles-v2/b0b0-quick/hub; }
gets() {  # gets <case> <what its hub says> <what this proves>: the app is made with that hub, and the caches hold folders alone
  local rc=0 out hub; local -a left
  out=$(INTRA_WORK_ROOT=$T/$1/work INTRA_TRASH_ROOT=$T/$1 $T/$1/repo/scripts/build-branch-app.sh 2>&1) || rc=$?
  hub=$(cat $T/$1/branch-app-repo/Intra.app/Contents/Resources/intra/hub 2>/dev/null) || true
  if (( rc == 0 )) && [[ $hub == $2 ]]; then print "PASS $3"; else print "FAIL $3: exit $rc, its hub says '$hub', it said: ${(F)${(f)out}[-3,-1]}"; fi
  left=($T/$1/work/intra-{bundles,apps}-v2/*(DN.))
  if [[ $1 == stray || $#left == 0 ]]; then print "PASS $3: only folders in the caches"; else print "FAIL $3: this is in the caches and is no folder: $left"; fi
}
{ checkout hit; cached hit; gets hit cached "a bundle that is there is taken"
  [[ ! -e $T/hit/bundles-made ]] && print "PASS and not made again" || print "FAIL a bundle that is there is made again"; } > $T/r.1 2>&1 &
{ checkout pruned; cached pruned; touch $T/pruned/taken; gets pruned cached "a bundle pruned while its checkout waits"
  # The next one with that key.
  rm -f $T/pruned/taken $T/pruned/branch-app-repo/.app-stamp $T/pruned/work/intra-apps-v2/stable-*/.synced-app-key; rm -rf $T/pruned/work/intra-apps-v2/[0-9a-f]*; gets pruned made "the next build with the key of one that was pruned"; } > $T/r.2 2>&1 &
{ checkout own; touch $T/own/taken; gets own made "a bundle made here and pruned while its checkout waits"; } > $T/r.3 2>&1 &
# An older checkout's script may still leave one.
{ checkout stray; touch $T/stray/work/intra-bundles-v2/b0b0-quick; gets stray made "a file in the bundle's place"; } > $T/r.4 2>&1 &
# The app folder that has waited longest runs a program, though its own time is old: the next one is taken. What nobody uses and
# is old goes from the caches, and what runs stays there too.
{ checkout busy; print '#include <unistd.h>\nint main(void) { return sleep(600); }' | clang -x c - -o $T/program  # macOS ends a copy of its own programs
  w=$T/busy/work; mac=$w/intra-apps-v2/0ld/Intra.app/Contents/MacOS
  mkdir -p $w/intra-apps-v2/1free; cp -R $w/intra-apps-v2/0ld/. $w/intra-apps-v2/1free; cp $T/program $mac/program
  for n in 1 2 3 4 5 6; do mkdir -p $w/intra-bundles-v2/$n; touch -t 20260101090$n $w/intra-bundles-v2/$n; done; cp $T/program $w/intra-bundles-v2/1/hub
  touch -t 202601010900 $w/intra-apps-v2/0ld $w/intra-bundles-v2/1; touch -t 202601020900 $w/intra-apps-v2/1free
  ( cd / && exec $mac/program ) & one=$!; ( cd / && exec $w/intra-bundles-v2/1/hub ) & two=$!
  gets busy made "the app folder that waited longest is in use"
  [[ -x $mac/program && ! -e $w/intra-apps-v2/1free/Intra.app ]] && print "PASS and it stays in the pool, the next one is taken" || print "FAIL an app folder was taken while a program ran from it"
  [[ -x $w/intra-bundles-v2/1/hub && ! -e $w/intra-bundles-v2/2 ]] && print "PASS an old bundle stays while a hub runs from it, and the next goes" || print "FAIL a bundle was removed while a hub ran from it: $(/bin/ls $w/intra-bundles-v2 | tr '\n' ' ')"
  kill $one $two; } > $T/r.5 2>&1 &
wait
cat $T/r.*
fails=$(cat $T/r.* | grep -vc '^PASS') || true
(( fails == 0 && $(cat $T/r.* | wc -l) == 15 )) && print "build-branch-app-test: all pass" || { print -u2 "build-branch-app-test: failed"; exit 1; }
