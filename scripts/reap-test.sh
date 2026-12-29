#!/bin/zsh
# reap-test.sh: proves scripts/reap.sh on a made-up repo, worktrees and caches in a folder of its own.
# Worktrees: a merged, clean, idle one goes; unmerged, dirty, fresh and in-use ones stay, and after three days an unmerged or
# changed one goes with all it held kept in a ref (an MCP server sitting in one is
# not use). Branch apps follow their branch, and a stable app is recycled into the pool, never deleted. An app folder that a
# process runs from stays where it is, however old it is, by whatever name and however late it was started, and so does all
# that is of a git-locked checkout. Bundles: newest
# 4. Window libraries: newest 6. Apps: newest 10, what staging or the installed app points at, live ones. Runs older
# than a day go, except keep and live ones; on a full disk after three hours. Browser snapshots: current, the newest three, an installed or staged app's
# origin. A browser's clone of its app: a killed one's goes, one whose browser runs, one of the
# installed app and another Chromium's stay. Then: --worktrees and <branch> touch nothing else, and what a killed reap left behind is finished while a live
# one's list is left alone. A removed folder is asserted gone by its own name: the rename is the claim. This
# test holds the background deleter's place itself, so what reap hands it stays in its queue to be read.
set -u
repo=${0:A:h:h}
reap="$repo/scripts/reap.sh"
T=$(mktemp -d "${TMPDIR:-/tmp}/reap-test.XXXXXX"); T=${T:A}
fails=0
typeset -a pids=()
print -rn -- $$ > "$T/.trash-drain.pid"
queued() { tr "\0" "\n" < "$T/.trash-drain.queue" | grep -qF -e "$2" && ok "$1 (handed to the deleter)" || bad "$1: not handed to the deleter ($2)"; }
cleanup() {
  local p
  for p in $pids; do kill "$p" 2>/dev/null; done
  rm -rf "${T:?}"
}
trap cleanup EXIT

ok() { print "PASS $1"; }
bad() { print "FAIL $1"; fails=$(( fails + 1 )); }
check() { # check <name> <present|gone> <path>
  local name=$1 want=$2 at=$3 got=gone
  [[ -e $at || -L $at ]] && got=present
  [[ $got == $want ]] && ok "$name ($want)" || bad "$name: wanted $want, got $got ($at)"
}
says() { [[ $2 == *"$3"* ]] && ok "$1" || bad "$1: did not say \"$3\""; }
live() { ( cd "$1" && exec -a "${2:-sleep}" sleep 3600 ) & pids+=($!); }
old() { touch -t 202601010900 "$@"; }

# --- the repo, its branches and their worktrees ---
gitc() { git -C "$T/repo" "$@" >/dev/null 2>&1; }
mkdir -p "$T/repo" "$T/parent" "$T/work"
gitc init -q -b main
gitc config user.email reap@test.invalid; gitc config user.name "reap test"; gitc config commit.gpgsign false
print base > "$T/repo/f.txt"; gitc add -A; gitc commit -q -m base
landed=(merged live infra dirty untracked fresh landing landinglive)
for b in $landed; do
  gitc checkout -q -b $b main; print $b > "$T/repo/$b.txt"; gitc add -A; gitc commit -q -m $b
  gitc checkout -q main; gitc merge -q --no-ff -m "merge $b" $b
done
gitc checkout -q -b feature/x; print x > "$T/repo/x.txt"; gitc add -A; gitc commit -q -m x; gitc checkout -q main
wt() { gitc worktree add -q "$T/parent/wt-$1" "$2"; }
for b in $landed; do wt $b $b; done
wt feature feature/x
gitc worktree add -q --detach "$T/parent/wt-detached" main
gitc worktree add -q --detach "$T/parent/wt-locked" main; gitc worktree lock --reason "app updates are made here" "$T/parent/wt-locked"
print edit >> "$T/parent/wt-dirty/f.txt"
print new > "$T/parent/wt-untracked/new.txt"
idle() { local g=$(git -C "$T/parent/wt-$1" rev-parse --absolute-git-dir); old "$g/HEAD" "$g/index" "$g/logs/HEAD"; }
for b in merged live infra detached locked landing landinglive; do idle $b; done
day() { local g=$(git -C "$T/parent/wt-$1" rev-parse --absolute-git-dir); touch -t $(date -v-1d +%Y%m%d%H%M) "$g/HEAD" "$g/index" "$g/logs/HEAD"; }
for b in dirty untracked feature; do day $b; done
gitc checkout -q -b left/x main; print l > "$T/repo/left.txt"; gitc add -A; gitc commit -q -m left; gitc checkout -q main
wt left left/x; print more >> "$T/parent/wt-left/f.txt"; print mine > "$T/parent/wt-left/untracked.txt"; idle left
mkdir -p "$T/temp/ui-walks.old" "$T/temp/ui-walks.new" "$T/temp/someone.else" "$T/temp/ui-walks.used" "$T/go/aa"; print x > "$T/go/aa/old"; print x > "$T/go/aa/new"
live "$T/temp/ui-walks.used"; old "$T/temp/ui-walks.old" "$T/temp/ui-walks.used" "$T/temp/someone.else" "$T/go/aa/old"

