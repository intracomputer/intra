#!/usr/bin/env python3
"""left.py <run> <pid>: a walk for chromium.sh (TRY=left.py). Where a film is not to play on, in the real app: closed at full size when it
stood still there or nobody pressed Play, scrolled away, or in a chat that was left. The driver keeps every player muted and says what
the app asked for (`sound`). It needs ffmpeg."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, call, done, els, part, press, say, shot
from filmed import QUIET, chat, clock, dark, expect, go, heard, key, last, named, opens, plays, shuts, start, tap, tap_last, tide, work
PARTS = ("stands", "others", "away")  # chromium.sh fails a walk of which one was never played

marks = "\n\n".join(f"Mark {n}: the water stands at {n} feet." for n in range(1, 60)); shown = f"/say The tide:\n\n![The tide]({work}/tide.mp4)"
tide(); chat("A long tide", f"{shown}\n\n{marks}"); rising = chat("A rising tide", shown)
dark(); go("Film the tide")
start(); opens(); tap_last("-toggle"); heard(QUIET, "paused there"); shuts(); time.sleep(0.6); heard(QUIET, "closed, it stands still"); say(named("Play The tide") and clock()[0] >= 1, f"at that moment: {clock()}")
start(); opens(); tap_last("-seek", 0.93); expect(6, lambda: last("-toggle")["name"].startswith("Play"), "it came to its end there"); shuts(); time.sleep(0.6); heard(QUIET, "closed, it stands still"); say(clock()[0] == 0, f"ready to start over: {clock()}")
tap("-seek", 0.3); was = clock()[0]; opens(); heard(plays(False), "one that stood still starts by itself, silent"); time.sleep(1.2); shuts(); time.sleep(0.6); heard(QUIET, "closed, it stands still")
say(clock()[0] > was and named("Mute The tide"), f"at the moment it was closed, and its sound is as it was: {clock()}, it was {was}"); part("stands")

agent = lambda: (call("viewer.open", {"items": [{"id": "agents", "name": "The tide", "src": f"{work}/tide.mp4", "kind": "video"}], "index": 0}), expect(8, lambda: named("Close preview"), "it opens large"))
for what, before in (("an agent opens it while nothing plays", False), ("an agent opens it while the person listens", True)):
    if before: start()
    agent(); heard(plays(False), f"{what}: silent"); shuts(); time.sleep(0.6); heard(QUIET, "closed, nothing plays")
for before in (False, True):
    if before: start()
    press("The same film"); expect(8, lambda: named("Close preview"), "a link to it opens it large"); heard(plays(False), f"{'while the person listens' if before else 'while nothing plays'}: silent"); shuts(); time.sleep(0.6); heard(QUIET, "closed, nothing plays")
part("others")

go("A long tide"); wheel = lambda by: (ask(f"wheel 700 400 {by}"), time.sleep(0.4)); seen = lambda: any(e["key"].endswith("-md1-toggle") and "movie-" not in e["key"] and 60 < e["at"][1] < 800 for e in els())
expect(5, lambda: named("Play The tide") and not seen(), "a long chat opens at its end, its film far above"); wheel(900); expect(5, seen, "scrolled up to it")
start(); heard(plays(True), "it plays"); wheel(-900); say(not seen(), "scrolled out of sight"); heard(QUIET, "there it stops")
wheel(900); expect(5, seen, "scrolled back"); time.sleep(0.6); heard(QUIET, "it plays nothing by itself"); say(clock()[0] >= 1, f"and stands where it was: {clock()}")
go("A rising tide"); expect(5, seen, "a chat at its end, its film in sight"); start(); opens(); call("threads.send", {"threadId": rising, "text": "/say " + marks}); expect(8, lambda: named("Close preview") and not seen(), "a long reply comes while it is large: its row goes out of sight"); heard(plays(True), "there it goes on"); time.sleep(1); shuts(); time.sleep(0.6); heard(QUIET, "closed, nothing plays with no film in sight")
wheel(1900); expect(5, seen, "scrolled back"); time.sleep(0.6); heard(QUIET, "it plays nothing by itself"); say(2 <= clock()[0] < 12, f"and stands where it was closed: {clock()}")
go("A long tide"); wheel(900); expect(5, seen, "in the other chat"); start(); opens(); key("ctrl 1"); time.sleep(1); shot("left-meanwhile"); away = lambda: not any(e["key"].endswith("-md1-video") for e in els())
if named("Close preview"): shuts()
say(away(), "its chat is left while it plays large"); heard(QUIET, "nothing is heard from a chat that is not open"); key("ctrl 2"); time.sleep(0.8); say(not away(), "back in it"); heard(QUIET, "it plays nothing by itself")
part("away"); done()
