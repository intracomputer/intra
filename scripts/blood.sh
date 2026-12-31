#!/usr/bin/env zsh
# The one door to Blood, for a plug-in whose program/ folder holds a package.blood, or whose blood/
# folder holds a workspace.blood and one folder for each package (plugins/agents/blood/README.md),
# and for the UI, whose workspace is ui/ (ui/README.md):
#
#   scripts/blood.sh fetch                          downloads the packages the two package.lock files pin
#   scripts/blood.sh build <plug-in> [<out>]        <plug-in>/<id>-program (or <out>), release, ad-hoc signed
#   scripts/blood.sh build <plug-in> <out> <package>   another program of the workspace, by its package's name
#   scripts/blood.sh check <plug-in> [<package>]    types, ownership and lints, of all or of one package
#   scripts/blood.sh test <plug-in> [<package>] [-k <words>]   the tests, of all, of one package or by name
#   scripts/blood.sh check|test ui [<package>]      the same for the UI
#                                                   tests go a few files at a time, each time a process of its own
#   scripts/blood.sh web ui <out.wasm>              the page's wasm (ui/webchat); scripts/web-screen.sh makes the whole folder
#   scripts/blood.sh build ui [<out>]               the library Chromium loads (ui/host), ui/librune_window.dylib or <out>
#   scripts/blood.sh build ui <out> --quick         the same for a test app: less optimised, and in its load command it calls itself
#                                                   quick_window.dylib, whatever <out> is, so that no update takes it (deploy.sh)
#   scripts/blood.sh live ui <name> [--light] [--picture <file> [--once]]   ./dev ui: a screen, a story or a sheet, drawn again at every save
#   scripts/blood.sh stage ui                       copies the UI to where it is built and writes what is made from other files; `live` asks for it
#   scripts/blood.sh pictures ui <folder> <list>    arene's demos drawn with the kit, those of the list (scripts/arene/pairs.sh)
#   scripts/blood.sh stories ui [<words>...]        plays the stories on the Blood screens and holds each last frame beside the
#                                                   kept one (ui/stories/README.md); with words, the files or stories named so.
#                                                   Fails on one that passed before (ui/judge/PASSED) and does not now, looks different or is
#                                                   played no more (seen when all are played)
#                                                   On Linux what only a Mac can pass is on a list (ui/judge/MAC_ONLY), and told apart
#                                                   --picture <folder>: a PNG of each, the kept frame on the left and the one now on the right
#                                                   --keep: what they look like now is what they are held to from here on
#   scripts/blood.sh lock ui                        pins the packages the UI names again
#
# Only fetch touches the network. The version is pinned in plugins/blood-sdk/VERSION and run from
# its own toolchain folder, whatever Blood's default is. Blood refuses links inside a workspace,
# so each one gets a kept copy of the workspace (plugins/blood-sdk/workspace.blood, the SDK,
# plugins/blood-git and its program), where Blood's store stays warm, and one more for each further program of it (own, below).
# They sit in ~/Library/Caches/intra-blood, not in the checkout, whose watchers would wake for its thousands of small files; a copy goes when the
# checkout it came from is gone. A copy with no store begins with a clone of the one another checkout used last for the same program
# (warm). One that fell behind, as after a merge of main, goes on from a clone of the nearest one: Blood cuts a program into other
# pieces after every step of its history, so no cache of pieces helps two checkouts, and a merge made most of them again. Blood
# never trims a store (`blood cache prune` empties what the whole Mac shares), so a store past INTRA_BLOOD_STORE_MB starts fresh
# at the next command, unless another command is using it (use_store). All of them together stay under INTRA_BLOOD_STORES_MB: the store used longest ago goes first, its copy
# stays (trim).
# Nothing is made twice: a program, a green test and a green check are kept for all checkouts by the content of what goes
# in (scripts/lib/blood-kept.py), the programs up to INTRA_BLOOD_BUILT_MB. DEV_CACHE=0 makes it again.
# All commands of all checkouts may use all the memory the Mac has: one that would leave it under 6 GB waits
# (scripts/lib/blood-memory.py).
[ -z "${INTRA_BG-}" ] && exec "${0:A:h}/bg.sh" "$0" "$@"
set -eu
setopt extended_glob
zmodload zsh/system
zmodload -F zsh/stat b:zstat
repo="${0:A:h:h}"
sdk="$repo/plugins/blood-sdk"
version="$(<"$sdk/VERSION")"
blood="${BLOOD_HOME:-$HOME/.blood}/toolchains/v$version/blood"
if [[ ! -x $blood ]]; then
  print -u2 "blood: Blood $version is not installed. Run: curl -fsSL https://raw.githubusercontent.com/anomalyco/blood/v$version/tools/install/install.sh | sh -s -- --version $version"
  exit 1