for n in wt-merged wt-feature wt-live wt-infra wt-gone wt-landing merged landing; do
  mkdir -p "$T/parent/branch-app-$n/Intra.app"; print $n > "$T/parent/branch-app-$n/marker"
done

# --- the caches ---
apps=$T/work/intra-apps-v2 bundles=$T/work/intra-bundles-v2 builds=$T/work/browsers
mkdir -p $apps $bundles $builds "$T/staging/Intra.app/Contents/Resources" "$T/installed"
hex() { printf "$1%.0s" {1..${2:-16}}; }
at() { touch -t 2026010${2}0900 "$1"; }

for i in 1 2 3 4 5 6; do mkdir $bundles/$(hex $i); at $bundles/$(hex $i) $i; done
mkdir $bundles/$(hex 0); at $bundles/$(hex 0) 1; live $bundles/$(hex 0)
mkdir $bundles/.tmp-old $bundles/.tmp-new; old $bundles/.tmp-old

# Oldest first: 0 goes; 1 is staged, 2 installed, 3 live; the ten newest are 4..d.
i=0
for c in 0 1 2 3 4 5 6 7 8 9 a b c d; do
  i=$(( i + 1 )); mkdir -p $apps/$(hex $c)/Intra.app; touch -t 202601$(printf %02d $i)0900 $apps/$(hex $c)
done
ln -s $apps/$(hex 1)/Intra.app "$T/staging/next.app"
ln -s $apps/$(hex 2)/Intra.app "$T/installed/Intra.app"
live $apps/$(hex 3)
stable() { mkdir -p $apps/stable-$1/Intra.app/Contents/MacOS; print $1 > $apps/stable-$1/Intra.app/Contents/MacOS/Chromium; }
stable past; old $apps/stable-past              # past the budget
stable ofmerged; old $apps/stable-ofmerged      # its branch app goes
rm -rf "$T/parent/branch-app-merged/Intra.app"
ln -s $apps/stable-ofmerged/Intra.app "$T/parent/branch-app-merged/Intra.app"
# A checkout's app folder has its name from the checkout's place (build-branch-app.sh). This one has nothing running.
locked=$(print -rn -- "$T/parent/branch-app-wt-locked" | shasum -a 256 | cut -c1-12)
stable $locked; old $apps/stable-$locked
mkdir "$T/parent/branch-app-wt-locked"; ln -s $apps/stable-$locked/Intra.app "$T/parent/branch-app-wt-locked/Intra.app"
# Programs that run, from folders that are old: a checkout fills its folder in place, which leaves the folder's own time as it was.
print '#include <unistd.h>\nint main(void) { return sleep(600); }' | clang -x c - -o "$T/program"  # macOS ends a copy of its own programs
for one in linked late; do stable $one; rm $apps/stable-$one/Intra.app/Contents/MacOS/Chromium; cp "$T/program" $apps/stable-$one/Intra.app/Contents/MacOS/Chromium; old $apps/stable-$one; done
mkdir "$T/elsewhere"; ln -s $apps/stable-linked/Intra.app "$T/elsewhere/Intra.app"
( cd / && exec "$T/elsewhere/Intra.app/Contents/MacOS/Chromium" ) & pids+=($!)  # by the name of a link to it
# This one starts in the moment after the clean-up has looked at what runs.
mkdir "$T/bin"; print "#!/bin/sh
/bin/ps \"\$@\"
[ -e '$T/late' ] || exit 0
rm -f '$T/late'; cd /; '$apps/stable-late/Intra.app/Contents/MacOS/Chromium' > /dev/null 2>&1 < /dev/null & echo \$! > '$T/late.pid'" > "$T/bin/ps"; chmod +x "$T/bin/ps"
mkdir -p $apps/00aa; print x > $apps/00aa/.stable-pool; old $apps/00aa                     # its app was taken
mkdir -p $apps/00bb/Intra.app; print x > $apps/00bb/.stable-pool; old $apps/00bb           # a pooled app
pooled() { grep -lsx $1 $apps/[0-9a-f]*/Intra.app/Contents/MacOS/Chromium(N) /dev/null | head -1; }
mkdir $apps/.tmp-old $apps/.tmp-new; old $apps/.tmp-old

