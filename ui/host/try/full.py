#!/usr/bin/env python3
"""full.py <run> <pid>: a walk for chromium.sh (TRY=full.py). A page in full screen has the keys, Escape too (#2105): at once, after a
press, over the find bar, in a split, and while the window is on its way in or out. The site is this file's own server, which the
browser has as its proxy."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, part, ready, say, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

# A page that tells every key it hears, and each time it goes in or out of full screen.
FILM = """<!doctype html><title>film</title><style>body{margin:0}#film{width:100%;height:600px;background:#246}</style><div id=film tabindex=0></div><script>
const tell = what => navigator.sendBeacon('/say?' + what)
addEventListener('keydown', e => { tell('key-' + e.key); if (e.key == 'f') document.fullscreenElement ? document.exitFullscreen() : film.requestFullscreen() })
addEventListener('mousedown', () => tell('pressed'))
document.addEventListener('fullscreenchange', () => tell(document.fullscreenElement ? 'in' : 'out'))
requestAnimationFrame(() => requestAnimationFrame(() => tell('drawn')))
</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(FILM))); self.end_headers(); self.wfile.write(FILM.encode())
    def do_POST(self): heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
front = lambda: next((t["url"] for t in call("browser-native.tabs")["tabs"] if t["active"]), "")
film = call("browser.open", {"url": "http://film.test/", "newTab": True})["tab"]["id"]
# The list has the address before the page is there, and a browser gives a page no press before it has drawn it.
if not until(30, lambda: "drawn" in heard): sys.exit(f"the page was never drawn: {front()}, {heard}")

# --- a page in full screen
def key(chord): return ask(f"key {chord}")
def word(what, cap=3): return until(cap, lambda: what in heard)
def full(how, before=lambda: None, wait=1.5):
    before(); heard.clear(); key("- f")
    if not word("in"): say(False, f"{how}: the page does not go into full screen: {heard}, keys are {ask('responder')}"); return
    time.sleep(wait)
def leaves(how):
    heard.clear(); key("- esc")
    say(bool(word("out")), f"{how}, Escape leaves full screen: {heard}, keys are {ask('responder')}")
    if "out" not in heard: key("- f"); word("out")
    time.sleep(1.2)
def press(): ask("click 800 400"); time.sleep(0.2)
press(); say(bool(word("pressed")), f"the page has a press: {heard}")
full("at once", wait=0); leaves("in the middle of the way in")
full("settled"); leaves("settled")
full("pressed"); press(); leaves("after a press in the page")
def find(): key("cmd f"); time.sleep(0.5)
def find_then_page(): find(); press()
full("over the find bar", find_then_page); leaves("with the find bar open under it"); press(); key("cmd f"); time.sleep(0.3); key("- esc"); press()
heard.clear(); key("- f"); word("in", 2)
sent = "abcdeghij"
for c in sent: key(f"- {c}"); time.sleep(0.08)
time.sleep(0.6); got = "".join(h[4:] for h in heard if h.startswith("key-") and len(h) == 5 and h != "key-f")
say(got == sent, f"every key on the way in reaches the page: {got}")
heard.clear(); key("- esc")
for c in sent: key(f"- {c}"); time.sleep(0.08)
time.sleep(0.6); got = "".join(h[4:] for h in heard if h.startswith("key-") and len(h) == 5)
say("out" in heard and got == sent, f"and on the way out: {got}, {heard}")
other = call("browser.open", {"url": "http://beside.test/", "newTab": True})["tab"]["id"]
call("browser-native.split", {"tabs": [film, other], "private": True}); time.sleep(1.5)
press(); full("in a split"); leaves("in a split")
part("played")
done()
