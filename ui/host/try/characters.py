#!/usr/bin/env python3
"""characters.py <run> <pid>: a walk for chromium.sh (TRY=characters.py). A lead's character at rest asks for no frame, so one whose shader
was not ready stayed away until something else moved: the dialog of new leads stood with empty places (31 December 2026). On a Mac new to
the shaders (new_mac.m) the dialog is opened and nothing touched: its characters are in the first picture. Then a lead is made, the app is quit and started
again, and its character comes to its row by itself; and in its chat's title. It needs ffmpeg."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, out, part, pixels, press, ready, run, say, shot, until
PARTS = ("the dialog", "started again")  # chromium.sh fails a walk of which one was never played

def there(name, place):
    """Whether a character stands at `place` in the picture `name`: a good part of it has a strong colour, and no text or line of ours does."""
    (w, raw), (x, y, wide, tall) = pixels(name), map(int, place)
    dots = [raw[(py * w + px) * 3:][:3] for py in range(y, y + tall) for px in range(x, x + wide)]
    return sum(max(d) - min(d) > 70 for d in dots) > 0.25 * len(dots)
def figure(where=""): return next((e["at"] for e in els() if e["key"].endswith(("-figure", "-lead")) and e["part"].startswith(where)), None)
def comes(name, where, what, cap):
    """It is there within `cap` seconds of its place, with nothing touched; 0: in the first picture. One can be the frame before: two are
    taken, as shot() does."""
    place, began = until(20, lambda: figure(where)), time.time()
    if not place: sys.exit(f"{what}: no place for a character: {[e['key'] for e in els()]}")
    while True:
        ask(f"shot {out}/{name}-first.png"); ask(f"shot {out}/{name}.png"); took = time.time() - began
        if there(name, place): return say(True, f"{what}: there {took:.1f} s after its place")
        if took > cap: return say(False, f"{what}: its place is empty after {took:.1f} s ({out}/{name}.png)")
        time.sleep(0.1)

ready()
if not os.environ.get("WALK_AGAIN"):
    press("side-tile-tasks-open"); time.sleep(4)  # as long as anyone takes to get here; the shader is on its way since the start
    press("tasks-empty-leads"); comes("dialog", "", "the dialog, just opened", 0)
    ask("key - esc")
    os.makedirs(f"{run}/home/shop", exist_ok=True)
    lead = call("threads.start", {"provider": "mock", "cwd": f"{run}/home/shop", "title": "The shop", "text": "hello"})["thread"]["id"]
    call("tasks.lead", {"thread": lead, "on": True})
    comes("row", "sidebar", "a new lead's row", 0)
    part(PARTS[0]); ask("key cmd q")
else:
    comes("row-again", "sidebar", "its row after a start, on a Mac new to the shader", 8)
    press("The shop"); comes("title", "header", "the title of its chat", 0)
    part(PARTS[1])
done()
