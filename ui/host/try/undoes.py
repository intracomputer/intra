#!/usr/bin/env python3
"""undoes.py <run> <pid>: a walk for chromium.sh (TRY=undoes.py). What the person deletes is told by our toast, once, and its Undo brings the same back
(#2842): a bookmark by Remove in the browser's own bubble; and in our history a page, and a whole day. Exits 1 when something failed."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, els, middle, part, press, ready, say, shot, until
PARTS = ("the bubble", "history")  # chromium.sh fails a walk of which one was never played
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        page = f"<!doctype html><title>{host[:-5]}</title><p>{host}".encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
native = lambda verb, **given: call(f"browser-native.{verb}", given)
def tree(): return {f["title"]: [b["title"] for b in f["items"]] for f in native("bookmarks")["folders"] if f["items"]}
def toast(): return [e["name"] for e in els() if e["name"].startswith("Deleted ")]
def tabs(): return native("tabs")["tabs"]
def opens(name): call("browser.open", {"url": f"http://{name}.test/", "newTab": True}); until(10, lambda: any(t["title"] == name for t in tabs())); time.sleep(0.8)
def past(): return sorted(r["title"] for r in native("history-query", query="", limit=100)["rows"])
def told(what, left, says):
    """It is gone, and one toast of ours says what it was."""
    good = until(6, lambda: tree() == left and toast() == [says]); say(bool(good), f"{what}: {tree()}, {toast()}"); return good

# --- the bubble
opens("bay"); ask("key cmd d"); until(5, lambda: tree()); time.sleep(1.2)
ask("float-press Remove"); told("Remove in the browser's bubble", {}, "Deleted “bay”"); shot("bubble")
press("Undo"); say(bool(until(5, lambda: list(tree().values()) == [["bay"]])), f"its Undo brings it back, once: {tree()}"); part("the bubble")

# --- our history: a page by its row's menu, and a day by its button, which stands there with the pointer over the day
for name in ("harbour", "inlet", "jetty"): opens(name)
was = past(); ask("key cmd y"); find = lambda name: next((e["key"] for e in els() if e["name"] == name and e["key"].startswith("history-row-") and e["key"].endswith("-row")), None)
got = until(8, lambda: find("inlet"))
if not got: sys.exit(f"the history does not list the pages: {[e['key'] for e in els()]}")
press(got, how="rclick"); time.sleep(0.5); press("Delete from history")
say(bool(until(6, lambda: past() == [n for n in was if n != "inlet"] and toast())), f"a page's own menu deletes it alone, and it is told: {past()}, {toast()}"); shot("history")
press("Undo"); say(bool(until(6, lambda: past() == was)), f"Undo brings it back, once: {past()}"); time.sleep(1.5)
day = next(e["key"] for e in els() if e["key"].endswith("-day-label")); x, y = middle(day); ask(f"move {x} {y}"); time.sleep(0.4)
press(day.removesuffix("label") + "delete"); say(bool(until(6, lambda: not past() and toast())), f"a day goes whole, and it is told: {past()}, {toast()}"); shot("day")
press("Undo"); say(bool(until(6, lambda: past() == was)), f"Undo brings the day back, each page once: {past()}")
part("history"); done()
