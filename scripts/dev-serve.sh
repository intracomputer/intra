#!/bin/zsh
# dev-serve.sh [--app APP] [--root DIR] [--seed-from ROOT] [--check] [-- CMD...]: `./dev serve`'s body. Starts
# an isolated hub (Intra's engine: it runs Code's engine and every plug-in program on demand) from
# APP's bundle on a free port, under a throwaway root and HOME (scripts/test-engine.sh: mock
# providers only, refuses the owner's homes), and tears it down by the PIDs it started when this
# script exits. Nothing is detached and nothing outlives it.
#
#   --app APP         whose Resources/intra serves (default: this checkout's branch app, which
#                     ./dev serve rebuilds first; there is no fallback)
#   --root DIR        keep the hub's root at DIR instead of the throwaway one (to reuse
#                     it across runs); the rest of the run's temp still goes on exit
#   --seed-from ROOT  copies ROOT (a hub root, e.g. a drive's <out>/run/root) into the throwaway
#                     root first, so the engine starts on seeded data. A copy, never a link;
#                     the owner's homes are refused.
#   --check           proves the hub answers (scripts/hub-probe.py), then stops: no window, ~2 s.
#   -- CMD...         runs CMD with INTRA_HUB_URL, INTRA_HUB_TOKEN, INTRA_ROOT and INTRA_BIN
#                     (the intra CLI path served, since `intra` is not on PATH in a dev tree)
#                     set, then stops; exits with CMD's code.
# Without --check or a CMD it serves until stopped (Ctrl-C) or ./dev serve's timeout.
set -u
setopt no_bg_nice
zmodload zsh/datetime
ENGINE=${0:A:h:h}
T0=$EPOCHREALTIME
took() { printf '%.1f' $((EPOCHREALTIME - T0)); }
die() { print -u2 "serve: $*"; exit 1; }

APP="" SEED="" ROOT_ARG="" CHECK=0 CMD=()
while (( $# )); do
  case $1 in
    --app) shift; APP=${1:-} ;;
    --app=*) APP=${1#--app=} ;;
    --root) shift; ROOT_ARG=${1:-} ;;
    --root=*) ROOT_ARG=${1#--root=} ;;
    --seed-from) shift; SEED=${1:-} ;;
    --seed-from=*) SEED=${1#--seed-from=} ;;
    --check) CHECK=1 ;;
    --) shift; CMD=("$@"); break ;;
    *) die "unknown argument $1 (usage: ./dev serve [--app APP] [--root DIR] [--seed-from ROOT] [--check] [-- CMD...])" ;;
  esac
  shift
done

REAL_HOME=$(dscl . -read /Users/$USER NFSHomeDirectory 2>/dev/null | awk '{print $NF}')
[ -n "$REAL_HOME" ] && [ -d "$REAL_HOME" ] || REAL_HOME=$HOME
if [ -z "$APP" ]; then
  APP=$($ENGINE/scripts/branch-app-dir.sh)/Intra.app
  [ -d $APP/Contents ] || die "step bundle: no app for this checkout at $APP (run through ./dev serve, which builds it)"
fi
BUNDLE=${APP:A}/Contents/Resources/intra
[ -x $BUNDLE/hub ] || die "step bundle: no hub in $BUNDLE"