fi
export BLOOD_PKG_CACHE="${INTRA_BLOOD_PKG_CACHE:-$HOME/Library/Caches/intra-blood/pkgs}"
# What Blood shares between workspaces (its compiled standard tables). Its stores are not here: each copy names its own (db_of).
export BLOOD_CACHE_DIR="${BLOOD_PKG_CACHE:h}/blood"
# On a busy Mac Blood falls to one compile step at a time, which made a two-minute build take over ten.
# All its builds together still share one pool of steps, as many as there are cores.
export BLOOD_JOBS="${BLOOD_JOBS:-$(getconf _NPROCESSORS_ONLN)}"
copies="${BLOOD_PKG_CACHE:h}/work"
# The first clang with `#embed`, which takes the shader in (scripts/cloud-setup.sh installs it). The Mac's own has it.
[[ $OSTYPE == darwin* || ! -x /usr/bin/clang-19 ]] || export BLOOD_CC="${BLOOD_CC:-/usr/bin/clang-19}"
# A copy that shares its blocks with the first one, where the disk can.
clone=(-c)
[[ $OSTYPE == darwin* ]] || clone=(--reflink=auto)
free_gb() { df -Pk . | awk 'NR == 2 { print int($4 / 1048576) }'; }
export INTRA_BLOOD_BUILT="${BLOOD_PKG_CACHE:h}/built" INTRA_BLOOD="$blood"
# A copy's store. Blood refuses one inside the workspace it is of, so it stands beside the copies.
db_of() { print -rn -- "${copies:h}/db/${1:t}"; }
for from in "$copies"/*/.from(N); do
  at="$(<"$from")" 2>/dev/null || continue
  [[ -z $at || -d $at ]] || rm -rf "${from:h}" "$(db_of "${from:h}")"
done
# Whole at once: read half written, it named no folder, and another command deleted the copy.
from_is() { print -r -- "$2" > "$1/.from.$$"; mv -f "$1/.from.$$" "$1/.from"; }
copy_of() { print -rn -- "$copies/${1:t}${2:+.$2}-$(print -rn -- "$1" | shasum | cut -c1-8)"; }

sync() { python3 -I "$repo/scripts/lib/blood-sync.py" "$@"; }
stage() {
  local dir=$1 program=$2
  if [[ $program == $repo/ui ]]; then
    mkdir -p "$dir"
    from_is "$dir" "$program"
    sync "$program/" "$dir/" --delete --exclude=.blood --exclude='/.from*' --exclude=/workspace.blood --exclude='/.members*' --exclude=/.pictures --exclude=/kit/defaults.blood --exclude=/kit/icons.blood --exclude=/kit/file_icons.blood --exclude=/kit/Icons.ttf --exclude=/kit/Keys.ttf --exclude=/kit/Heads.ttf \
      --exclude='/lexers/gen_*' --exclude=/hub/routes --exclude=/host/try
    rm -rf "$dir/host/try"  # the walks of the real app: no part of the library, which a change of one made again (3 minutes)
    # Its members are the folders that hold a package, so that no list is there to merge. Never gone and whole
    # at once: the tests and the stories, started together, share this copy.
    ( cd "$program" && printf 'Workspace {\n    members: [\n' && printf '        "%s",\n' **/package.blood(.on:h) && printf '    ]\n}\n' ) > "$dir/.members.$$"
    mv -f "$dir/.members.$$" "$dir/workspace.blood"
    local pid made=()
    python3 -I "$repo/scripts/lib/blood-ffi.py" "$dir" & made+=($!)
    python3 -I "$repo/scripts/lib/blood-theme.py" "$repo" "$dir/kit/defaults.blood" & made+=($!)
    python3 -I "$repo/scripts/lib/blood-icons.py" "$repo" "$dir/kit" & made+=($!)
    python3 -I "$repo/scripts/lib/blood-lexers.py" "$repo/ui/lexers/highlights.wasm" "$dir/lexers" & made+=($!)
    python3 -I "$repo/scripts/lib/blood-hub.py" "$repo" "$dir/hub/routes" & made+=($!)
    for pid in $made; do wait $pid || exit 1; done
    return
  fi
  mkdir -p "$dir/sdk" "$dir/git"
  from_is "$dir" "${plugin:-$repo}"
  if [[ -f $program/workspace.blood ]]; then
    sync "$program/" "$dir/" --delete --exclude=/sdk --exclude=/git --exclude=/package.lock --exclude=/state/defaults.blood --exclude=/main/purple.blood --exclude=/line/mac --exclude=.blood --include='*/' --include='*.blood' --include='*.sql' --include='*.m' --include='*.c' --include='*.h' --exclude='*'
    [[ $program != $repo/hub/blood ]] || python3 -I "$repo/scripts/lib/blood-theme.py" "$repo" "$dir/state/defaults.blood" hub
    # CryptoKit has no names Blood can call: a few lines of Swift give it some (hub/blood/line).
    if [[ $program == $repo/hub/blood && $OSTYPE == darwin* && ( ! -f $dir/line/mac/libintra_line.a || $program/line/mac.swift -nt $dir/line/mac/libintra_line.a || $repo/scripts/blood.sh -nt $dir/line/mac/libintra_line.a ) ]]; then
      mkdir -p "$dir/line/mac"
      xcrun swiftc -O -target "$(uname -m)-apple-macos15.0" -parse-as-library -emit-library -static -module-name intra_line -o "$dir/line/mac/lib.$$" "$program/line/mac.swift"
      mv -f "$dir/line/mac/lib.$$" "$dir/line/mac/libintra_line.a"
    fi
    [[ $program != $repo/plugins/computer/blood ]] || python3 -I "$repo/scripts/lib/blood-theme.py" "$repo" "$dir/main/purple.blood" purple
  else
    mkdir -p "$dir/program"
    sync "$sdk/workspace.blood" "$dir/"
    if [[ -n $program ]]; then
      sync "$program/" "$dir/program/" --delete --include='*/' --include='*.blood' --include='*.c' --exclude='*'
    fi
  fi
  sync "$sdk/" "$dir/sdk/" --delete --exclude=/workspace.blood --exclude=/served.blood --include='*/' --include='*.blood' --include='*.c' --exclude='*'
  sync "$repo/plugins/blood-git/" "$dir/git/" --delete --include='*/' --include='*.blood' --exclude='*'
  python3 -I "$repo/scripts/lib/blood-served.py" "$repo" "${plugin:-}" "$dir/sdk/served.blood"
  python3 -I "$repo/scripts/lib/blood-lock.py" "$sdk/package.lock" "$dir" ${(M)cmd:#fetch}
}

