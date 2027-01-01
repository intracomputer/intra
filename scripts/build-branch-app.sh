#!/usr/bin/env zsh
# build-branch-app.sh: ensures THIS checkout's Intra.app exists at scripts/branch-app-dir.sh, so ./dev qa and
# ui/host/try/chromium.sh prove the branch in the real app. Called by ./dev app; run it through there.
#
# Shared stores, each entry under the content it is made of (atomic rename, no locks), in $INTRA_WORK_ROOT or
# /Volumes/IntraWork:
#   intra-bundles-v2/<key>              the hub, the contract and the plug-ins' programs (build-intra-bundle.sh)
#   intra-apps-v2/<key>/Intra.app       assembled apps (build-app.sh)
#   $(browser-builds.sh)/current/Chromium.app  the published browser (chromium/build-release.sh)
# The window's library and the programs in the bundle are made once for all checkouts by scripts/blood.sh itself.
# The library and the programs are the quick ones: less optimised, and after a changed line made with a seventeenth of the work. INTRA_WINDOW=ships takes
# the one an update takes, for whatever measures speed. The two are never one app here.
#
# The launched app is never the cache clone itself: it is ONE stable real directory per checkout
# ($apps_cache/stable-<key>/Intra.app, $branch_app/Intra.app symlinking to it), updated in place file by file.
# LaunchServices evaluates each new bundle directory inode once, at its first launch, with a visible progress window
# that lands on the owner's screen. The same inode updated in place never re-triggers. The stable dir is seeded by
# renaming an already-launched app (its own current symlink target, else one from the pool); with none
# at hand this refuses. scripts/reap.sh returns a stable app to the pool instead of deleting its evaluated inode.
#
# Env overrides: CHROMIUM_BUILDS, INTRA_WORK_ROOT, INTRA_WINDOW.
set -eu
setopt no_bg_nice null_glob

repo=${0:A:h:h}
branch_app=$("$repo/scripts/branch-app-dir.sh")
app=$branch_app/Intra.app
REAL_HOME=$(dscl . -read /Users/$USER NFSHomeDirectory 2>/dev/null | awk '{print $NF}')
[ -n "$REAL_HOME" ] && [ -d "$REAL_HOME" ] || REAL_HOME=$HOME
dylib=Contents/Frameworks/librune_window.dylib
mkdir -p "$branch_app"
# One run at a time for this checkout's app: two at once copied into it over each other ("clonefile failed: File exists",
# INT-53). The second waits, then finds it made. The lock goes with the process.
zmodload zsh/system
: >> "$branch_app/.lock"
zsystem flock "$branch_app/.lock"
# Clean up legacy pre-dylib / per-branch bundle leftovers if present.
rm -rf "$branch_app/src" "$branch_app/.clone-stamp" "$branch_app/bundle" "$branch_app/.bundle-stamp"

if [ -n "${INTRA_WORK_ROOT:-}" ]; then
  work_root=$INTRA_WORK_ROOT
elif mount | grep -q ' on /Volumes/IntraWork '; then
  work_root=/Volumes/IntraWork
else
  work_root=$branch_app/.cache
fi
bundles_cache=$work_root/intra-bundles-v2
apps_cache=$work_root/intra-apps-v2
mkdir -p "$bundles_cache" "$apps_cache"
# The browser base is the published snapshot current points at (immutable; published by
# build-release.sh in the folder browser-builds.sh names), never the live out/Release.
chromium_builds=$(INTRA_WORK_ROOT=$work_root "$repo/scripts/browser-builds.sh")
base_app=$chromium_builds/current/Chromium.app

started=$(date +%s)
step() { echo "dev app: $1 ($(( $(date +%s) - started ))s)"; }
die() { echo "dev app: $*" >&2; exit 1; }

# Every step prints its start line with its budget before running (begin), and steps that
# can wait run under with-timeout (60 s heartbeat, named kill).
with_timeout=""
for cand in "$REAL_HOME/Development/intra/ops/bin/with-timeout" "$HOME/Development/intra/ops/bin/with-timeout"; do
  [ -x "$cand" ] && { with_timeout=$cand; break; }
