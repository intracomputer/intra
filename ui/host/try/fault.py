#!/usr/bin/env python3
"""fault.py <run> <pid>: a walk for chromium.sh (TRY=fault.py): a fault in the interface (a Blood trap) never leaves a window that is white and
answers nothing. A new interface stands in its place within seconds, says so, and the page and its tab are the same; the second in a row opens
without going back to where it was left; the third says that it gives up, and tries again when it is asked to."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.join(os.environ["ENGINE_DIR"], "ui/host/try"))
from app import ask, call, done, els, part, press, ready, run, say, shot, until
PARTS = ("once", "twice", "gives up")  # chromium.sh fails a walk of which one was never played
CAME = "This window stopped and opened again"

class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = b"<!doctype html><title>stays</title><body style='background:#208040'><p>stays</p>"
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def log_message(self, *a): pass
server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Page)
threading.Thread(target=server.serve_forever, daemon=True).start()
ready()

def seen():
    """What is on screen; nothing in the moment without an interface."""
    try: return els()
    except ValueError: return []
def words(): return " | ".join(x for e in seen() for x in (e.get("name"), e.get("text")) if x)
def log():
    with open(f"{run}/root/hub.log") as f: return f.read()
def tab(): return next(t for t in call("browser-native.tabs")["tabs"] if t["active"])
def rows(): return sorted(e["key"] for e in seen() if e["part"] == "sidebar" and e["key"].startswith("tab-"))
def falls():
    """A fault, and how long until the window says that it is back."""
    from_ = time.time(); ask("fault")
    return until(15, lambda: CAME in words()) and time.time() - from_

call("browser.open", {"url": f"http://127.0.0.1:{server.server_port}/", "newTab": True}); until(10, lambda: "stays" in tab()["title"])
was, stood = tab()["id"], until(10, rows)
took = falls(); say(bool(took), f"the window is back and says so ({took or 0:.1f}s): {words()[-160:]}")
say("made again. trap: " in log(), f"the log tells of it: {[l for l in log().splitlines() if 'trap' in l][-1:]}")
say(tab()["id"] == was and bool(until(10, lambda: rows() == stood)), f"the page and its row are the same: {rows()} {stood}"); shot("back")
ask("key cmd t"); say(bool(until(10, lambda: "Kind of tab" in words())), f"and it hears keys: {words()[:160]}"); ask("key - esc")
part("once")
took = falls(); say(bool(until(10, lambda: "so it opened here" in words())), f"the second in a row says why it opened here: {words()[-200:]}"); shot("stays")
part("twice")
ask("fault")
said = until(15, lambda: (s := ask("float-says")) and "keeps stopping" in s and s); say(bool(said), f"the third asks: {said}")
say("bounds_check in host:host.shell_step" in log(), "and the log has where it was")
ask("float-press Try Again"); say(bool(until(15, lambda: CAME in words())), "and Try Again brings it back"); shot("again")
part("gives up")
done()
