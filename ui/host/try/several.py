#!/usr/bin/env python3
"""several.py <run> <pid>: a walk for chromium.sh (TRY=several.py). Several tabs and bookmarks are picked, dragged and
changed together, one let go on another makes a group or a folder (#2570), and bookmarks go into closed folders. Every site is this file's own server, which
the browser has as its proxy: nothing here reaches the network. It records the drags, which needs ffmpeg."""
import glob, http.server, json, os, subprocess, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, gone, middle, out, part, pixels, press, ready, ringed, run, say, shot, until
PARTS = ("picked and changed", "dragged together", "closed folders", "started again")  # chromium.sh fails a walk of which one was never played

NAMES = ["Harbour", "Tide", "Lantern", "Orchard", "Meadow", "Quarry"]

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "").split(":")[0]
        if not host.endswith(".test"): return self.send_error(404)
        words = f"<!doctype html><title>{host[:-5].title()}</title><h1>{host[:-5].title()}</h1>".encode()
        self.send_response(200); self.send_header("Content-Type", "text/html; charset=utf-8"); self.send_header("Content-Length", str(len(words)))
        self.end_headers(); self.wfile.write(words)
    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

ready()

def carry(key, to, steps=30):
    """Takes the row and brings it to a point, as a hand does; it is not let go."""
    x, y = middle(key); ask(f"move {x} {y}"); ask(f"down {x} {y}")
    for i in range(1, steps + 1):
        k = i / steps; k = k * k * (3 - 2 * k)
        ask(f"move {x + (to[0] - x) * k} {y + (to[1] - y) * k}"); time.sleep(0.016)
def let_go(to): ask(f"up {to[0]} {to[1]}")
def pick(one, two):
    """These two and no other: the first Command-click marks the page that is seen too, so that is the first of them."""
    press(one); press(two, "cmd")
    lit = lambda: sorted(e["key"] for e in els() if (e["key"] in (one, two) or e["key"].startswith("tab-")) and "selected" in (e.get("state") or []))
    ok = until(5, lambda: lit() == sorted((one, two))); say(bool(ok), "the two are marked, and no other" + ("" if ok else f": {lit()}, not {sorted((one, two))}"))
def filmed(name, act):
    os.makedirs(f"{out}/{name}", exist_ok=True)
    ask(f"frames-open 33 {out}/{name} f"); time.sleep(0.3); act(); time.sleep(1.0); ask("frames-stop")
    subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-framerate", "30", "-pattern_type", "glob", "-i", f"{out}/{name}/f*.png", "-vf", "crop=520:ih:0:0", "-pix_fmt", "yuv420p", f"{out}/{name}.mp4"], check=False)
    say(os.path.exists(f"{out}/{name}.mp4"), f"{name} is recorded, of {len(glob.glob(f'{out}/{name}/f*.png'))} pictures")
def tabs(): return {t["title"]: t for t in call("browser.tabs", {"private": True})["tabs"]}
def key(name): return f"tab-{tabs()[name]['id']}"
def marks(): return {f["title"]: [i["title"] for i in f["items"]] for f in call("browser.bookmark-tree")["folders"]}

mark = lambda n: next((i["id"] for f in call("browser.bookmark-tree")["folders"] for i in f["items"] if i["title"] == n), "")
def row(n):
    id = mark(n)
    return next((e["key"] for e in els() if id and e["key"].startswith("bookmark") and e["key"].endswith(id)), "")

if "WALK_AGAIN" in os.environ:  # the same data, after the app was quit
    kept = json.load(open(f"{run}/marks.json"))
    say(bool(until(10, lambda: marks() == kept)), f"after a restart every bookmark is where it was let go: {marks()}, before {kept}")
    say(bool(until(5, lambda: row("Placed"))), "and the folder that opened for one is open still"); shot("after-restart")
    part("started again")
    done()

for n in NAMES: call("browser.open", {"url": f"http://{n.lower()}.test/", "newTab": True, "background": True})
say(bool(until(20, lambda: all(n in tabs() for n in NAMES))), "six made-up tabs are open")
for n in ("Cedar", "Birch", "Maple"): call("browser.bookmark-add", {"title": n, "url": f"http://{n.lower()}.test/"})
until(10, lambda: any("Maple" in v for v in marks().values())); time.sleep(0.5)
bar = next(k for k, v in marks().items() if "Maple" in v)

for mode in ("dark", "light"):
    call("theme.set", {"theme": None, "mode": mode}); time.sleep(0.8)
    a, b, c, d = NAMES[:4] if mode == "dark" else NAMES[2:]
    press(key(a), "cmd"); press(key(c), "shift"); shot(f"several-{mode}")
    press(key(b), how="rclick"); shot(f"menu-{mode}"); ask("key - esc"); time.sleep(0.4)
    here = middle(key(d)); far = (here[0] + 14, here[1] + 4)
    carry(key(b), far); time.sleep(0.3); shot(f"hand-{mode}"); ask("key - esc"); let_go(far); time.sleep(0.6)
    ask("key - esc"); time.sleep(0.3)
    first, second = middle(key(a)), middle(key(b))
    half = (first[0] + 8, first[1] + (second[1] - first[1]) * 0.55)
    carry(key(a), half); time.sleep(0.8); shot(f"becomes-{mode}"); ask("key - esc"); let_go(half); time.sleep(0.6)

call("theme.set", {"theme": None, "mode": "dark"}); time.sleep(0.8)
part("picked and changed")
order = [t for t in sorted(NAMES, key=lambda n: middle(key(n))[1])]
def several():
    pick(key(order[0]), key(order[1]))
    x, y = middle(key(order[-1])); under = (x + 10, y + 20)  # under the last row it covers none, so that a slow hand makes no group
    carry(key(order[0]), under); time.sleep(0.2); let_go(under)
