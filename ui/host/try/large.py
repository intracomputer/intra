#!/usr/bin/env python3
"""large.py <run> <pid>: a walk for chromium.sh (TRY=large.py). A film of a chat at full size, in the real app: what the person's press
hands over, and what closing hands back, by each way to close. The driver keeps every player muted and says what the app asked for
(`sound`). It needs ffmpeg."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import done, part, say, shot
from filmed import clock, dark, expect, go, heard, last, named, opens, plays, shuts, start, tap_last, tide, word
PARTS = ("sound", "closes")  # chromium.sh fails a walk of which one was never played

tide(); dark()
go("Film the tide")
for on, change in ((True, False), (False, False), (False, True), (True, True)):
    start(on); was = clock()[0]; heard(plays(on), f"sound {word(on)}, in the chat"); opens(); heard(plays(on), f"sound {word(on)}, large: the one in the chat stands still")
    if change: tap_last("-sound"); on = not on; heard(plays(on), f"switched {word(on)} there")
    name = last("-sound")["name"]; say(name.startswith("Mute" if on else "Unmute"), f"its button says so: {name}"); time.sleep(0.8); shuts()
    heard(plays(on), f"closed as it played, it goes on in the chat, sound {word(on)}"); say(named("Pause The tide") and clock()[0] > was, f"from that moment: {clock()}, it was {was}")
part("sound")

for how in ("Escape", "its X", "a press beside it"):
    start(); opens(); time.sleep(0.5); shuts(how); heard(plays(True), f"closed by {how}, it goes on"); now = clock()[0]; expect(3, lambda: clock()[0] > now, "and its time too")
shot("goes-on"); part("closes")
done()
