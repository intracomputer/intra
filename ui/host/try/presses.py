#!/usr/bin/env python3
"""presses.py <run> <pid>: a walk for chromium.sh (TRY=presses.py). What a person presses, in the real app, dark and light: at rest, under
the pointer and pressed, each measured in a picture. The stories hold what a thing declares; here is what is painted. The site is this
file's own server. It needs ffmpeg."""
import collections, http.server, json, os, subprocess, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, at, call, done, els, middle, part, pixels, press, ready, say, until
PARTS = ("dark", "light")  # chromium.sh fails a walk of which one was never played

PAGE = b"""<!doctype html><title>Tides</title><p>High water<script>
requestAnimationFrame(() => requestAnimationFrame(() => navigator.sendBeacon('/drawn')))</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(PAGE))); self.end_headers(); self.wfile.write(PAGE)
    def do_POST(self): heard.append(self.path.split("/")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
HAND = "hand"
def shows(): return ask("pointer")[3:].split(" (")[0]

# ---- what takes a press: at rest, under the pointer and pressed ----
work = f"{app.run}/home/tides"; os.makedirs(work, exist_ok=True)
git = lambda *a: subprocess.run(["git", "-C", work, "-c", "user.name=W", "-c", "user.email=w@example.invalid", *a], check=True, capture_output=True)
open(f"{work}/tides.md", "w").write("Low water at six\n"); git("init", "-q", "-b", "main"); git("add", "."); git("commit", "-qm", "one")
open(f"{work}/tides.md", "w").write("Low water at seven\n")
chat = lambda title, text: call("threads.start", {"provider": "mock", "cwd": work, "title": title, "text": text})["thread"]["id"]
chat("Film the tide", "/say ![The tide](http://tides.test/tide.mp4)"); runs = chat("Watch the gauge", "/wait")
def post(path, body, token):
    r = urllib.request.Request(app.hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=130) as a: return json.load(a)
agent = post("/mcp/token", {"thread": runs}, app.hub["token"])["token"]
def works(source): return post("/mcp", {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": source}}}, agent)

def look(name, place):
    """What stands at `place` now, its fill, which is the colour most of it has, and all its pixels."""
    time.sleep(0.4); ask(f"shot {app.out}/{name}.png"); time.sleep(0.1); ask(f"shot {app.out}/{name}.png")
    (w, raw), (x, y, wide, tall) = pixels(name), map(int, place)
    dots = [raw[(py * w + px) * 3:(py * w + px) * 3 + 3] for py in range(max(y, 0), y + tall) for px in range(max(x, 0), min(x + wide, w))]
    return tuple(collections.Counter(dots).most_common(1)[0][0]), dots
def told(what, rest, over, down, gives=True):
    changed = lambda a, b: sum(p != q for p, q in zip(a[1], b[1]))
    print(f"     {what}: at rest {rest[0]}, under the pointer {over[0]}, pressed {down[0]}")
    say(changed(rest, over) > 20, f"{what} answers the pointer: {changed(rest, over)} pixels are others")
    if gives: say(changed(over, down) > 20, f"{what} answers a press: {changed(over, down)} pixels are others")
def answers(what, key, mode, gives=True):
    """The pointer goes on it, presses, and lets go beside it, which presses nothing. A tick box does not give: its tick is the answer."""
    if not until(8, lambda: at(key)): return say(False, f"{what} ({mode}) is not on screen: {sorted({e['key'] for e in els() if e['role'] == 'button'})}")
    place, (x, y), name = at(key), middle(key), f"{key.replace('/', '-').replace(' ', '-')}-{mode}"
    ask("move 150 700"); rest = look(f"{name}-rest", place)
    ask(f"move {x - 1} {y}"); ask(f"move {x} {y}"); over = look(f"{name}-over", place); hand = shows()
    ask(f"down {x} {y}"); down = look(f"{name}-down", place)
    ask("move 150 700"); ask("up 150 700"); time.sleep(0.3)
    say(hand == HAND, f"{what} ({mode}) shows {hand}"); told(f"{what} ({mode})", rest, over, down, gives)
def key(chord, rest=0.8): ask(f"key {chord}"); time.sleep(rest)
def panel(name):
    if not at("rp-tabs-add"): press("rp-toggle"); time.sleep(0.8)
    if not at(name): press("rp-tabs-add"); time.sleep(0.4)
    press(name); time.sleep(1.2)

for mode in ("dark", "light"):
    call("theme.set", {"theme": None, "mode": mode}); key("ctrl 1")
    heard.clear(); call("browser.open", {"url": "http://tides.test/", "newTab": True}); until(30, lambda: "drawn" in heard); time.sleep(0.6)
    for what, one in (("Ask", "header-item-ask"), ("More", "header-item-more")): answers(what, one, mode)
    # It comes to life under a pointer that keeps still, and is pressed there.
    place, spot = at("header-item-ask"), middle("header-item-ask"); ask("move 150 700"); rest = look(f"ask-still-{mode}-rest", place)
    key("cmd t", 0.6); ask(f"type http://tides.test/{mode}"); ask(f"move {spot[0] - 1} {spot[1]}"); ask(f"move {spot[0]} {spot[1]}"); time.sleep(0.3)
    heard.clear(); key("- enter"); until(30, lambda: "drawn" in heard); time.sleep(0.6)
    over = look(f"ask-still-{mode}-over", place); hand = shows(); ask(f"down {spot[0]} {spot[1]}"); down = look(f"ask-still-{mode}-down", place)
    ask("move 150 700"); ask("up 150 700"); time.sleep(0.3)
    say(hand == HAND, f"Ask under a still pointer ({mode}) shows {hand}"); told(f"Ask under a still pointer ({mode})", rest, over, down)

    key("ctrl 2"); press("Film the tide"); time.sleep(0.8); answers("a video's poster", "Play The tide", mode)
    title = f"Read it out, {mode}"; chat(title, "/stream 15"); press(title); time.sleep(0.8); answers("Stop, as an answer streams", "composer-stop", mode)
    press("Watch the gauge"); time.sleep(0.8)
    panel("Diff"); answers("a file to stage", "git-stage-tides.md-box", mode, gives=False)
    for want in ("1 file staged", "Stage a file to commit"):
        press("git-stage-tides.md-label"); say(bool(until(5, lambda: any(want in (e["text"], e["name"]) for e in els()))), f"a press on the file's name ({mode}): {want}")
    works("await open('http://tides.test/agent')"); time.sleep(1.5)
    answers("an agent's view, in its chat", "site-view", mode)
    key("ctrl 1"); answers("the agent's badge", "agent-pill", mode)
    part(mode)
done()
