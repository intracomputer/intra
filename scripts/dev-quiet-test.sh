#!/bin/zsh
# dev-quiet-test.sh: proves the quiet guard every ./dev launch runs under
# (scripts/dev-launch.py, Quiet) fails on a real breach and passes a quiet run. Nothing here
# can be seen: the window is 1x1 px at alpha 0.02 from an accessory process (no Dock icon,
# never activated); focus is faked through the guard's one test door, because a real
# activation would take his focus. The cases run at once: ~4 s.
set -u
L=${0:A:h}/dev-launch.py
T=$(mktemp -d "${TMPDIR:-/tmp}/dev-quiet-test.XXXXXX")
trap 'rm -rf $T' EXIT
fails=0
# No case may leave the note that stops this checkout's runs.
export DEV_QUIET_TEST_NOTE=$T/note
expect() {  # expect <name> <want rc> <want text|-> -- cmd...   (runs in the background; see the end)
  local name=$1 want=$2 text=$3; shift 4
  {
    local out rc
    out=$(python3 -I $L wait 20 - -- "$@" 2>&1); rc=$?
    if [[ $rc != $want || ( $text != - && $out != *$text* ) ]]; then
      print "FAIL $name: rc=$rc (want $want), want text '$text'; got:\n$out"
    else
      print "PASS $name (rc=$rc)"
    fi
  } > $T/r.$name &
}
cat > $T/win.js <<'JS'
ObjC.import('Cocoa');
$.NSApplication.sharedApplication.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
var w = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer($.NSMakeRect(0, 0, 1, 1), 0, 2, false);
w.setAlphaValue(0.02); w.setIgnoresMouseEvents(true); w.orderFrontRegardless;
$.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(8));
JS
DEV_QUIET_REPORT=1 expect quiet-run 0 "0 breach" -- sleep 0.6
# Our dev/test binaries must never check in with LaunchServices as Foreground apps: a stale
# record of one hung Intra's launch. The LS answer is faked through the guard's test door.
printf 'sleep Foreground\n' > $T/ls-foreground
printf 'sleep BackgroundOnly\n' > $T/ls-background
DEV_QUIET_TEST_LS_FILE=$T/ls-foreground expect ls-foreground 86 "registered in LaunchServices as a Foreground app" -- sleep 0.6
DEV_QUIET_TEST_LS_FILE=$T/ls-background expect ls-background 0 - -- sleep 0.6
# An app that quit stays listed for days, under a number that is another process's by then. One that checked in after this process
# began is this process, and so is one that does not say when.
print -r -- '#!/bin/sh
# app <list> <gone|now|unsaid> <seconds>: says of itself what `lsappinfo list` says of an app, then lives on.
case $2 in gone) at="2026/12/20 10:00:00";; now) at=$(date "+%Y/%m/%d %H:%M:%S");; esac
printf " 1) \"x\" ASN:0x0-0x1:\\n    pid = %s token=[] type=\"Foreground\" flavor=3\\n${at:+    checkin time = $at ( ago )\\n}" $$ > "$1.new"
mv "$1.new" "$1"
exec sleep "$3"' > $T/app; chmod +x $T/app
DEV_QUIET_TEST_APPS_FILE=$T/apps-gone expect app-gone 0 - -- $T/app $T/apps-gone gone 3
DEV_QUIET_TEST_APPS_FILE=$T/apps-now expect app-now 86 "is a Foreground app" -- $T/app $T/apps-now now 18
DEV_QUIET_TEST_APPS_FILE=$T/apps-unsaid expect app-unsaid 86 "is a Foreground app" -- $T/app $T/apps-unsaid unsaid 18
expect window 86 " 1x1, layer " -- osascript -l JavaScript $T/win.js
expect keychain 86 "keychain CLI" -- security find-generic-password -s intra-dev-quiet-test
expect keychain-refused 86 "keychain CLI" -- sh -c 'security list-keychains >/dev/null 2>&1 && echo LEAKED; exit 0'
# macOS's own log says when it asks the person something: that run ends, and no other starts while its note is there.
QUESTION='2026-12-24 02:22:01.386 Df syspolicyd[1:2] [com.apple.syspolicy.exec:default] Prompt shown (6, 0), waiting for response'
DEV_QUIET_TEST_NOTE=$T/note-asks DEV_QUIET_TEST_ASKS="sleep 0.3; echo '$QUESTION'; sleep 9" expect asks 86 "macOS asked the person something" -- sleep 8
# The person's own Intra that asks for itself is no run's doing. What a program it started asks is.
own() { print -r -- "echo '2026-12-26 02:25:32.010 Df tccd[685:a] [com.apple.TCC:access] AUTHREQ_PROMPTING: msgID=$1.8, service=kTCCServiceBluetoothAlways, subject=Sub:{computer.intra.app}Resp:{TCCDProcess: identifier=computer.intra.app, pid=85166, auid=501, euid=501, binary_path=/Applications/Intra.app/Contents/MacOS/Intra}'; sleep 9" }
DEV_QUIET_TEST_NOTE=$T/note-own DEV_QUIET_TEST_ASKS=$(own 85166) expect asks-own 0 - -- sleep 0.6
DEV_QUIET_TEST_NOTE=$T/note-under DEV_QUIET_TEST_ASKS=$(own 91234) expect asks-under-own 86 "macOS asked the person something" -- sleep 8
# What follows the log can end, as it does with a run that is stopped: the log is asked for the time that was missed, and only a question leaves a note.
DEV_QUIET_TEST_NOTE=$T/note-ended DEV_QUIET_TEST_ASKS="sleep 0.2" DEV_QUIET_TEST_MISSED=true expect asks-ended 0 - -- sleep 0.8
DEV_QUIET_TEST_NOTE=$T/note-missed DEV_QUIET_TEST_ASKS="sleep 0.2" DEV_QUIET_TEST_MISSED="echo '$QUESTION'" expect asks-missed 86 "macOS asked the person something" -- sleep 0.8
DEV_QUIET_TEST_NOTE=$T/note-unread DEV_QUIET_TEST_ASKS="sleep 0.2" DEV_QUIET_TEST_MISSED=false expect asks-unread 86 "macOS's log can't be read" -- sleep 0.8
DEV_QUIET_TEST_NOTE=$T/note-stopped DEV_QUIET_TEST_ASKS="sleep 0.2" DEV_QUIET_TEST_MISSED=true expect asks-stopped 143 "signal 15" -- sh -c 'sleep 0.5; kill -TERM $PPID; sleep 8'
DEV_QUIET_TEST_NOTE=$T/note-stopped-asked DEV_QUIET_TEST_ASKS="sleep 0.2" DEV_QUIET_TEST_MISSED="echo '$QUESTION'" expect asks-stopped-asked 143 "macOS asked the person something" -- sh -c 'sleep 0.5; kill -TERM $PPID; sleep 8'
DEV_QUIET_TEST_NOTE=$T/note-query DEV_QUIET_TEST_ASKS="echo 'Filtering the log data using \"Prompt shown\"'; sleep 9" expect asks-query 0 - -- sleep 0.6
# A dialog that comes once the run goes on ends it too, whosever it is. The note says so when it was the "Verifying…" progress, which asks nothing.
says() { print -r -- "sleep 2; echo CoreServicesUIAgent > $T/$1; echo '2026-12-25 03:00:27.304 Df CoreServicesUIAgent[675:9] -[CSUICodeEvaluationController $2:]: info: <private>'; echo '2026-12-25 03:00:27.360 Df CoreServicesUIAgent[675:9] -[CSUICodeEvaluationController $3:]: info'; sleep 9" }
DEV_QUIET_TEST_NOTE=$T/note-verifying DEV_QUIET_TEST_DIALOG_FILE=$T/up1 DEV_QUIET_TEST_ASKS=$(says up1 startProgressForInfo closeProgressForInfo) \
  expect dialog-verifying 86 'progress for an app new to it, up 03:00:27.304 to 03:00:27.360, and no question' -- sleep 8