done
[ -n "$with_timeout" ] || die "no with-timeout under ~/Development/intra/ops/bin; refusing steps without a budget"
window=${INTRA_WINDOW:-quick}
case $window in quick) quick=(--quick); export INTRA_PROGRAMS=quick ;; ships) quick=() ;; *) die "INTRA_WINDOW is quick or ships, not $window" ;; esac
begin() { echo "dev app: $1 (budget ${2}s; $(( $(date +%s) - started ))s so far)"; }

tmp_stage=""; tmpb=""
cleanup() {
  [ -n "$tmp_stage" ] && rm -rf "$tmp_stage"
  [ -n "$tmpb" ] && rm -rf "$tmpb"
}
trap cleanup EXIT

atomic_write() {
  local dest=$1 val=$2 t="$1.tmp.$$.$RANDOM"
  print -r -- "$val" > "$t"
  mv -f "$t" "$dest"
}

# Atomically point $app (symlink) at $target_app, moving any legacy directory out of the way.
# The stable app home for this checkout (see the header): one bundle directory inode,
# updated in place. Keyed by this checkout's branch-app path, so checkouts never share it.
stable_key=$(printf '%s' "$branch_app" | shasum -a 256 | cut -c1-12)
stable_dir="$apps_cache/stable-$stable_key"
stable_app="$stable_dir/Intra.app"