# Oldest first: a is current, b the staged app's origin, f nobody's; c, d and e are the newest three.
i=0
for c in a b f c d e; do i=$(( i + 1 )); mkdir -p $builds/$(hex $c 40)/Chromium.app; at $builds/$(hex $c 40) $i; done
ln -s $(hex a 40) $builds/current
# One that lies whole in the folder before this one, and is only linked here: neither goes (scripts/browser-builds.sh).
mkdir -p $T/work/browsers-before/$(hex 9 40)/Chromium.app; ln -s ../browsers-before/$(hex 9 40) $builds/$(hex 9 40)
hex b 40 > "$T/staging/Intra.app/Contents/Resources/chromium-snapshot"
mkdir $builds/.tmp-old $builds/.tmp-new; old $builds/.tmp-old

runs=$T/work/runs
mkdir -p $runs/{keep,100-old,150-yesterday,180-hours,200-new,300-owner}
touch -t $(date -v-4H +%Y%m%d%H%M) $runs/180-hours
touch -t $(date -v-25H +%Y%m%d%H%M) $runs/150-yesterday
print kept > $runs/keep/output; print x > $runs/keep/old.png; print x > $runs/keep/old.md; old $runs/keep/old.png $runs/keep/old.md
sleep 3600 & pids+=($!); print "$! 0" > $runs/300-owner/owner
old $runs/{keep,100-old,300-owner}

# Clones of an app, as Chromium makes them: the app's files, and its program a hard link to the app's.
clones=$T/clones installed=$apps/$(hex 2)/Intra.app
clone() { # clone <name> <the app's program> [<the app's name>]
  local app=$clones/code_sign_clone.$1/Intra.app.bundle
  mkdir -p $app/Contents/MacOS $app/Contents/Resources/intra
  plutil -create xml1 $app/Contents/Info.plist; plutil -insert CFBundleName -string ${3:-Intra} $app/Contents/Info.plist
  ln "$2" $app/Contents/MacOS/Intra
}
mkdir -p $installed/Contents/MacOS; cp "$T/program" $installed/Contents/MacOS/Intra; cp "$T/program" "$T/killed"
clone runs $apps/stable-linked/Intra.app/Contents/MacOS/Chromium  # by the app's own name
clone killed "$T/killed"; clone other "$T/killed" Chromium; clone foreign "$T/killed"; rmdir $clones/code_sign_clone.foreign/Intra.app.bundle/Contents/Resources/intra
clone installed $installed/Contents/MacOS/Intra  # nothing runs it: it is just about to start
mkdir $clones/code_sign_clone.empty
old $clones/code_sign_clone.*
# The installed app's, in the moment before its program is linked: a copy still, and new.
cp "$T/program" "$T/copied"; clone installed-made "$T/copied"

# The Rust folders beside them are nobody's business any more.
mkdir -p "$T/work/rust-targets/rune-dev-gone" "$T/work/rune-freeze/$(hex a)"
old "$T/work/rust-targets/rune-dev-gone" "$T/work/rune-freeze/$(hex a)"

live "$T/parent/wt-live"
live "$T/parent/wt-landinglive"
live "$T/parent/wt-infra" mcp-server-darwin-arm64
sleep 0.3

run_reap() {
  env PATH="$T/bin:$PATH" INTRA_WORK_ROOT="$T/work" INTRA_BRANCH_APP_PARENT="$T/parent" INTRA_WORKTREE_PARENT="$T/parent" \
    INTRA_RUN_ROOT="$runs" CHROMIUM_BUILDS="$builds" INTRA_STAGING_DIR="$T/staging" INSTALLED_APP="$T/installed/Intra.app" \
    INTRA_SCRATCH_ROOT="$T/scratch" INTRA_TEMP_ROOT="$T/temp" INTRA_GO_CACHE="$T/go" INTRA_CLONES="$clones" INTRA_DISK_FREE_GB=${FREE:-100} \
    INTRA_CHECK_CACHE="$T/check-cache" INTRA_TRASH_ROOT="$T" DEV_REAP_REPO="$T/repo" DEV_REAP_MAIN=main REAP_DU_SECS=2 \
    "$reap" "$@" 2>&1 || bad "reap.sh $* exited $?"
}
# Every name in the tree, but for what a deletion in the background is still taking apart.
tree() { ( cd "$T" && find parent work staging installed -name '.reap-trash-*' -prune -o -print | sort ); }