TMP=$(mktemp -d ${TMPDIR:-/tmp}/dev-serve.XXXXXX) || die "step tmp: mktemp failed"
ROOT=${ROOT_ARG:-$TMP/root} BASE=$TMP/base LOG=$TMP/hub.log
if [ -n "$ROOT_ARG" ]; then
  # A kept root is still a throwaway: the owner's homes are refused by path (the same
  # refusal test-engine makes for its base and the seed below), resolved when it exists.
  case $ROOT_ARG in
    "~"|"~/"*) ROOT_ARG=$REAL_HOME${ROOT_ARG#\~} ;;
  esac
  root_real=$ROOT_ARG
  [ -d "$ROOT_ARG" ] && root_real=$(cd "$ROOT_ARG" && pwd -P)
  for his in .intra .intra-staging .t3; do
    case $root_real in
      $REAL_HOME/$his|$REAL_HOME/$his/*) die "step root: refused, $ROOT_ARG is under the owner's ~/$his" ;;
    esac
  done
fi
HUB=""
reap() {  # the hub, then every process below it (plug-in programs run in groups of their own)
  setopt localoptions noerrexit
  [ -n "$HUB" ] || return 0
  local all=($HUB) frontier=($HUB) next k
  while (( ${#frontier} )); do
    next=(); for k in $frontier; do next+=($(pgrep -P $k 2>/dev/null)); done
    all+=($next); frontier=($next)
  done
  kill -TERM $all 2>/dev/null
  for k in {1..30}; do kill -0 $HUB 2>/dev/null || break; sleep 0.1; done
  kill -KILL $all 2>/dev/null
  HUB=""
}
cleanup() { reap; [ -n "${DEV_SERVE_KEEP:-}" ] && print "serve: kept $TMP" || rm -rf $TMP; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

if [ -n "$SEED" ]; then
  [ -d $SEED ] || die "step seed: no folder $SEED"
  seed=${SEED:A}
  for his in .intra .t3; do
    [[ $seed == $REAL_HOME/$his || $seed == $REAL_HOME/$his/* ]] && die "step seed: refused, $SEED is under the owner's ~/$his (seed from a copy, e.g. a drive's run/root)"
  done
  mkdir -p $ROOT && cp -R $seed/. $ROOT/ || die "step seed: copy of $SEED failed"
  rm -f $ROOT/hub $ROOT/hub.lock $ROOT/hub.launched
fi
mkdir -p $ROOT
# Somebody uses this one already: a window over it opens on the app, not on the welcome.
[ -f $ROOT/shell.json ] || print '{"sidebarWidth":264,"sidebarCollapsed":false,"rightPanelWidth":340}' > $ROOT/shell.json

$ENGINE/scripts/test-engine.sh $BASE \
  $BUNDLE/hub --root $ROOT --seed $BUNDLE --listen 127.0.0.1:0 > $LOG 2>&1 &
HUB=$!
for i in {1..150}; do
  grep -q '^hub: listening on' $LOG 2>/dev/null && break
  kill -0 $HUB 2>/dev/null || { cat $LOG >&2; HUB=""; die "step hub: exited before listening ($(took)s)"; }
  sleep 0.1
done
grep -q '^hub: listening on' $LOG || { tail -5 $LOG >&2; die "step hub: not listening after 15 s"; }
[ -s $ROOT/hub ] || die "step hub: no address file in $ROOT"
URL=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["url"])' $ROOT/hub)
print "serve: hub $URL (pid $HUB, ready in $(took)s) root $ROOT token-file $ROOT/hub log $LOG"
print "serve: intra CLI $BUNDLE/intra (INTRA_BIN under -- CMD, with INTRA_HUB_URL/INTRA_HUB_TOKEN/INTRA_ROOT set)"

if (( CHECK )); then
  out=$(python3 -I $ENGINE/scripts/hub-probe.py $ROOT/hub threads.list theme.get browser.history) || die "step routes: $out"
  print "serve: routes answer (${out//$'\n'/, }) in $(took)s"
  exit 0
fi
if (( ${#CMD} )); then
  TOKEN=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["token"])' $ROOT/hub)
  # The bundle leads PATH for CMD, so `intra` (not on PATH in a dev tree) resolves to the served CLI.
  INTRA_BIN=$BUNDLE/intra INTRA_HUB_URL=$URL INTRA_HUB_TOKEN=$TOKEN INTRA_ROOT=$ROOT PATH="$BUNDLE:$PATH" "${CMD[@]}"
  exit $?
fi
print "serve: serving until Ctrl-C or ./dev serve's timeout (DEV_SERVE_TIMEOUT)"
wait $HUB