# Every command holds a shared lock on its copy's store, and so does all it starts: the lock goes with
# the open file. Only who gets it alone may start the store fresh or put a nearer one in its place. That is tried, never waited for.
# $1: the command's name, then its words; with them the nearest store is known.
# The size is measured at most every ten minutes; the calls between read the last number.
use_store() {
  local limit=${INTRA_BLOOD_STORE_MB:-} mb=0 use
  # The UI's holds 7 GB after its app, tests and stories. With little room left on the disk one stays smaller.
  [[ -n $limit ]] || limit=$(( $(free_gb) < 50 ? 8000 : 12000 ))
  export BLOOD_DB="$(db_of "$dir")"
  mkdir -p .blood "${BLOOD_DB:h}"
  exec {use}>>.blood/store-use
  store_lock $use LOCK_SH
  local -a nearer=()
  (( ! $# )) || nearer=("${(@f)$(kept near "$@")}") || true
  nearer=(${nearer:#})
  if [[ ! -d $BLOOD_DB ]]; then
    warm $(( limit * 3 / 4 ))
  elif (( $#nearer )); then
    if store_lock $use 'LOCK_EX | LOCK_NB'; then
      mkdir -p .blood/behind.$$
      mv "$BLOOD_DB" .blood/behind.$$/db
      [[ ! -d .blood/went ]] || mv .blood/went .blood/behind.$$/
      warm $(( limit * 3 / 4 ))
      if [[ -d $BLOOD_DB ]]; then rm -f .blood/store-size; else
        mv .blood/behind.$$/db "$BLOOD_DB"
        [[ ! -d .blood/behind.$$/went ]] || mv .blood/behind.$$/went .blood/
      fi
    fi
    store_lock $use LOCK_SH
  fi
  if [[ -d $BLOOD_DB && -z .blood/store-size(#qNmm-10) ]]; then
    measure "$dir"
    # What takes time here is not the command's: it goes on by itself, and keeps no lock or pipe of ours open.
    trim </dev/null >/dev/null 2>&1 3>&- {use}>&- &!
  fi
  if (( $(store_mb) > limit )); then
    # Read again once alone: another command may just have started it fresh.
    if store_lock $use 'LOCK_EX | LOCK_NB'; then
      mb=$(store_mb)
      if (( mb > limit )); then
        mv "$BLOOD_DB" .blood/old-store.$$
        rm -f .blood/store-size
        warm $(( limit * 3 / 4 ))
        print -u2 "blood: this checkout's build store had grown to $mb MB (limit $limit); it starts fresh, so this run may be slower"
      fi
    fi
    store_lock $use LOCK_SH
  fi
  rm -rf .blood/old-store.*(N) .blood/warm.*(N/mh+1) || true
  # Thousands of files: they go by themselves.
  if [[ -n .blood/behind.*(#qN/) ]]; then rm -rf .blood/behind.*(N/) </dev/null >/dev/null 2>&1 3>&- {use}>&- &!; fi
}
# Files of a running command go while they are counted.
measure() {
  local mb="$(python3 -I "$repo/scripts/lib/blood-size.py" "$(db_of "$1")" 2>/dev/null || true)" of="$1/.blood"
  local new="$of/store-size.$sysparams[pid]"  # $$ is the same in every part of a command
  print -r -- "${mb#* }" > "$new"
  mv -f "$new" "$of/store-own"
  print -r -- "${mb% *}" > "$new"
  mv -f "$new" "$of/store-size"
}
# A store of the same program is cloned that no command uses now: Blood names what is in one by its content, so what does not fit this
# checkout is only not found. What was used last is nearest to today's code; one under a quarter as full as the fullest has done too little.
# Three quarters of the limit at most, or it would soon start fresh. Another new checkout may be copying the same one: that takes
# seconds, and beginning with an older one costs minutes, so it is waited for. The parts of one command begin together: one copies.
# Those in $nearer go before all: they made this very command, of nearly the same (blood-kept.py near).
warm() {
  local turn
  exec {turn}>>.blood/warming
  store_lock $turn LOCK_EX
  [[ -d $BLOOD_DB ]] || { rm -rf .blood/went; clone_nearest "$1"; }
  exec {turn}>&-
}
clone_nearest() {
  local from size one theirs use no most=0 kind of="${plugin#$repo/}"
  [[ -n $of ]] || return 0
  local -a found=()
  # Of the same program; when none has one yet, of its workspace, this checkout's too: most of what it is made of is there.
  for kind in "${${dir:t}%-*}-" ""; do
    for from in "$copies"/$kind*/.from(N); do
      one="${from:h}/.blood" size=0
      [[ ${from:h} != $dir && "$(<"$from")" == */$of && -d $(db_of "${from:h}") && -f $one/store-size && -n $from(#qNmh-24) ]] || continue
      read -r size < "$one/store-size" || continue
      (( size > 50 && size <= $1 )) || continue
      found+=("$(zstat +mtime "$from") $size $one")
      (( size <= most )) || most=$size
    done
    (( ! $#found )) || break
  done
  found=("${(@On)found}")
  for (( no = $#nearer; no; no-- )); do found=(${(M)found:#* ${nearer[no]}/.blood} ${found:#* ${nearer[no]}/.blood}); done
  (( ! $#nearer )) || most=0
  # One behind is left for a nearer one alone.
  [[ ! -d .blood/behind.$$ ]] || found=(${(M)found:#* (${(~j:|:)nearer})/.blood})
  for one in "${found[@]}"; do
    one="${one#* }" size="${one%% *}" one="${one#* }"
    theirs="$(db_of "${one:h}")"
    (( size * 4 >= most )) || continue
    { exec {use}>>"$one/store-use" } 2>/dev/null || continue
    no=0
    until store_lock $use 'LOCK_EX | LOCK_NB'; do
      # Twice without the mark: it goes just before the lock does, and comes just after.
      if [[ -n $one/copied(#qNms-60) ]]; then no=0; elif (( no++ )); then exec {use}>&-; continue 2; fi
      sleep 0.2
    done
    touch "$one/copied"
    [[ ! -d $one/went ]] || /bin/cp $clone -R "$one/went" .blood/went 2>/dev/null || true
    if /bin/cp $clone -R "$theirs" ".blood/warm.$$" 2>/dev/null; then
      rm -f "$one/copied"
      exec {use}>&-
      # Not mv: a command beside this one may have made the store first, and it would put this one inside.
      perl -e 'exit !rename($ARGV[0], $ARGV[1])' .blood/warm.$$ "$BLOOD_DB" || rm -rf .blood/warm.$$
      return 0
    fi
    rm -f "$one/copied"
    exec {use}>&-
    rm -rf .blood/warm.$$
  done
}
# All stores together, by the sizes written down: what each has to itself, and once for each workspace what they share, which is most of a store that began
# as a clone. (Seven of the UI held 45 GB by `du`, of which 5 GB were in one store alone, 2026-12-25; counted as 45, all but the last few
# went, and nearly every lane began again after a clone's.) What is shared becomes a store's own when the others go, so it is measured
# again after an hour. The three (two) used last of each program stay, so that a new checkout begins warm, and so does one in use. One at
# a time does this, and a store is out of the way before its files go. A size is taken as a command begins, so what that one added is
# counted here, once, when it is ten minutes old.
trim() {
  local limit=${INTRA_BLOOD_STORES_MB:-} all=0 stay=3 turn from at size own name use one
  local -A seen=() shared=()
  local -a old=()
  # With less room left on the disk fewer stay: 50 GB of them while 80 are free, 30 at 60, 20 at 50. (One step at 50 let them grow
  # into whatever was freed until the disk stood at 50 again, 2026-12-25.)
  if [[ -z $limit ]]; then
    limit=$(( ($(free_gb) - 30) * 1000 ))
    (( limit <= 50000 )) || limit=50000
    (( limit >= 20000 )) || limit=20000
    (( limit >= 30000 )) || stay=2
  fi
  exec {turn}>>"$copies/.trim"
  store_lock $turn 'LOCK_EX | LOCK_NB' || return 0
  # Every command writes its .from, so the newest was used last.
  for from in "$copies"/*/.from(N.om); do
    at="${from:h}/.blood" name="${${from:h:t}%-*}" size=0
    [[ -d $(db_of "${from:h}") ]] || continue
    # A whole checkout's, for fetch alone, is named by its folder.
    [[ ! -d "$(<"$from")/plugins" ]] || name=/fetch
    if [[ -z $from(#qNmm-10) ]] && (( $(zstat +mtime "$at/store-size" 2>/dev/null || print 0) < $(zstat +mtime "$from") + 600 )) ||
      [[ -n $at/store-own(#qNmm+60) ]]; then measure "${from:h}"; fi
    { read -r size < "$at/store-size" } 2>/dev/null || size=0
    { read -r own < "$at/store-own" } 2>/dev/null || own=$size
    all=$(( all + own ))
    # The stores of one workspace are clones of each other, whichever of its programs they are for.
    (( size - own <= ${shared[${name%%.*}]:-0} )) || shared[${name%%.*}]=$(( size - own ))
    seen[$name]=$(( ${seen[$name]:-0} + 1 ))
    (( seen[$name] <= stay )) || old=("$own $at" "${old[@]}")
  done
  for size in ${(v)shared}; do all=$(( all + size )); done
  for one in "${old[@]}"; do
    (( all > limit )) || break
    own="${one%% *}" at="${one#* }"
    { exec {use}>>"$at/store-use" } || continue
    if store_lock $use 'LOCK_EX | LOCK_NB' && mv "$(db_of "${at:h}")" "$at/old-store.$$"; then
      rm -f "$at"/store-{size,own}
      all=$(( all - own ))
    fi
    exec {use}>&-
    rm -rf "$at/old-store.$$"
  done
}
store_lock() { perl -e 'use Fcntl ":flock"; open(my $f, ">>&=", $ARGV[0]) or die "blood: store lock: $!\n"; exit(flock($f, eval $ARGV[1]) ? 0 : 1)' "$1" "$2"; }
store_mb() { local mb=""; [[ -d $BLOOD_DB && -f .blood/store-size ]] && read -r mb < .blood/store-size; print -r -- "${mb:-0}"; }

# Every Blood command goes through here, by its name: all of them, of every checkout, share the memory of the Mac
# (scripts/lib/blood-memory.py). It speaks on 3, past what is kept for the end.
within() { INTRA_BLOOD_KEY="$key" python3 -I "$repo/scripts/lib/blood-memory.py" "$1" "${shut[@]}" "$blood" "${@:2}"; }
exec 3>&2
shut=()

cmd=${1:-} plugin=""
if [[ $cmd == fetch ]]; then
  dir="$(copy_of "$repo")"
  stage "$dir" ""
  cd "$dir"
  use_store
  "$blood" pkg fetch  # it compiles nothing, so it waits for nobody
  dir="$(copy_of "$repo/ui")"
  stage "$dir" "$repo/ui"
  cd "$dir"
  plugin="$repo/ui"
  use_store  # before Blood makes an empty one
  "$blood" pkg fetch
  exit
fi
[[ $cmd == (build|check|test|lock|live|stage|pictures|stories|web) && $# -ge 2 ]] || { print -u2 "usage: scripts/blood.sh fetch | build <plug-in> [<out> [<package>]] | check <plug-in> [<package>] | test <plug-in> [<package>] [-k <words>] | live ui <name>"; exit 2; }
plugin="${2:A}"
id="${plugin:t}"
program="$plugin/program" entry=program.main package=program
kind=()
[[ $plugin == $repo/ui ]] && program="$plugin" package="" entry=host kind=(--emit cdylib)
[[ -f $plugin/blood/workspace.blood ]] && program="$plugin/blood" entry=main.main package=""
[[ $program == $repo/ui || -f $program/package.blood || -f $program/workspace.blood ]] || { print -u2 "blood: $plugin has no program/package.blood"; exit 1; }
if [[ $cmd == build && ${4:-} == --quick ]]; then
  [[ $plugin == $repo/ui ]] || { print -u2 "blood: --quick is for the window's library alone"; exit 2; }
  kind+=(--dev)
elif [[ $cmd == build && -n ${4:-} ]]; then entry="$4.main"; fi
named=""
[[ $cmd == (check|test) && ${3:-} != -* ]] && named="${3:-}"
package="${named:-$package}"
out="${3:-$plugin/$id-program}"
[[ $plugin == $repo/ui ]] && out="${3:-$plugin/librune_window.dylib}"
out="${out:A}"
# Of all the programs built in one store Blood knows only the last one's answers. After another one it checks everything again: one changed
# line cost the window's library 12 s of processor after itself and 130 s after the judge, the judge 15 s and 200 s (2026-12-25). So a
# program that is not the workspace's own has a copy, and with it a store, of its own. Tests and checks do that to nobody.
own=""
case $cmd in
  stories) own=judge ;;
  pictures) own=gallery ;;
  live | stage) own=reload ;;
  web) own=web ;;
  build) [[ ${4:-} == --quick ]] || own="${4:-}" ;;
esac
dir="$(copy_of "$plugin" $own)"
stage "$dir" "$program"
cd "$dir"
[[ $cmd == build || -z $package || -d $package ]] || { print -u2 "blood: $package is not a package of $plugin"; exit 1; }

part="" using="" parts_at=""
# One check of the whole program goes before the tests of a command. Blood saves what a test run learned only for code that a check has
# accepted: without it one changed line cost `test ui app` 217 s of processor every time, with it 77 s and the check's 2 to 5
# (2026-12-25). And it names code that does not compile at once, where a test build of it checks the package anew for each of its tests,
# for an hour. When it is red the package decides: its own fault ends its tests, another package's does not.
checked() {
  local turn rc=0
  exec {turn}>>"$parts_at/turn"
  store_lock $turn LOCK_EX
  if [[ ! -e $parts_at/checked ]]; then
    # Without the turn: what Blood leaves running for a while would keep it.
    ( within "check ${plugin#$repo/}" check {turn}>&- ) >/dev/null 2>&1 || rc=$?
    print $rc > "$parts_at/checked"
  fi
  rc="$(<"$parts_at/checked")"
  exec {turn}>&-
  (( ! rc )) || within "check $1" check "$part" 2>&1
}
# One Blood command, for real; what it said is told when it fails, and a test's last line always.
make() {
  local log rc=0 tries=0 of="$1"; local -a shut=(); shift
  [[ -n $using ]] || { use_store "$1 $of" "$@"; using=1; }
  # A test sees no more of the Mac than its key does.
  [[ $1 != test ]] || shut=("${(@f)$(kept shut "${@:2}")}")
  (( $#shut )) || [[ $1 != test ]] || return 1
  [[ $1 != test ]] || log="$(checked "$of")" || { rc=$?; print -ru2 -- "$log"; return $rc; }
  # Blood refuses tests when another command moved the store meanwhile: the packages of one run do so to each other, the first time
  # after an edit. What refused them is over by then, so they are asked for again.
  while :; do
    rc=0
    log="$(within "$1 $of" "$@" 2>&1)" || rc=$?
    [[ $1 == test && $log == *"superseded K2 test"* ]] && (( rc && tries++ < 4 )) || break
  done
  # Tests by name are a program of their own, which begins from nothing. The whole package goes on from its last run.
  if [[ $1 == test && -n ${(M)@:#-k} && $log != *"no matching tests"* ]] && (( $(cat ${(M)@:#*_tests.blood} | grep -c '^test ') > 128 )); then
    print -u3 "blood: without -k the whole of $of is likely cheaper: in ui/app five tests by name took 190 s of processor, the whole package 77"
  fi
  if (( rc )); then
    print -ru2 -- "$log"
    [[ $1 != test || $log != *"superseded K2 test"* ]] || print -u2 "blood: this says nothing of your change: Blood refused the tests of $of five times, as other commands were changing this checkout's store. Run them again."
    [[ $1 != test || $log != *(IoError|not permitted|NotFound)* ]] || print -u2 "blood: a test reads outside its copy only what its package.blood names: // tests read: ~/a/folder \$NAME (scripts/lib/blood-kept.py)"
    [[ $log == *"blood pkg fetch"* ]] && print -u2 "blood: the pinned packages are not here. Run: ./dev setup"
  else
    # A few tests by name made only a part.
    [[ -n ${(M)@:#-k} ]] || kept went "$1 $of" "$@" || true
    [[ $1 != test ]] || print -r -- "${log##*$'\n'}"
  fi
  return $rc
}

kept() { python3 -I "$repo/scripts/lib/blood-kept.py" "$@"; }
key="" turn=""
# What this makes is looked for first (`there`), and looked for again once no other command makes the same.
first() {
  [[ ${DEV_CACHE:-1} != 0 ]] || return 1
  there "$@" && return
  mkdir -p "$INTRA_BLOOD_BUILT"
  exec {turn}>>"$INTRA_BLOOD_BUILT/.turn-$key"
  kept turn "$key" $turn "$1"
  there "$@" && done_with
}
# What Blood leaves running for a while holds the file open too: the turn is given back by word.
done_with() { [[ -z $turn ]] || { store_lock $turn LOCK_UN; exec {turn}>&-; turn=""; } }

# check and test: what passed with exactly this going in is not run again.
run() {
  local said rc=0 of="${plugin#$repo/}${part:+/$part}"
  there() { said="$(kept green "$key" 2>/dev/null)"; }
  key="$(kept key "$@")" || return 1
  if first "$1 $of"; then
    [[ $1 != test ]] || print -r -- "$said (kept)"
    return
  fi
  said="$(make "$of" "$@")" || rc=$?
  # Edited meanwhile: it says nothing of what is there now, nor of what was.
  if (( ! rc )) && [[ $(kept key "$@") == $key ]]; then kept good "$key" "$said"; fi
  done_with
  [[ -z $said ]] || print -r -- "$said"
  return $rc
}
# macOS starts no program without a signature.
sign() { [[ $OSTYPE != darwin* ]] || codesign --force --sign - "$1" 2>/dev/null; }
# A program at $2, made from the entry $1 with the flags after it. A library carries the name it is made under, and so does a signature.
# With --dev it is less optimised, for development and tests alone, and made anew piece by piece: after a changed line of a screen the
# judge took 8 s of one core and 4 GB, where the one for shipping compiled 267 pieces again and held 9 GB meanwhile (2026-12-24). The
# window's library, in seconds of processor, for shipping and quick: 514 and 222 with no store, 441 and 156 after a merge of main,
# 208 and 12 after a changed line (2026-12-25).
build() {
  local to="$2" made="$2.$$/${2:t}" rc=0 name="${plugin#$repo/} $1"; local -a words=("$1" "${@:3}")
  # Blood proves the C headers three times to note that a program is finished, for the next build of the same to the same path. No two
  # of ours have one path, and what is the same is taken before (first). With this it leaves the note, and two proofs, out.
  local -x BLOOD_DEV_STATS=1
  if (( ${words[(Ie)--dev]} )); then
    [[ $1 != host ]] || made="${made:h}/quick_window.dylib"
    # Its memory is not that of the one that ships. And as for a test: after one changed line LLVM's way writes one piece of a hundred,
    # Blood's own the whole program.
    name+=" quick"
    local -x BLOOD_DEV_BACKEND="${BLOOD_DEV_BACKEND:-llvm}"
  fi
  mkdir "${made:h}"
  trap "rm -rf ${(q)made:h}" EXIT  # when this function ends
  there() { kept take "$key" "$made"; }
  key="$(kept key build "${words[@]}" "${made:t}")" || return 1
  if ! first "build $name"; then
    make "$name" build "${words[@]}" -o "$made" && sign "$made" || rc=$?
    if (( ! rc )) && [[ $(kept key build "${words[@]}" "${made:t}") == $key ]]; then kept keep "$key" "$made" || true; fi
    done_with
  fi
  (( rc )) || mv -f "$made" "$to"
  return $rc
}

# The tests of a package are one program: most of its time is the compile, which costs the same for two tests or for all. A red
# one stops no other, and the end names every package that failed.
run_tests() {
  local file at rc none=0 n
  local -A files_of=()
  local -a parts=() red=() pids=()
  for file in ${package:-*}/**/*_tests.blood(N); do
    at="${file:h}"
    until [[ -f $at/package.blood ]]; do at="${at:h}"; done
    # stage puts git into every copy, but only a program that uses it names it as a member. Any other one left out is told.
    [[ $at != git || "$(<workspace.blood)" == *"\"$at\""* ]] || continue
    files_of[$at]+="$file"$'\n'
  done
  (( ${#files_of} )) || { [[ -z $named ]] && exit 0; print -u2 "blood: $named has no tests"; exit 1; }
  parts=("${(@ok)files_of}")
  local said="$dir/.blood/said.$$"
  export INTRA_BLOOD_RUN=$$
  mkdir -p "$said"
  parts_at="$said"
  # What ends this ends them.
  trap 'kill $pids 2>/dev/null; rm -rf "$said"; exit 143' TERM INT HUP
  for at in "${parts[@]}"; do
    # Its files, as a folder would bring the packages inside it along.
    ( part="$at"; run test ${(f)files_of[$at]} "$@" ) > "$said/${#pids}" 2>&1 &
    pids+=($!)
  done
  for (( n = 1; n <= ${#parts}; n++ )); do
    rc=0
    wait ${pids[n]} || rc=$?
    # None of its tests is named so (-k). One that does not compile gives 2 as well, and is red.
    if (( rc == 2 && $# )) && [[ "$(<"$said/$((n - 1))")" == *": no matching tests"* ]]; then none=$((none + 1)); continue; fi
    (( ! rc )) || red+=("${parts[n]}")
    if (( ${#parts} == 1 )); then cat "$said/$((n - 1))"; else print -r -- "${parts[n]}: $(<"$said/$((n - 1))")"; fi
  done
  rm -rf "$said"
  (( none < ${#parts} )) || { print -u2 "blood: no test is named so"; return 2; }
  (( ${#red} )) || return 0
  (( ${#parts} == 1 )) || print -u2 "blood: ${#red} of ${#parts} failed: ${(j:, :)red}"
  return 1
}

# What `live` draws: a sheet by its own name (ui/gallery), else the first story file with the word in its name, of one plug-in
# (code/sidebar) or of any. `--` and words of a story's title after it pick one of the file.
find_live() {
  image=reload.board
  ! grep -q "=> \"$name\"$" "$repo/ui/gallery/main.blood" || return 0
  # Settings has no stories: it is drawn over the answers the contract gives as examples.
  [[ $name != settings(|/*) ]] || { image=reload.preferences; [[ $name == */* ]] || name+=/; return 0; }
  local of="*" word="${name%%--*}" files=()
  [[ $word != (code|browser|viewer) ]] || word+=/
  [[ $word != */* ]] || of="${word%%/*}" word="${word#*/}"
  files=("$repo"/plugins/${~of}/house/stories/$word.json(N) "$repo"/plugins/${~of}/house/stories/*$word*.json(Nn))
  (( $#files )) || { print -u2 "blood: no sheet and no story file is named $name"; exit 1; }
  of="${${files[1]#$repo/plugins/}%%/*}"
  image=reload.$of
  [[ $name != *--* ]] && name="$of/${files[1]:t:r}" || name="$of/${files[1]:t:r}--${name#*--}"
  files=(${(u)files:t:r})
  print -u2 "$name$( (( $#files < 2 )) || print -rn -- "; also named so: ${files[2,9]}" )"
}

case $cmd in
  check) part="$named"; run check ${named:-} ;;
  stage) ;;
  web)
    [[ $plugin == $repo/ui && -n ${3:-} ]] || { print -u2 "blood: web ui <out.wasm>"; exit 2; }
    out="${3:a}"
    # For speed: built for its size (`z`) a scroll took twice the processor, which a phone does not have, for 0.6 MB less to download once.
    build webchat "$out" --emit cdylib --target wasm32-unknown-unknown --opt 3
    ;;
  live)
    name="" picture="" theme=dark once=()
    for (( n = 3; n <= $#; n++ )); do
      case ${@[n]} in
        --light) theme=light ;;
        --once) once=(once) ;;
        --picture) n=$((n + 1)); picture="${${@[n]:-}:A}" ;;
        *) name="${@[n]}" ;;
      esac
    done
    [[ -n $name && ( -z $once || -n $picture ) ]] || { print -u2 "blood: ./dev ui <screen, story or sheet> [--light] [--picture <file> [--once]]"; exit 2; }
    find_live
    at="$dir/.pictures"
    mkdir -p "$at" ${picture:+"${picture:h}"}
    "$repo/scripts/app-fonts.sh" "$at/fonts" & fonts=$!
    build reload.main "$at/reload" --dev --export-rt
    wait $fonts
    use_store
    # Its images are the only Blood command that does not go by `make`: the program that stays asks for them itself.
    exec "$at/reload" $once "$name" "$repo" "$dir" "$at/fonts" "$picture" $theme \
      python3 -I "$repo/scripts/lib/blood-memory.py" "live ui" "$blood" build $image --dev --emit dylib
    ;;
  pictures)
    [[ -n ${4:-} ]] || { print -u2 "blood: pictures ui <folder> <list>; for a sheet of our own: ./dev ui <sheet> --picture <file>"; exit 2; }
    at="$dir/.pictures"
    mkdir -p "$out" "$at"
    "$repo/scripts/app-fonts.sh" "$at/fonts"
    build pictures.main "$at/gallery" --dev
    # The list is drawn in four parts beside each other.
    parts=() lines=("${(@f)$(<"$4")}")
    for i in 1 2 3 4; do
      print -rl -- "${(@)lines[$(( ($#lines * (i - 1)) / 4 + 1 )),$(( ($#lines * i) / 4 ))]}" > "$at/jobs.$$.$i"
      "$at/gallery" "$at/fonts" "$out" "$at/jobs.$$.$i" & parts+=($!)
    done
    bad=0; for pid in $parts; do wait $pid || bad=1; done
    rm -f "$at/jobs.$$".<1-4>
    exit $bad
    ;;
  stories)
    at="$dir/.pictures"
    mkdir -p "$at"
    "$repo/scripts/app-fonts.sh" "$at/fonts"
    build judging.main "$at/judge" --dev
    trap 'rm -f "$at"/judge.$$*' EXIT
    ln "$at/judge" "$at/judge.$$"
    words=("${@:3}") pictures="" at_picture=${${@:3}[(i)--picture]}
    if (( at_picture < $#words )); then
      pictures="${words[at_picture + 1]:A}"
      words[at_picture,at_picture+1]=()
      mkdir -p "$pictures"
    elif (( at_picture == $#words )); then print -u2 "blood: --picture needs a folder"; exit 2; fi
    keep=${(M)words:#--keep} words=(${words:#--keep}) frames="${INTRA_KEPT:-/Volumes/IntraWork/runs/keep/frames}" passed="$repo/ui/judge/PASSED"
    # The frames PASSED names are the Mac's, letters measured by it and all. A Linux machine holds its stories to their own checks, and
    # to the frames it kept itself the first time: played before a change and after it, they say what the change made look different.
    # What only a Mac can pass is on a list, each with its reason.
    alone=""
    if [[ $OSTYPE == darwin* ]]; then
      [[ -f $passed ]] || { print -u2 "blood: ui/judge/PASSED is missing: it names every story that passed. Take it back from git"; exit 1; }
    else
      frames="${INTRA_KEPT:-${BLOOD_PKG_CACHE:h}/frames}" passed="$frames/PASSED" alone="$repo/ui/judge/MAC_ONLY"
      [[ -f $alone ]] || { print -u2 "blood: ui/judge/MAC_ONLY is missing: it names every story that only a Mac can pass"; exit 1; }
      if [[ ! -f $passed ]]; then
        print -u2 "blood: no frames are kept on this machine yet: the stories are held to their own checks, and what passes is kept"
        mkdir -p "$frames"
        : > "$passed"
      fi
    fi
    mkdir -p "$frames"
    # Which story presses the keys of which kind of part is dealt before the run, from the last green one of this checkout, or of
    # another at first. A run by words presses all that its stories show.
    dealt="$at/dealt" deals="${INTRA_BLOOD_BUILT:h}/dealt" deal=""
    if (( ! $#words )); then
      [[ -f $dealt || ! -f $deals ]] || cp "$deals" "$dealt"
      [[ ! -f $dealt ]] || { cp "$dealt" "$at/judge.$$.dealt" && deal="$at/judge.$$.dealt"; }
    fi
    # Twelve parts, six at once. What a part plays never changes, so a story that fails does so again in the same place; which process has
    # it does not matter. The even ones play in the dark, press the keys and take much longer, so they go first, and the light ones fill
    # what is left. (As six parts, three had all the dark, and the others were done at half time.) One that breaks off fails the run.
    parts=12 rc=0
    print -l {0..$((parts - 1))..2} {1..$((parts - 1))..2} |
      xargs -P 6 -n 1 zsh -c 'n=$@[-1]; "$2" "${@:3:4}" $n/$1 "${@:7:$# - 7}" > "$2.$n" || exit 1' part $parts "$at/judge.$$" \
        "$at/fonts" "$frames" "$passed" "$repo/plugins" "$pictures" "$keep" "$deal" "${words[@]}" || { rc=1; print -u2 "blood: a part of the stories broke off"; }
    # A story that changed may no longer show a kind it was dealt: one that does is played once more and presses it.
    if [[ -n $deal ]] && (( ! rc )); then
      lost=("${(@f)$(python3 -I "$repo/scripts/lib/stories-keys.py" left "$deal" "$deal.rest" "$at/judge.$$".<->)}") lost=(${lost:#})
      (( ! $#lost )) || "$at/judge.$$" "$at/fonts" "$frames" "$passed" "$repo/plugins" 0/2 "" "" "$deal.rest" "${lost[@]}" > "$at/judge.$$.again" ||
        { rc=1; print -u2 "blood: a part of the stories broke off"; }
      [[ ! -f $at/judge.$$.again ]] || grep -v $'^=\t[^\t]*\tpass\t' "$at/judge.$$.again" > "$at/judge.$$.$parts" || true
    fi
    whole=$(( ! rc && ! $#words ))
    awk -v whole=$whole -v keep="$keep" -v alone="$alone" -v passed="$passed" -v later="$at/judge.$$.passed" -f "$repo/scripts/lib/stories-count.awk" "$at/judge.$$".<-> || rc=1
    LC_ALL=C sort -o "$passed" "$at/judge.$$.passed"
    if (( ! rc && whole )); then
      python3 -I "$repo/scripts/lib/stories-keys.py" deal "$at/judge.$$".<-> > "$at/judge.$$.next"
      cp "$at/judge.$$.next" "$deals.$$" && mv -f "$deals.$$" "$deals"
      mv -f "$at/judge.$$.next" "$dealt"
    fi
    exit $rc
    ;;
  lock) within "lock ui" pkg lock && cp package.lock "$program/" ;;
  test)
    # Blood keeps verdicts, and a kept one hid a test that fails.
    export BLOOD_NO_VERDICT_CACHE=1
    # Its own arm64 way writes the whole program anew each time, changed or not; LLVM's keeps each piece in the store and,
    # after one changed line, writes one of a hundred.
    export BLOOD_DEV_BACKEND="${BLOOD_DEV_BACKEND:-llvm}"
    # Its worker outlives a run. It leaves by itself: ending it here ended other runs of the same program.
    export BLOOD_WORKER_IDLE_MS=5000
    run_tests "${@:$(( ${#named} ? 4 : 3 ))}"
    ;;
  build)
    # What draws a screen again at every save (ui/reload) is for development alone. The library does not tell: its names are stripped.
    if [[ $program == $repo/ui && $entry == host ]]; then
      used="$(kept uses host)"
      for one in ${(f)used}; do
        [[ $one != (reload|stories|gallery) ]] || { print -u2 "blood: the app's library would be built with $one, which is for development alone"; exit 1; }
      done
    fi
    build $entry "$out" $kind
    ;;
esac
