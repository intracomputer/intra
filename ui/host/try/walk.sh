#!/bin/zsh
# walk.sh <out dir>: runs the app at $APP in the background (never activated) with a throwaway
# HOME/profile/intra-root, RUNE_SPIKE_WALK driving in-process input (never OS-level), and
# pictures by window id when walk.txt says "shot <name>". With REAL_HUB=1 the app's bundled
# hub serves on a random port under the throwaway root. Kills only the PIDs it spawned
# (chromium, and the hub that chromium started whose argv names this walk's root). Exits 0
# only on "walk done".
# Invisible (ops/footer.md): every window of the spawned PID must be alpha 0 on screen or
# off every display for its whole life. window-invisible.py checks CGWindowList right after
# spawn and on every poll, before any capture; a window on screen with alpha>0 kills the
# captured PID and fails the walk. (Today's Chromium clamps --window-position on screen and
# restores alpha 1, so until its --intra-background clamp lands this fails closed.)
# Adapted from work/rune-spike/scripts/walk.sh.
# Env: APP, ENGINE_DIR (this checkout), SHOT_BIN
# (default ops/ops/bin/shot.sh), REAL_HUB, NO_SIGN.
# Drive mode (chromium.sh): DRIVE=<script> runs the app with the driver's library injected (DRIVE_LIB),
# opens DRIVE_URLS, and runs `$DRIVE <out dir> <pid>` beside it; the walk's result is that
# script's exit code. Timeouts and the process-group kill belong to the caller's supervisor
# (scripts/dev-launch.py wait); this script only ends its own app and hub on exit.
# ./dev replaces HOME with a throwaway profile, so anchors on the real home directory
# (bg.sh, chromium and shot defaults, kills.log), never on $HOME.
REAL_HOME=$(dscl . -read /Users/$USER NFSHomeDirectory 2>/dev/null | awk '{print $NF}')
[ -n "$REAL_HOME" ] && [ -d "$REAL_HOME" ] || REAL_HOME=$HOME
KILLS_LOG=$REAL_HOME/Development/intra/ops/kills.log
[ -z "${INTRA_BG-}" ] && exec "${0:A:h:h:h:h}/scripts/bg.sh" "$0" "$@"
set -eu
WALK_OUT=${1:?usage: walk.sh <out dir>}
mkdir -p "${WALK_OUT:h}"
R=$(cd "$WALK_OUT" 2>/dev/null && pwd || echo "${WALK_OUT:A}")
APP=${APP:?walk.sh: APP names the app to start}
ENGINE_DIR=${ENGINE_DIR:-${0:A:h:h:h:h}}
SHOT_BIN=${SHOT_BIN:-$REAL_HOME/Development/intra/ops/ops/bin/shot.sh}
[ -d "$APP/Contents" ] || { echo "walk: no app at $APP" >&2; exit 2; }
# Quiet is the only mode: the flags (mock keychain, no first run, no prompts, no crash
# reporter, muted) come from the one launcher every run goes through, ./dev's dev-launch.py.
[ -n "${INTRA_QUIET_CHROMIUM_FLAGS-}" ] || { echo "walk: run it through ./dev qa: INTRA_QUIET_CHROMIUM_FLAGS is unset, so this launch would not be quiet" >&2; exit 2; }
REAL_HUB=1
if [ "${DRIVE_REUSE:-0}" = 1 ] && [ -d $R ]; then
  mkdir -p $R/home/Desktop
else
  rm -rf $R; mkdir -p $R/home/Desktop
fi
# A flow that imports a synthetic huge profile (import-freeze) puts it in place before the app
# launches, the way a person's real profile already exists on first run: Browser's import list
# answers with it from its first read, instead of a cached empty list from before seeding.
if [ "${DRIVE_SEED_HUGE_ASIDE:-}" = 1 ]; then
  python3 -I "$ENGINE_DIR/ui/host/try/fixtures/huge-profile.py" "$R/home/Library/Application Support" \
    --source aside --history 50000 --bookmarks 5000 --folders 60 >/dev/null || {
    echo "walk: seeding the synthetic huge Aside profile failed" >&2; exit 2; }