DEV_QUIET_TEST_NOTE=$T/note-dialog DEV_QUIET_TEST_DIALOG_FILE=$T/up2 DEV_QUIET_TEST_ASKS=$(says up2 other another) \
  expect dialog 86 "window 7 (it cannot say whose); killing" -- sleep 8
DEV_QUIET_TEST_NOTE=$T/note-both DEV_QUIET_TEST_DIALOG_FILE=$T/up3 DEV_QUIET_TEST_ASKS="sleep 2; echo CoreServicesUIAgent > $T/up3; echo '2026-12-25 03:00:27.304 Df x startProgressForInfo:'; sleep 0.8; echo '$QUESTION'; sleep 9" \
  expect dialog-asks 86 "macOS asked the person something" -- sleep 8
print "an earlier question" > $T/note-before
DEV_QUIET_TEST_NOTE=$T/note-before expect asks-before 86 "not started" -- sh -c 'echo STARTED'
DEV_QUIET_TEST_FRONT_FILE=$T/front expect focus 86 "became the frontmost app" -- sh -c "echo \$\$ > $T/front; sleep 8"
expect chromium-flags 0 "--use-mock-keychain" -- sh -c 'echo $INTRA_QUIET_CHROMIUM_FLAGS'
# A provider CLI is refused by name on PATH and, run by absolute path, fails the run: OpenCode's
# every start trips a Gatekeeper box. The mock env is carried; git has no credential helper.
expect provider-path 86 "provider CLI via PATH" -- sh -c 'opencode --version >/dev/null 2>&1; exit 0'
expect provider-agy 86 "provider CLI via PATH" -- sh -c 'agy --version >/dev/null 2>&1; exit 0'
cp /bin/sleep $T/opencode && codesign -f -s - $T/opencode 2>/dev/null  # a copied platform binary is killed unsigned
expect provider-abs 86 "started the provider CLI" -- $T/opencode 8
expect provider-env 0 "mock=1" -- sh -c 'echo mock=$INTRA_AGENTS_MOCK'
OPENCODE_EXECUTABLE=/bin/sleep CLAUDE_CODE_EXECUTABLE=/bin/sleep expect provider-override 0 "override=[]" -- sh -c 'echo override=[$OPENCODE_EXECUTABLE$CLAUDE_CODE_EXECUTABLE]'
expect git-no-helper 0 "helper=[]" -- sh -c 'echo helper=[$(git config --get-all credential.helper)]'
# The real frontmost-app read (not the test door) must name a live app, or focus is unwatched.
python3 -I -B -c 'import importlib.util as u,sys; s=u.spec_from_file_location("l",sys.argv[1]); m=u.module_from_spec(s); s.loader.exec_module(m); p,n=m.front_app(); print(("PASS" if p>0 else "FAIL")+" front-app-read: pid %d (%s)"%(p,n))' $L > $T/r.front-read
wait
for one in ended stopped; do [[ -e $T/note-$one ]] && print "FAIL note-$one: a run that nothing was asked in left $(<$T/note-$one)" || print "PASS note-$one: none"; done > $T/r.notes
for one in missed unread stopped-asked; do [[ -s $T/note-$one ]] && print "PASS note-$one" || print "FAIL note-$one: no note"; done >> $T/r.notes
cat $T/r.*
fails=$(cat $T/r.* | grep -c '^FAIL')
(( fails == 0 )) && print "dev-quiet-test: all pass" || { print -u2 "dev-quiet-test: $fails failed"; exit 1; }
