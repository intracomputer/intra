#!/usr/bin/env python3
"""welcome.py <run> <pid>: a walk for chromium.sh (TRY=welcome.py). An empty root opens on the welcome, and it runs to its end: the
browser, the agents, the one links open in, the first chat. The other browsers and the projects are made up (walk.sh, DRIVE_NEW)."""
import os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import at, call, done, els, part, press, ready, say, shot, until
PARTS = ("to its end",)  # chromium.sh fails a walk of which one was never played

ready()
words = lambda: [e["text"] or e["name"] for e in els() if e["text"] or e["name"]]
def step(title, picture):
    ok = until(20, lambda: title in words() and not at("welcome-looking"))
    say(ok, f"the welcome shows “{title}”" if ok else f"“{title}” is not there: {words()[:40]}"); shot(picture)
say(until(10, lambda: at("welcome-start")), "an empty root opens on the welcome"); shot("0-hello"); press("welcome-start")
step("Bring your browser.", "1-browser")
say(any(e["key"].startswith("welcome-from-") for e in els()), "it lists the other browsers")
# Where this run's own keychain gives no key it says so, and the rest comes over.
# With a key for it (a signed app) nothing is asked and it goes on.
press("welcome-bring"); until(20, lambda: at("welcome-rest") or at("welcome-next")); shot("2-brought")
if at("welcome-rest"): press("welcome-rest")
step("Your agents.", "3-agents"); press("welcome-next")
# "Make default" is never pressed here: the Mac this runs on would ask its own person.
step("Make it your browser.", "4-default"); press("welcome-later")
say(until(20, lambda: not at("welcome-title")), "it ends"); say(until(20, lambda: at("ask-input")), "and the box asks for the first chat"); shot("5-first-chat")
print(f"     projects: {len(call('projects.list').get('projects', []))}")
part("to its end")
done()
