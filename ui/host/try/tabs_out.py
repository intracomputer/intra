#!/usr/bin/env python3
"""tabs_out.py <run> <pid>: a walk for chromium.sh (TRY=tabs_out.py). Tab goes through a page and out of it to our header, round our window and
into the page again, and with Shift the other way, as in Chrome (#2927). A page that has a use for Tab keeps it."""
import http.server, json, os, sys, threading, time, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from app import ask, call, done, part, ready, say, shot, until
PARTS = ("fields", "nothing in it", "a frame", "an editor")  # chromium.sh fails a walk of which one was never played
SAYS = "<script>setInterval(() => fetch('/says?' + new URLSearchParams({ on: document.hasFocus() ? document.activeElement?.id || '' : '-' }), { method: 'POST' }), 60)</script>"
PAGES = {
    "fields": "<input id=first><p><a id=link href=/fields>a link</a><p><input id=last>",
    "nothing": "<p>words",
    "frame": "<input id=first><iframe id=frame src=http://inner.test/></iframe><input id=last>",
    "inner": "<input id=within>",
    "editor": "<input id=first><textarea id=code onkeydown=\"if (event.key == 'Tab') { event.preventDefault(); this.value += event.shiftKey ? '<' : '>' }\"></textarea>",
}
on = {}
class Pages(http.server.BaseHTTPRequestHandler):
    def name(self): return self.headers.get("Host", "").removesuffix(".test")
    def do_GET(self):
        if self.name() not in PAGES: return self.send_error(404)
        page = f"<!doctype html><title>{self.name()}</title>{PAGES[self.name()]}{SAYS}".encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_POST(self):
        on[self.name()] = urllib.parse.parse_qs(urllib.parse.urlsplit(self.path).query, keep_blank_values=True)["on"][0]; self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def ours(): return json.loads(ask("see")[3:])["screen"]["focus"]
def where(page):
    """What has the keyboard: a thing of ours by its name, or the page's by its id."""
    now = ours()
    return f"page:{on.get(page, '')}" if now == "the page" else now
def tab(page, back=False):
    was = where(page); ask("key shift tab" if back else "key - tab"); until(1.5, lambda: where(page) != was); time.sleep(0.15)
    return where(page)
def opened(page, **how):
    call("browser.open", {"url": f"http://{page}.test/", "newTab": True, **how}); say(bool(until(15, lambda: page in on)), f"{page} is on screen"); time.sleep(0.6)
def goes(page, back=False, cap=60):
    """The stops from where the keyboard is until it is there again."""
    # A page nobody pressed in has the keyboard and no stop of its own yet: no round comes back to that.
    first = tab(page, back) if where(page) == "page:" else where(page)
    stops = [first]
    while len(stops) < cap:
        now = tab(page, back)
        if now == first: break
        stops.append(now)
    return stops

def own(stops, start):
    """The page's stops in a round, which may have begun at any of them."""
    mine = [s for s in stops if s.startswith("page:") and s != "page:"]
    return mine[mine.index(start):] + mine[:mine.index(start)] if start in mine else mine

opened("fields")
stops = goes("fields"); print("round:", stops)
mine = own(stops, "page:first")
say(mine == ["page:first", "page:link", "page:last"], f"the page's three stops, each once and in order: {mine}")
say(any(not s.startswith("page:") for s in stops), "and the window's own between its last and its first")
back = goes("fields", True); print("back:", back)
say(own(back, "page:last") == ["page:last", "page:link", "page:first"], "with Shift the same the other way")
shot("fields"); part("fields")

opened("nothing")
stops = goes("nothing"); print("nothing:", stops)
say(len(stops) > 2, "a page with nothing to stop at lets Tab go on to the window"); part("nothing in it")

opened("frame")
stops = goes("frame"); print("frame:", stops, on.get("inner"))
say([s for s in stops if s in ("page:first", "page:last")] == ["page:first", "page:last"], "past a frame and out"); part("a frame")

opened("editor")
while where("editor") != "page:code": tab("editor")
for _ in range(3): ask("key - tab")
ask("key shift tab"); time.sleep(0.5)
say(where("editor") == "page:code", f"a page that uses Tab keeps it: {where('editor')}"); part("an editor")
done()