# --- a dry run and --sizes list and remove nothing ---
before=$(tree)
out=$(run_reap --dry-run); print -r -- "$out" | grep "^FAIL" && fails=$(( fails + 1 ))
says "dry run names a worktree" "$out" "would remove worktree $T/parent/wt-merged "
for d in $bundles/$(hex 1) $apps/$(hex 0) $runs/100-old $builds/$(hex f 40) $T/parent/branch-app-wt-gone; do
  says "dry run names ${d#$T/}" "$out" "would remove $d"
done
says "drives are thinned too" "$out" "beside pictures, films, logs and notes"
[[ $out == *"would remove $runs/180-hours"* ]] && bad "a run of hours goes with room on the disk" || ok "a run of hours stays with room on the disk"
out=$(run_reap --sizes)
[[ $(tree) == "$before" ]] && ok "a dry run and --sizes remove nothing" || bad "a dry run or --sizes changed the tree"

# --- one landed branch: its worktree and app, nothing else; a live one stays ---
run_reap landing >/dev/null
check landing-worktree gone "$T/parent/wt-landing"
check landing-app gone "$T/parent/branch-app-landing"
run_reap landinglive >/dev/null
check landing-live-worktree present "$T/parent/wt-landinglive"
check landing-leaves-other-worktrees present "$T/parent/wt-merged"
check landing-leaves-the-caches present $bundles/$(hex 1)

# --- the sweep's door: worktrees and their apps, no caches ---
out=$(run_reap --worktrees); print -r -- "$out"
check merged-worktree gone "$T/parent/wt-merged"
check merged-app gone "$T/parent/branch-app-merged"
[[ -n $(pooled ofmerged) ]] && ok "its stable app is in the pool" || bad "its stable app was not pooled"
check detached-merged-worktree gone "$T/parent/wt-detached"
for b in live dirty untracked fresh feature locked; do check $b-worktree present "$T/parent/wt-$b"; done
check infra-worktree gone "$T/parent/wt-infra"
check left-worktree gone "$T/parent/wt-left"
kept=$(for f in f.txt left.txt untracked.txt; do git -C "$T/repo" show refs/attic/wt-left:$f; done 2>&1)
[[ $kept == $'base\nmore\nl\nmine' ]] && ok "what a left worktree held is in its ref" || bad "its ref holds: $kept"
check worktrees-leaves-the-caches present $bundles/$(hex 1)
check worktrees-leaves-the-runs present $runs/100-old

# --- what a killed reap left: its list is finished, a live one's is not touched ---
dead=$T/work/.reap-trash-dead-1-1 held=$T/work/.reap-trash-held-1-1
mkdir $dead $held
sh -c 'exit 0' & gone_pid=$!; wait $gone_pid
print -r -- $dead > "$T/work/.reap-pending.$gone_pid"
print -r -- $held > "$T/work/.reap-pending.$pids[1]"
mkdir $bundles/.reap-trash-left-1-1 $T/parent/.reap-trash-left-1-1
old $bundles/.reap-trash-left-1-1 $T/parent/.reap-trash-left-1-1