# sync_stable_app <src_app>: make the stable app (and the $app symlink to it) carry src_app's
# content, file by file, in place. Directories of the stable app are never replaced, so its
# bundle inode (its LaunchServices identity) survives every sync. A missing stable app is
# seeded by adopting this checkout's current symlink target (already launched, hence already
# evaluated) or an app from the pool; never a new clone.
sync_stable_app() {
  local src_app=$1
  local app_key=${2:-}
  mkdir -p "$stable_dir"
  CLAIM="$repo/scripts/claim.py" TRASH_DRAIN="$repo/scripts/trash-drain.py" python3 -I - "$src_app" "$stable_app" "$stable_dir" "$apps_cache" "$app" "$app_key" <<'PY'
import os, shutil, subprocess, sys, time
src, stable, stable_dir, cache, link = sys.argv[1:6]
key = sys.argv[6] if len(sys.argv) > 6 else ""
src = os.path.realpath(src)
if not os.path.isdir(os.path.join(src, "Contents")):  # synced from nothing, the stable app would lose every file
    sys.exit("dev app: %s is gone; run this again" % src)
os.makedirs(stable_dir, exist_ok=True)

def is_app(p):
    return os.path.isdir(p) and not os.path.islink(p) and bool(os.listdir(os.path.join(p, "Contents/MacOS")) if os.path.isdir(os.path.join(p, "Contents/MacOS")) else [])

# Stamp skip: the stable app already carries exactly this content-addressed app (the stamp
# is written only at the end of a completed sync, keyed by app_key), so the whole-tree walk
# and its per-file stats are skipped. The link must already point at stable for the skip.
stamp_file = os.path.join(stable_dir, ".synced-app-key")
if key and is_app(stable) and os.path.islink(link) and os.path.realpath(link) == stable:
    try:
        if open(stamp_file).read().strip() == key:
            print(f"dev app: stable app already synced for {key} (stamp); walk skipped")
            sys.exit(0)
    except OSError:
        pass

def adopt(from_app):
    """Rename from_app (a whole .app dir) to stable, keeping its inode; drop its empty wrapper. Never one that runs (claim.py)."""
    tmp = os.path.join(stable_dir, ".seed-%d" % os.getpid())
    if subprocess.run(["python3", "-I", os.environ["CLAIM"], from_app, tmp], stdout=subprocess.DEVNULL).returncode:
        return False
    try:
        os.rename(tmp, stable)
    except OSError:
        shutil.rmtree(tmp, ignore_errors=True)
        return False
    wrapper = os.path.dirname(from_app)
    try:
        if os.path.exists(os.path.join(wrapper, ".stable-pool")):
            os.unlink(os.path.join(wrapper, ".stable-pool"))
        os.rmdir(wrapper)
    except OSError:
        pass
    return True

seeded = ""
adopted_src = False
if not is_app(stable):
    if os.path.islink(link):
        target = os.path.realpath(link)
        if is_app(target) and os.path.dirname(target) != stable_dir and adopt(target):
            seeded = "adopted %s" % target
            adopted_src = target == src
    if not is_app(stable):
        # Donor: an app reap recycled from a checkout that ran it (marked .stable-pool), renamed
        # in. A cache clone is no donor: nothing launches one, so macOS has not checked it.
        pool = []
        for n in os.listdir(cache):
            w = os.path.join(cache, n); app_p = os.path.join(w, "Intra.app")
            if not os.path.exists(os.path.join(w, ".stable-pool")) or not is_app(app_p):
                continue
            pool.append((os.stat(w).st_mtime, app_p))
        # The oldest first; the next one when something runs from it, or another checkout was quicker.
        pick = next((p for _, p in sorted(pool) if adopt(p)), None)
        if pick:
            seeded = "donor %s" % os.path.dirname(pick)
    if not is_app(stable):
        sys.exit("dev app: no app folder macOS has checked is free, and a new one shows its Verifying window on the owner's screen "
                 "at its first start. Wait until scripts/reap.sh returns one, or have one lent: Intra.app is moved to %s from a "
                 "checkout that does not need it. Never a copy: that is a new one to macOS." % stable)

copied = 0
if not adopted_src:
    # Sync src's files into stable in place: changed files are replaced, directories never are.
    for root, dirs, files in os.walk(src):
        rel = os.path.relpath(root, src)
        droot = stable if rel == "." else os.path.join(stable, rel)
        os.makedirs(droot, exist_ok=True)
        for d in list(dirs):
            sp = os.path.join(root, d); dp = os.path.join(droot, d)
            if os.path.islink(sp):
                dirs.remove(d)
                if os.path.islink(dp) and os.readlink(dp) == os.readlink(sp):
                    continue
                if os.path.lexists(dp):
                    os.unlink(dp) if not os.path.isdir(dp) or os.path.islink(dp) else shutil.rmtree(dp)
                os.symlink(os.readlink(sp), dp); copied += 1
        for f in files:
            sp = os.path.join(root, f); dp = os.path.join(droot, f)
            if os.path.islink(sp):
                if os.path.islink(dp) and os.readlink(dp) == os.readlink(sp):
                    continue
                if os.path.lexists(dp):
                    os.unlink(dp)
                os.symlink(os.readlink(sp), dp); copied += 1
                continue
            sst = os.stat(sp)
            dst_st = None
            if os.path.lexists(dp) and not os.path.islink(dp):
                try:
                    dst_st = os.stat(dp)
                except OSError:
                    dst_st = None
            if dst_st and dst_st.st_size == sst.st_size and dst_st.st_mtime_ns == sst.st_mtime_ns:
                continue
            if os.path.lexists(dp):
                os.unlink(dp)
            subprocess.run(["/bin/cp", "-c", "-p", sp, dp], check=True); copied += 1
    # Extras under Contents that src no longer has go (files only; dirs stay).
    for root, dirs, files in os.walk(os.path.join(stable, "Contents")):
        rel = os.path.relpath(root, stable)
        for f in files:
            if not os.path.lexists(os.path.join(src, rel, f)):
                os.unlink(os.path.join(root, f))

# Point $app at the stable app (atomic symlink swap); a legacy real directory there is
# renamed aside and deleted in the background, as the old linker did.
if os.path.lexists(link) and not os.path.islink(link):
    trash = link + ".reap-trash-%d" % os.getpid()
    try:
        os.rename(link, trash)
        subprocess.run(["python3", "-I", os.environ["TRASH_DRAIN"], trash], stdin=subprocess.DEVNULL,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    except OSError:
        shutil.rmtree(link, ignore_errors=True)
if not (os.path.islink(link) and os.path.realpath(link) == stable):
    tmp_link = link + ".link-%d" % os.getpid()
    if os.path.lexists(tmp_link):
        os.unlink(tmp_link)
    os.symlink(stable, tmp_link)
    os.rename(tmp_link, link)
if key:
    _tmp = stamp_file + ".tmp-%d" % os.getpid()
    with open(_tmp, "w") as _f:
        _f.write(key + "\n")
    os.rename(_tmp, stamp_file)
print(f"dev app: stable app {seeded or 'existing'}, synced {copied} file(s) from {src}")
PY
}

# Prune old entries in a content-addressed cache dir (keep newest N, never prune entries
# touched in the last 30 minutes, nor one a process runs from: claim.py). The budget
# is the same scripts/reap.sh enforces for the bundles (with its
# live-process keep); this is only the mint-time half of that one budget.
prune_cache() {
  local dir=$1 keep=$2 now=$(date +%s) count=0 entry mtime
  for entry in "$dir"/[0-9a-f]*(N/om); do
    [[ -e $entry/.stable-pool ]] && continue  # reap.sh bounds these: each one spares a check
    count=$(( count + 1 ))
    (( count <= keep )) && continue
    mtime=$(stat -f '%m' "$entry" 2>/dev/null || echo "$now")
    (( now - mtime < 1800 )) && continue
    local trash="$dir/.reap-trash-${entry:t}-$$-$RANDOM"
    python3 -I "$repo/scripts/claim.py" "$entry" "$trash" >/dev/null 2>&1 && python3 -I "$repo/scripts/trash-drain.py" "$trash" >/dev/null 2>&1
  done
}

head_sha=$(git -C "$repo" rev-parse HEAD)
head_short=${head_sha[1,12]}
base_exe=$("$repo/scripts/app-exe.sh" "$base_app") || die "no published browser snapshot at $base_app (chromium/build-release.sh publishes out/Release there after a successful build)"
# The published browser is the one the installed app is made from. The background key below goes on this
# script's own clone only; on the snapshot itself it made the installed Intra open with no Dock icon and no
# window (#1996), so it is refused on every run, whoever wrote it.
[ "$(plutil -extract LSBackgroundOnly raw "$base_app/Contents/Info.plist" 2>/dev/null)" != true ] || die "the published browser at $base_app is marked LSBackgroundOnly: his app would open with no window. Remove the key there (and from chromium/dev/out/Release/Chromium.app)"

# --- the keys: what each part is made of, committed or not, by content ---
begin "keying the bundle and the window" 60
bundle_key=$("$repo/scripts/app-key.sh" bundle) && window_key=$("$repo/scripts/app-key.sh" window) || die "cannot key this checkout"

# The browser's stamp is the published snapshot's identity, never the live out/Release a relink may be rewriting.
snapshot_name=$(readlink "$chromium_builds/current" 2>/dev/null || echo current)
base_stamp=$( {
  print -r -- "${snapshot_name:t}"
  stat -f '%m %z %N' "$base_exe" \
    "$base_app/Contents/Frameworks/${base_exe##*/} Framework.framework/Versions/Current/${base_exe##*/} Framework" 2>/dev/null || true
} | shasum -a 256 | cut -c1-16)
self_key=$(cat "$repo"/scripts/{build-branch-app,build-app,agents-app}.sh "$repo"/hub/blood/agents/**/*(.) | shasum -a 256 | cut -c1-16)
app_key=$(printf '%s:%s:%s:%s:%s' "$window_key" "$window" "$bundle_key" "$base_stamp" "$self_key" | shasum -a 256 | cut -c1-16)
dylib=Contents/Frameworks/librune_window.dylib
dylib_in=Intra.app/$dylib

# This checkout's app is already the one, or another checkout made the same.
if [ -f "$branch_app/.app-stamp" ] && [ "$(cat "$branch_app/.app-stamp")" = "$app_key" ] \
   && "$repo/scripts/app-exe.sh" "$app" > /dev/null && [ -f "$app/$dylib" ] && [[ $(readlink "$app" 2>/dev/null) == "$stable_app" ]]; then
  step "up to date for ${head_short}; nothing rebuilt"
  exit 0
fi
shared_app_dir="$apps_cache/$app_key" shared_app="$apps_cache/$app_key/Intra.app"
# What is used now is not pruned (prune_cache). `touch -c`: what is gone meanwhile stays gone, or a file would lie in its place.
touch -c "$shared_app_dir"
if [ ! -x "$shared_app/Contents/Resources/intra/hub" ]; then
  cached_bundle="$bundles_cache/$bundle_key-$window"
  tmp_stage=$(mktemp -d "$apps_cache/.tmp-${app_key}.XXXXXX") library="$tmp_stage/window.dylib"
  # The bundle and the window have nothing in common: they are made at once. The window can wait minutes for its turn, and the
  # others prune the cache meanwhile: this app is made from a copy of its own (a clone, so it takes no room).
  touch -c "$cached_bundle"
  # All of an app but its window's library: an app that has the same needs only the new library, not 7 s of putting one together.
  rest="rest-$(printf '%s:%s:%s:%s' "$window" "$bundle_key" "$base_stamp" "$self_key" | shasum -a 256 | cut -c1-16)"
  like=("$apps_cache"/[0-9a-f]*/"$rest"(Nom))
  if (( $#like )) && cp -cRp "${like[1]:h}/Intra.app" "$tmp_stage/like.app" 2>/dev/null && [ -x "$tmp_stage/like.app/Contents/Resources/intra/hub" ]; then
    begin "the window ($window_key, $window): reused or built, into an app that has the rest" 600
    "$with_timeout" --step "dev app: window" --next "the window's build is stuck: read its output above" 600 "$repo/scripts/blood.sh" build "$repo/ui" "$library" $quick || die "the window's build failed (above)"
    mkdir "$tmp_stage/app" && mv "$tmp_stage/like.app" "$tmp_stage/app/Intra.app"
    cp -c "$library" "$tmp_stage/app/$dylib_in" && python3 -I "$repo/scripts/lib/linked.py" "$tmp_stage/app/$dylib_in" &&
      codesign --force --sign - "$tmp_stage/app/$dylib_in" 2>/dev/null || die "the window does not go into the app (above)"
  else
  rm -rf "$tmp_stage/like.app"
  begin "the bundle ($bundle_key) and the window ($window_key, $window): reused or built" 600
  bundle="$tmp_stage/bundle"
  ( { cp -cRp "$cached_bundle" "$bundle" 2>/dev/null && [ -x "$bundle/hub" ]; } || {
      rm -rf "$bundle"
      "$with_timeout" --step "dev app: bundle" --next "the bundle build is stuck: read its output above" 600 "$repo/scripts/build-intra-bundle.sh" "$bundle" || exit 1
      cp -cRp "$bundle" "$tmp_stage/shared" && perl -e 'rename($ARGV[0], $ARGV[1]) or exit 1' "$tmp_stage/shared" "$cached_bundle" 2>/dev/null || [ -x "$cached_bundle/hub" ] ||
        print -u2 "dev app: the bundle is not shared: something else lies at $cached_bundle"
    } ) & made_bundle=$!
  "$with_timeout" --step "dev app: window" --next "the window's build is stuck: read its output above" 600 "$repo/scripts/blood.sh" build "$repo/ui" "$library" $quick & made_lib=$!
  wait $made_bundle || die "the bundle build failed (above)"
  wait $made_lib || die "the window's build failed (above)"
  begin "assembling the app" 120
  "$repo/scripts/build-app.sh" "$base_app" "$bundle" "$tmp_stage/app/Intra.app" "$library" || die "assembling the app failed (above)"
  # A test copy starts as a background app from its first instant, with no Dock icon. LSBackgroundOnly, not
  # LSUIElement: Chromium reads that one to tell its helpers from the browser, and crashes at startup. The linker's
  # signature does not cover this file.
  plutil -replace LSBackgroundOnly -bool true "$tmp_stage/app/Intra.app/Contents/Info.plist"
  # The Mac picks the highest build among apps of one name to open a link: never a test copy.
  plutil -replace CFBundleVersion -string 0 "$tmp_stage/app/Intra.app/Contents/Info.plist"
  [ "$(plutil -extract LSBackgroundOnly raw "$tmp_stage/app/Intra.app/Contents/Info.plist")" = true ] || die "the test app is not marked as a background app"
  fi
  : > "$tmp_stage/app/$rest"
  perl -e 'rename($ARGV[0], $ARGV[1]) or exit 1' "$tmp_stage/app" "$shared_app_dir" 2>/dev/null || "$repo/scripts/app-exe.sh" "$shared_app" > /dev/null || die "cannot publish the app to $shared_app_dir"
  prune_cache "$bundles_cache" 4
  prune_cache "$apps_cache" 4
fi
sync_stable_app "$shared_app" "$app_key"
atomic_write "$branch_app/.app-stamp" "$app_key"
step "ready: $app -> $stable_app (engine $head_sha)"