filmed("drag-several", several)
now = sorted(NAMES, key=lambda n: middle(key(n))[1])
say(abs(now.index(order[0]) - now.index(order[1])) == 1 and now.index(order[0]) > 1, f"two tabs moved and stand together: {now}")
def group():
    one, two = middle(key(now[0])), middle(key(now[1]))
    half = (one[0] + 8, one[1] + (two[1] - one[1]) * 0.55)
    carry(key(now[0]), half); time.sleep(0.8); let_go(half); time.sleep(0.8); ask("type Reading"); ask("key - enter")
filmed("drag-group", group); shot("group")
say(any(e["key"].startswith("tabgroup-") and "Reading" in json.dumps(e) for e in els()), "the group stands there under the name typed at once")

def folder():
    one, two = middle(row("Cedar")), middle(row("Birch"))
    half = (one[0] + 8, one[1] + (two[1] - one[1]) * 0.55)
    carry(row("Cedar"), half); time.sleep(0.8); let_go(half); time.sleep(1.0); ask("type Trees"); ask("key - enter")
filmed("drag-folder", folder); shot("folder")
say(bool(until(5, lambda: sorted(marks().get("Trees", [])) == ["Birch", "Cedar"])), f"the folder has both: {marks()}")

def into():
    """Two tabs that are in no group, over the folder just made and into it."""
    free = [key(n) for n in now[2:4]]  # by name: an empty New tab stands among them, and it can't be kept
    pick(*free)
    there = middle("bookmark-folder-" + next(f["id"] for f in call("browser.bookmark-tree")["folders"] if f["title"] == "Trees") + "-head")
    carry(free[0], there); time.sleep(0.4); shot("into-folder"); let_go(there); time.sleep(0.6)
filmed("drag-into-folder", into); shot("in-folder")
say(bool(until(5, lambda: len(marks().get("Trees", [])) == 4)), f"both tabs are bookmarks in the folder: {marks()}")

part("dragged together")
# Closed folders under each other (2026-12-24: a bookmark let go on one was in the next): slowly, quickly, and after a rest, over
# three of them. The browser's own list says where each is, and that none is gone or there twice.
THREE = ["Harvest", "Winter", "Voyage"]
for f in THREE:
    made = call("browser.folder-add", {"title": f})["folder"]["id"]
    call("browser.bookmark-add", {"title": f"{f} one", "url": f"http://{f.lower()}-one.test/", "folderId": made})
for n in ("Slow", "Quick", "Rested", "Placed"): call("browser.bookmark-add", {"title": n, "url": f"http://{n.lower()}.test/"})
head = lambda f: "bookmark-folder-" + next(x["id"] for x in call("browser.bookmark-tree")["folders"] if x["title"] == f) + "-head"
until(10, lambda: row("Placed")); time.sleep(0.5)
def shuts(f):
    if any(e["key"] == row(f"{f} one") for e in els() if row(f"{f} one")): press(head(f)); time.sleep(0.6)
all_of = lambda: sorted(t for v in marks().values() for t in v)
def lit(name):
    """The folders shown to take the row in the hand. One held on its head has that lit, which only a picture tells: `see` leaves out
    what has no words. An open one makes room for a row held over its first one."""
    time.sleep(0.1); now = [(f, at(head(f)), row(f"{f} one")) for f in THREE]; first = {f: at(own) for f, _, own in now if own}
    ask(f"shot {out}/{name}.png"); picture = pixels(name)  # the film runs: the picture is of now
    return [f for f, top, _ in now if ringed(picture, top) or first.get(f) and first[f][1] - top[1] > 1.5 * top[3]]
def aim(f):
    """Low on the head: the row in the hand is as large as it is, and would hide its upper edge."""
    x, y, w, h = at(head(f)); return x + w / 2, y + 0.8 * h
def follow_head(f, to):
    """A folder passed slowly opens and moves the ones under it: the hand goes after the head it wants."""
    for _ in range(12):
        now = aim(f)
        if abs(now[1] - to[1]) < 3: break
        to = now; ask(f"move {to[0]} {to[1]}"); time.sleep(0.15)
    return to
before = all_of()
def drops(name, folder, steps, rest=0.0, inside=False):
    """Carries `name` over the heads to `folder`: what is lit when it is let go is where it must be."""
    for f in THREE: shuts(f)
    def act():
        to = aim(folder); carry(row(name), to, steps); to = follow_head(folder, to); time.sleep(rest)
        if inside: x, y = middle(row(f"{folder} one")); to = (x, y - 8); ask(f"move {to[0]} {to[1]}"); time.sleep(0.4)
        said = lit(f"held-{name.lower()}"); let_go(to); time.sleep(1.2)
        say(inside or said == [folder], f"{name}: the head that is lit is the one under the pointer: {said}, {folder}")
    filmed(f"drag-{name.lower()}", act); shot(f"in-{folder.lower()}")
    say(bool(until(5, lambda: name in marks()[folder])) and all_of() == before, f"{name} is in {folder}, and every bookmark is there once: {marks()}")
    say(any(e["key"] == row(name) for e in els()), f"{folder} is open and shows {name}")
drops("Slow", "Voyage", 150); drops("Quick", "Winter", 6)
drops("Rested", "Harvest", 40, rest=1.0); drops("Placed", "Winter", 40, rest=1.0, inside=True)
part("closed folders")
json.dump(marks(), open(f"{run}/marks.json", "w"))
ask("key cmd q"); say(bool(until(20, gone)), "Cmd-Q ends the app")
done()