# --- the whole reap, on a disk that is nearly full ---
touch "$T/late"
out=$(FREE=39 run_reap); print -r -- "$out"
[[ -s $T/late.pid ]] && pids+=($(<$T/late.pid)) && kill -0 $pids[-1] && ok "an app started while the clean-up was at work" || bad "no app was started while the clean-up was at work, so the next lines prove less"
[[ $out == *FAIL* ]] && fails=$(( fails + 1 ))
for i in 1 2; do check bundle-$i gone $bundles/$(hex $i); done
for i in 0 3 4 5 6; do check bundle-$i present $bundles/$(hex $i); done
check app-0 gone $apps/$(hex 0)
for c in 1 2 3 5 6 7 8 9 a b c d; do check app-$c present $apps/$(hex $c); done
check stable-past gone $apps/stable-past
check app-started-by-a-link present $apps/stable-linked/Intra.app
check app-started-meanwhile present $apps/stable-late/Intra.app
check locked-checkout present "$T/parent/wt-locked"
check locked-checkouts-link present "$T/parent/branch-app-wt-locked/Intra.app"
check locked-checkouts-app present $apps/stable-$locked/Intra.app
check pool-marker-alone gone $apps/00aa
check pooled-app present $apps/00bb
[[ -n $(pooled past) ]] && ok "an old stable app is in the pool" || bad "an old stable app was deleted, not pooled"
for d in $bundles $apps $builds; do check ${d:t}-stale-temp gone $d/.tmp-old; check ${d:t}-fresh-temp present $d/.tmp-new; done
for c in a b c d e; do check snapshot-$c present $builds/$(hex $c 40); done
check snapshot-f gone $builds/$(hex f 40)
check snapshot-current present $builds/current
check snapshot-linked present $builds/$(hex 9 40)/Chromium.app
check run-old gone $runs/100-old
check run-yesterday gone $runs/150-yesterday
check run-of-hours-on-a-full-disk gone $runs/180-hours
for r in keep/output keep/old.md 200-new 300-owner; do check run-$r present $runs/$r; done
check clone-of-a-killed-browser gone $clones/code_sign_clone.killed
for n in runs installed installed-made other foreign; do check clone-$n present $clones/code_sign_clone.$n/Intra.app.bundle/Contents/MacOS/Intra; done
check clone-empty present $clones/code_sign_clone.empty
for n in gone merged landing infra; do check $n-app gone "$T/parent/branch-app-wt-$n"; done
for n in feature live; do check $n-app present "$T/parent/branch-app-wt-$n/marker"; done
for b in live dirty untracked fresh feature landinglive; do check $b-worktree-after present "$T/parent/wt-$b"; done
queued old-temp "$T/temp/.reap-trash-ui-walks.old-"
for n in ui-walks.new ui-walks.used someone.else; do check temp-$n present "$T/temp/$n"; done
check go-cache-old gone "$T/go/aa/old"; check go-cache-new present "$T/go/aa/new"
check kept-picture-old gone "$runs/keep/old.png"; check kept-note-old present "$runs/keep/old.md"
check rust-targets present "$T/work/rust-targets/rune-dev-gone"
check frozen-library present "$T/work/rune-freeze/$(hex a)"
check staged-app present "$T/staging/Intra.app/Contents"
queued dead-reap-trash $dead
check dead-reap-list gone "$T/work/.reap-pending.$gone_pid"
check live-reap-trash present $held
check live-reap-list present "$T/work/.reap-pending.$pids[1]"
for d in $bundles $T/parent; do queued ${d:t}-left-trash $d/.reap-trash-left-1-1; done
queued removed-bundle $bundles/.reap-trash-$(hex 1)-
grep -qF -e "$held" "$T/.trash-drain.queue" && bad "a live reap's trash was taken" || ok "a live reap's trash is its own"

# The deleter itself, in a place of its own: what is thrown away goes, all else stays, and how it runs is no background task,
# which macOS leaves without a turn on a loaded Mac.
mkdir -p "$T/drain/.reap-trash-one/in" "$T/drain/kept"; print x > "$T/drain/.reap-trash-one/in/file"
INTRA_TRASH_ROOT="$T/drain" python3 -I "$repo/scripts/trash-drain.py" "$T/drain/.reap-trash-one" "$T/drain/kept" 2>/dev/null
for n in {1..100}; do [[ -e $T/drain/.reap-trash-one || -e $T/drain/.trash-drain.pid ]] && sleep 0.1 || break; done
check drained gone "$T/drain/.reap-trash-one"
check not-trash present "$T/drain/kept"
python3 -I - "$repo/scripts/trash-drain.py" <<'PY' && ok "the deleter gets its turn on a loaded Mac" || bad "the deleter is a background task: on a loaded Mac nothing goes"
import importlib.util, subprocess, sys, time
spec = importlib.util.spec_from_file_location("drain", sys.argv[1]); drain = importlib.util.module_from_spec(spec); spec.loader.exec_module(drain)
def background(how):  # looked at from outside: a background task would not get the turn to say it. 4 is its priority, and only its.
    one = subprocess.Popen(how + ["/bin/sleep", "60"])
    time.sleep(0.5)
    said = subprocess.run(["ps", "-o", "pri=", "-p", str(one.pid)], capture_output=True, text=True).stdout.strip()
    one.kill(); one.wait()
    return int(said) <= 4
assert background(["/usr/sbin/taskpolicy", "-b"]), "this can't tell a background task"
sys.exit(background(drain.LAST))
PY

(( fails == 0 )) || { print "reap-test: $fails failure(s)"; exit 1; }
print "reap-test: all pass"