fi
# DRIVE_NEW=1: as on a Mac that never had Intra. Its root has nothing; other browsers and two projects are there.
if [ -n "${DRIVE_NEW-}" ] && [ ! -d "$R/home/Library/Application Support/Google" ]; then
  support="$R/home/Library/Application Support"
  mkdir -p "$support/Google/Chrome/Default" "$support/Aside/User Data/Default/Extensions/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/2.0" \
    "$support/Arc/User Data/Default/Network" "$support/Arc/User Data/Default/Extensions/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/1.0"
  python3 -I "$ENGINE_DIR/ui/host/try/fixtures/import-profiles.py" "$support" || { echo "walk: making the other browsers' profiles failed" >&2; exit 2; }
  for one in atlas harbour; do git init -q "$R/home/Development/$one"; done
fi
# DRIVE_PROFILE=<dir> (a drive only): the browser profile lives there and outlives the run, so a
# second run on it is the same person's restart (the cws-extension flow's persistence check).
# $R/prof is a link to it; the cleanup's rm takes the link, never the kept profile.
if [ -n "${DRIVE-}" ] && [ -n "${DRIVE_PROFILE-}" ] && [ ! -e $R/prof ]; then
  mkdir -p "$DRIVE_PROFILE" && ln -s "${DRIVE_PROFILE:A}" $R/prof
fi
# A drive is a throwaway root with no saved choices: seed the hub's
# shell.json (<root>/shell.json, hub/storage/shell.go) before the hub starts.
# A reused root keeps the choices of its last window.
if [ -n "${DRIVE-}" ]; then
  mkdir -p $R/root
  if [ -z "${DRIVE_NEW-}" ] && [ ! -f $R/root/shell.json ]; then
    printf '{"sidebarWidth":206,"sidebarCollapsed":false,"rightPanelWidth":340}\n' > $R/root/.shell.json.tmp
    mv $R/root/.shell.json.tmp $R/root/shell.json
  fi
