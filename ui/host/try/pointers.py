#!/usr/bin/env python3
"""pointers.py <run> <pid>: a walk for chromium.sh (TRY=pointers.py). What the pointer turns into over a page, over what is ours, and at
every edge between them; and the dividers, which stay under the hand. The stories hold what each thing asks for; only here is a page
beside it. The site is this file's own server."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, middle, part, press, ready, say, until
PARTS = ("a page and what is beside it", "a menu over the page", "a page that takes the keys", "the dividers")  # chromium.sh fails a walk of which one was never played

PAGE = b"""<!doctype html><title>Tides</title><style>body{margin:0;font:20px system-ui}a,input{position:absolute;left:200px;width:200px;height:40px}</style>
<a href=/b style="top:100px">High water</a><input style="top:300px"><script>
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

ARROW, HAND, TEXT, RESIZE = "arrow", "hand", "text", "resize left and right"
def shows(): return ask("pointer")[3:].split(" (")[0]
def goes(what, x, y, want):
    """A page answers to a pointer that moves on it, not to one that is there."""
    ask(f"move {x} {y}"); ask(f"move {x + 1} {y}")
    until(2, lambda: shows() == want); say(shows() == want, f"{what}: {want}, and it shows {shows()}")

call("browser.open", {"url": "http://tides.test/", "newTab": True})
if not until(30, lambda: "drawn" in heard): sys.exit(f"the page was never drawn: {heard}")
time.sleep(0.6)
left = middle("sidebar-sizer")[0]
page = lambda x, y: (left + 4 + x, 44 + y)
bare, link, field = page(700, 500), page(250, 120), page(250, 320)
goes("the page", *bare, ARROW); goes("a link of the page", *link, HAND); goes("a field of the page", *field, TEXT)
for name, spot, want in (("the divider", (left, 450), RESIZE), ("a button of the header", middle("header-item-more"), HAND)):
    for there, to, then in (("the page", bare, ARROW), ("a link of the page", link, HAND), ("a field of the page", field, TEXT)):
        goes(name, *spot, want); goes(f"from {name} to {there}", *to, then)
part("a page and what is beside it")

goes("the header's menu button", *middle("header-item-more"), HAND); press("header-item-more")
item = until(5, lambda: next((e for e in els() if e["role"] == "menu item" and "disabled" not in e["state"]), None))
if not item: sys.exit(f"no menu opened: {[e['key'] for e in els()]}")
x, y, w, h = item["at"]; goes("an item of a menu over the page", x + w / 2, y + h / 2, HAND)
goes("beside the menu, over the page's link", *link, ARROW); ask("key - esc"); time.sleep(0.4)
goes("the page's link, with the menu gone", *link, HAND)
part("a menu over the page")

spot = middle("header-item-more"); ask("key cmd t"); time.sleep(0.6)
ask("type http://tides.test/c"); ask(f"move {spot[0] - 1} {spot[1]}"); ask(f"move {spot[0]} {spot[1]}"); time.sleep(0.3)
heard.clear(); ask("key - enter")
if not until(30, lambda: "drawn" in heard): sys.exit(f"the new tab's page was never drawn: {heard}")
until(3, lambda: shows() == HAND)
say(shows() == HAND, f"a button that comes under a pointer that keeps still, as the page takes the keys: {HAND}, and it shows {shows()}")
part("a page that takes the keys")

def drags(to):
    """The hand takes the divider and goes to each place in turn: where the divider is then, and the pointer."""
    x = middle("sidebar-sizer")[0]; ask(f"move {x} 450"); ask(f"down {x} 450"); was, seen = x, []
    for one in to:
        for i in range(1, 13): ask(f"move {was + (one - was) * i / 12} 450")
        was = one; time.sleep(0.3); seen.append((round(middle("sidebar-sizer")[0]), shows()))
    ask(f"up {was} 450"); time.sleep(0.5); return seen
seen = drags([300, 330]); say(seen == [(300, RESIZE), (330, RESIZE)], f"the sidebar's divider is under the hand at 300 and at 330: {seen}")
seen = drags([900, 300]); say(300 < seen[0][0] < 600 and seen[1] == (300, RESIZE), f"past its widest it stops, and back at 300 it is under the hand: {seen}")
seen = drags([20, 300]); say(seen[0][0] < 20 and seen[1] == (300, RESIZE), f"pulled shut and brought back in one drag it is at 300: {seen}")
say(at("side-settings") is not None, "and the sidebar is there")
part("the dividers")
done()
