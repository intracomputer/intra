#!/usr/bin/env python3
"""players.py <run> <pid>: a walk for chromium.sh (TRY=players.py). A page has every plain key, as in keys.py: a video that plays, and a page in the
private window."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import call, done, part, say, until, ask
from keyboard import heard, key, opens, page, pressed, row
PARTS = ("a video", "the private window")  # chromium.sh fails a walk of which one was never played

opens("tide")
# A video that plays, as a site's player has it: Space and k stop it and start it again, in full screen and back.
call("browser.open", {"url": "http://film.test/", "newTab": True}); until(20, lambda: "plays" in heard); time.sleep(1)
def player(row):
    page(row, ("keydown", "keyup"))  # it takes the key as it goes down, so none is typed
    heard.clear(); key("- space"); until(2, lambda: "stops" in heard); time.sleep(0.2); key("- space"); until(2, lambda: "plays" in heard)
    say("stops" in heard and "plays" in heard, f"{row}: Space stops the video and starts it again: {[h for h in heard if h in ('stops', 'plays')]}")
player("y1, a video in a page just opened"); pressed(); player("y2, after a press on the video")
key("- f"); until(3, lambda: "in" in heard); time.sleep(1.5); player("y3, in full screen"); key("- esc"); until(3, lambda: "out" in heard); time.sleep(1.5); player("y4, back from full screen")
row("tide"); page("z, another page after the video")
part("a video")
# The private window is a browser of its own in the same place.
heard.clear(); key("cmd+shift n", 2.0); key("cmd l", 0.5); ask("type http://harbour.test/private"); key("- enter"); until(10, lambda: "drawn-harbour" in heard); time.sleep(1)
say(any("harbour.test/private" in t["url"] for t in call("browser.tabs", {"private": True})["tabs"]) and not any("harbour.test/private" in t["url"] for t in call("browser.tabs")["tabs"]), "that page is in the private window alone")
page("zz, in the private window")
part("the private window")
done()