fi
[ -n "${NO_SIGN-}" ] || codesign --force --deep --sign - $APP >/dev/null 2>&1; [ -n "${NO_SIGN-}" ] || xattr -cr $APP
# NO_SIGN (a drive): the app was signed and verified where it was assembled (build-branch-app.sh,
# the ship), so a second deep verify here only re-hashed the framework on every launch.
[ -n "${NO_SIGN-}" ] || codesign --verify --deep $APP || { echo "walk: $APP does not verify after ad-hoc sign; refusing" >&2; exit 2; }
PAGE='data:text/html,<title>page:0:</title><body style="margin:0;font:16px system-ui;height:3000px;background:linear-gradient(%23fde,%23def)"><div style="position:absolute;left:0;top:0;width:100%25;height:3000px;background:repeating-linear-gradient(90deg,%23000 0 2px,transparent 2px 40px);opacity:.15"></div><input id=i style="position:absolute;left:20px;top:20px;width:400px;height:300px;font-size:28px" oninput="document.title=%27page:%27%2Bc%2B%27:%27%2Bi.value"><script>var c=0;onclick=function(){c%2B%2B;document.title=%27page:%27%2Bc%2B%27:%27%2Bi.value};onscroll=function(){document.title=%27page:%27%2Bc%2B%27:%27%2Bi.value%2B%27:y%27%2BscrollY}</script>'
URLS=("$PAGE" https://example.com/ https://example.org/)
LAUNCH_ENV=(RUNE_SPIKE_WALK=$R)
if [ -n "${DRIVE-}" ]; then
  URLS=(${=DRIVE_URLS})
  LAUNCH_ENV=(DRIVE_DIR=$R DYLD_INSERT_LIBRARIES=$DRIVE_LIB ${=DRIVE_ENV-})
  : > $R/in; : > $R/out
fi
# DRIVE_ASKS=1 (prompts.py): pages may ask here. Every other walk has each question refused before it shows.
quiet=(${=INTRA_QUIET_CHROMIUM_FLAGS})
[ -z "${DRIVE_ASKS-}" ] || INTRA_QUIET_CHROMIUM_FLAGS="${(j: :)${(@)quiet:#--(deny-permission-prompts|disable-notifications)}}"
# Chromium keeps its crash folder in the person's own ~/Library whatever --user-data-dir says: this names one of the run's own.
export BREAKPAD_DUMP_LOCATION=$R/prof/Crashpad
# An import asks this made-up keychain for the other browser's key, never the Mac's own: that one asks on the screen.
# macOS's own folders (Applications, Downloads) don't follow HOME, only this one: without it a web app lands in the person's own.
env HOME=$R/home CFFIXED_USER_HOME=$R/home INTRA_AGENTS_MOCK=1 INTRA_IMPORT_KEYCHAIN=$R/home/Library/Keychains/made-up.keychain-db $LAUNCH_ENV "$("$ENGINE_DIR/scripts/app-exe.sh" "$APP")" --intra-background \
  ${=DRIVE_FLAGS-} \
  --user-data-dir=$R/prof ${=INTRA_QUIET_CHROMIUM_FLAGS} --intra-root=$R/root \
  --window-size=1440,900 --window-position=40,60 $URLS > $R/browser.log 2>&1 &
P=$!; echo $P > $R/pid; echo "$(date +%H:%M:%S) spawned chromium pid $P (rune walk $R)" >> $KILLS_LOG
DRIVER=""
CLEANED=""
cleanup() {
  setopt localoptions noerrexit  # a kill of something already gone must not end the cleanup
  [ -n "$CLEANED" ] && return; CLEANED=1
  [ -n "$DRIVER" ] && kill $DRIVER 2>/dev/null
  [ -n "${WATCHER-}" ] && kill $WATCHER 2>/dev/null
  # Chromium's helpers (renderers, GPU, network) are its children; taken before it goes, as a
  # renderer can outlive a killed browser (reparented to launchd, so no longer found by parent).
  helpers=($(pgrep -P $P 2>/dev/null || true))
  if kill -0 $P 2>/dev/null; then
    kill $P; for i in {1..20}; do kill -0 $P 2>/dev/null || break; sleep 0.1; done
    kill -KILL $P 2>/dev/null
    echo "$(date +%H:%M:%S) killed $P (own chromium, rune walk $R)" >> $KILLS_LOG
  fi
  live=(); for h in $helpers; do [[ "$(ps -o command= -p $h 2>/dev/null)" == *"$APP"* ]] && live+=($h); done
  if (( ${#live} )); then
    kill -KILL $live 2>/dev/null
    echo "$(date +%H:%M:%S) killed helpers ${live} of own chromium $P (rune walk $R)" >> $KILLS_LOG
  fi
  KILLS_LOG=$KILLS_LOG "$ENGINE_DIR/ui/host/try/end-hubs.sh" $R/root
}
trap 'cleanup' EXIT
trap 'cleanup; exit 130' INT TERM HUP
GUARD="${0:A:h}/window-invisible.py"
VISIBLE=""
# One watcher for the app's whole life (window-invisible.py --watch): a poll here is a file test,
# not a Python start (5 a second per instance was most of a drive's checker CPU). The first check
# runs before the watcher starts, so a window visible at launch still fails at once.
WATCH_FLAG=$R/visible; rm -f $WATCH_FLAG
check_invisible() {
  local out=""
  if [ -z "${WATCHER-}" ]; then
    out=$(python3 -I "$GUARD" $P 2>&1) || : > $WATCH_FLAG
    [ -e $WATCH_FLAG ] || { python3 -I "$GUARD" $P --watch 0.25 $WATCH_FLAG >/dev/null 2>&1 & WATCHER=$!; }
  elif [ -e $WATCH_FLAG ]; then
    out=$(cat $WATCH_FLAG)
  elif ! kill -0 $WATCHER 2>/dev/null && kill -0 $P 2>/dev/null; then
    python3 -I "$GUARD" $P --watch 0.25 $WATCH_FLAG >/dev/null 2>&1 & WATCHER=$!  # it died: a new one
  fi
  if [ -e $WATCH_FLAG ]; then
    echo "walk: window of pid $P on screen with alpha>0 ($out); killing captured pid and failing" >&2
    kill -KILL $P 2>/dev/null && echo "$(date +%H:%M:%S) killed $P (visible window, rune walk $R)" >> $KILLS_LOG
    VISIBLE=1
    return 1
  fi
}
check_invisible || true
shot=0
if [ -n "${DRIVE-}" ]; then
  # The driver is up once the app has a Rune view and the host's lookups resolve; how long
  # that took is the app's time to its window.
  zmodload zsh/datetime; t0=$EPOCHREALTIME
  boot_cap=${WALK_BOOT_TIMEOUT:-60}
  up=""
  while kill -0 $P 2>/dev/null; do
    sleep 0.1
    check_invisible || break
    grep -q '^drive: host lookups resolved' $R/browser.log 2>/dev/null && { up=1; break; }
    if (( EPOCHREALTIME - t0 >= boot_cap )); then
      echo "walk: app did not resolve host lookups within ${boot_cap}s; killing pid $P; last log lines:" >&2
      tail -10 $R/browser.log >&2
      break
    fi
  done
  if [ -z "$up" ]; then
    [ -n "$VISIBLE" ] || { echo "walk: the app ended before the driver answered; last log lines:" >&2; tail -5 $R/browser.log >&2; }
    drive_rc=3
  else
    # Slow-Mac simulation without CPU burners: demote the booted app process (the House JS
    # runtime and UI run here) to background QoS. Done after boot so the hub/provider startup
    # is not starved by external build lanes. DEV_REAL_LOAD=0 or empty leaves normal QoS.
    if [ -n "${DRIVE_BACKGROUND_QOS:-}" ] && [ "${DRIVE_BACKGROUND_QOS}" != 0 ]; then
      if command -v taskpolicy >/dev/null 2>&1; then taskpolicy -c background -p $P >/dev/null 2>&1 || true
      elif command -v renice >/dev/null 2>&1; then renice 19 -p $P >/dev/null 2>&1 || true
      fi
    fi
    printf '%.1f\n' $((EPOCHREALTIME - t0)) > $R/time-to-window
    "$DRIVE" $R $P & DRIVER=$!
    drive_rc=""
    while :; do
      sleep 0.2
      check_invisible || { drive_rc=1; break; }
      kill -0 $DRIVER 2>/dev/null || { drive_rc=0; wait $DRIVER || drive_rc=$?; DRIVER=""; break; }
      kill -0 $P 2>/dev/null || {
        # A flow may end the browser itself (journey-profile-restart's ⌘Q clean
        # quit and SIGKILL crash): give the drive a bounded chance to finish so
        # its report and exit code decide, instead of racing its last steps.
        echo "walk: browser exited during the drive; waiting up to ${WALK_EXIT_GRACE:-15}s for the drive to finish" >&2
        waited=0
        while kill -0 $DRIVER 2>/dev/null && (( waited < ${WALK_EXIT_GRACE:-15} * 5 )); do sleep 0.2; waited=$((waited+1)); done
        if kill -0 $DRIVER 2>/dev/null; then
          echo "walk: drive still running after the browser exited; failing" >&2; drive_rc=1
        else
          drive_rc=0; wait $DRIVER || drive_rc=$?
        fi
        DRIVER=""; break; }
    done
  fi
  cleanup
  # The hub took the app's own window for another program, or nobody attached to it (2026-12-24: his Intra ended every 60 s).
  # The walk itself asks the hub from Python, and on a signed app is rightly a stranger: that is not the window.
  if grep -E 'the window was taken for|no shell attached' $R/root/hub.log 2>/dev/null | grep -vE 'the window was taken for [^ ]*/Python\.app/Contents/MacOS/Python ' >&2; then
    echo "walk: the hub did not know the window" >&2; drive_rc=1
  fi
  # A fault in the interface, which the window mends by itself: nobody saw it, and it is a bug all the same (host.m).
  if [ "${TRY:-}" != fault.py ] && grep 'interface stopped' $R/root/hub.log 2>/dev/null >&2; then
    echo "walk: the window's interface stopped at a fault" >&2; drive_rc=1
  fi
  if [ "${DRIVE_KEEP:-0}" = 1 ]; then
    :
  else
    rm -rf $R/prof $R/home $R/root/plugins
  fi
  [ -z "$VISIBLE" ] || { echo "walk: FAILED invisible check; killed captured pid $P" >&2; exit 1; }
  exit $drive_rc
fi
for i in $(seq 1 900); do
  sleep 0.1
  [ -z "$VISIBLE" ] || break
  check_invisible || break
  [ -f $R/walk.txt ] || continue
  for name in ${(f)"$(grep -o 'shot [0-9a-z-]*' $R/walk.txt | sed -n "$((shot+1)),\$p" | cut -c6-)"}; do ${SHOT_BIN} $P $R/$name.png >/dev/null 2>&1 || true; done
  shot=$(grep -c 'shot [0-9a-z-]' $R/walk.txt || true)
  grep -q 'walk done' $R/walk.txt && break
  kill -0 $P 2>/dev/null || { echo "walk: browser exited early" >&2; break; }
done
[ -z "$VISIBLE" ] && ${SHOT_BIN} $P $R/99-end.png >/dev/null 2>&1 || true
cleanup
sleep 1; rm -rf $R/prof $R/home $R/root/plugins
[ -z "$VISIBLE" ] || { echo "walk: FAILED invisible check (window on screen with alpha>0); killed captured pid $P" >&2; exit 1; }
if grep -q 'walk done' $R/walk.txt 2>/dev/null; then echo "walk done: $R/walk.txt ($(ls $R/*.png 2>/dev/null | wc -l | tr -d ' ') pictures)"; exit 0; fi
echo "walk: no 'walk done' in $R/walk.txt" >&2; exit 1
