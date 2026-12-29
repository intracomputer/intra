#!/usr/bin/env python3
"""stands.py <run> <pid>: a walk for chromium.sh (TRY=stands.py). One hub serves the window for 90 seconds, longer than a hub
that no window attached to lives, and all that time the browser's own answers reach the window. walk.sh reads its log after."""
import json, os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import attempt, done, part, ready, say
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

ready()
root = os.path.join(sys.argv[1], "root")
def hub(): return open(os.path.join(root, "hub.launched")).read().strip()
first, end, quiet = hub(), time.time() + 90, 0
while time.time() < end:
    try: answered = attempt("browser-native.profile-shown")
    except Exception as error: answered = error
    if hub() != first or not isinstance(answered, dict) or "error" in answered: quiet += 1; print(f"  {answered}", flush=True)
    if quiet > 3: break
    time.sleep(3)
say(quiet == 0, "which window is shown is told for 90 seconds")
say(hub() == first, "the same hub serves all that time")
log = open(os.path.join(root, "hub.log")).read()
say(log.count("hub: listening on") == 1, "it was started once")
part("played")
done()
