#!/usr/bin/env python3
"""quits.py <run> <pid>: a walk for chromium.sh (TRY=quits.py). A site signs the person in, a page is opened, and Cmd-Q comes at once: the
app is gone soon, and started again both are there. On a Mac as busy as this one often is, Chromium's quit hung until its watchdog
ended it, 11 s later (#2949). Every site is this file's own server, which the browser has as its proxy."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, gone, part, ready, run, say, until
PARTS = ("quit", "started again")  # chromium.sh fails a walk of which one was never played

came = {}  # the cookies each site was sent
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host, page = self.headers.get("Host", ""), b"<!doctype html><title>a page</title>"
        came.setdefault(host, []).append(self.headers.get("Cookie") or "")
        self.send_response(200 if host.endswith(".test") else 404); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page)))
        if host == "signin.test" and "WALK_AGAIN" not in os.environ: self.send_header("Set-Cookie", "who=me; Max-Age=86400; Path=/")
        self.end_headers(); self.wfile.write(page)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
def open_(host):
    call("browser.open", {"url": f"http://{host}/", "newTab": True}); return until(20, lambda: came.get(host))
if "WALK_AGAIN" in os.environ:
    there = until(15, lambda: [t["url"] for t in call("browser.tabs")["tabs"] if "last.test" in t["url"]])
    say(there, f"the page opened last is there again: {there or call('browser.tabs')}")
    had = open_("signin.test"); say(had and "who=me" in had[0], f"the site still knows the person: it was sent {had}")
    part("started again"); done()
open_("signin.test"); time.sleep(1); open_("last.test"); time.sleep(3)
began = time.time()
try: ask("key cmd q")
except OSError: pass
left = until(25, gone); took = time.time() - began
cut = [l for l in open(run + "/browser.log", errors="replace") if "watchdog expired" in l]
say(left and took < 5 and not cut, f"the app is gone {took:.1f} s after Command Q, {'cut off by its watchdog' if cut else 'by itself'}")
part("quit"); done()
