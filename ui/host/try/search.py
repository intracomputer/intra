#!/usr/bin/env python3
"""search.py <run> <pid>: a walk for chromium.sh (TRY=search.py) beside the app. It makes chats in three projects, open
tabs and bookmarks, then uses the sidebar's search as a person does, looks at a list longer than the window, and takes the
pictures. Every site is this file's own server, which the browser has as its proxy: nothing here reaches the network. Exits 1
when something failed."""
import atexit, http.server, json, os, shutil, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, part, ready, until
PARTS = ("the search", "many")  # chromium.sh fails a walk of which one was never played
run, pid = sys.argv[1], int(sys.argv[2])
out = os.environ["TRY_OUT"]
bad = 0
def keep_logs():
    for d, _, fs in os.walk(run):
        for f in fs:
            if f.endswith(".log") and "/prof" not in d: shutil.copy(os.path.join(d, f), out)
atexit.register(keep_logs)

def say(ok, what, got=""):
    global bad
    bad += not ok
    print(("ok   " if ok else "FAIL ") + what + ("" if ok else f"\n     {str(got)[:1500]}"), flush=True)

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "").split(".")[0]
        body = f"<!doctype html><title>{host.replace('-', ' ').capitalize()}</title><body style='margin:0;background:#fff;font:20px system-ui'><div style='height:260px;background:linear-gradient(90deg,#ffe14d,#ff7a59,#4dc3ff)'></div><h1 style='margin:40px'>{host.replace('-', ' ').capitalize()}</h1>".encode()
        self.send_response(200 if self.path.endswith("/") else 404)
        self.send_header("Content-Type", "text/html; charset=utf-8"); self.send_header("Content-Length", str(len(body))); self.end_headers()
        self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http
    def log_message(self, *a): pass

threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

ready()
def things():
    """What a screen reader is told of the sidebar and of what is over the page."""
    said = ask("see")
    return [t for t in json.loads(said[3:])["screen"]["els"] if t["part"] in ("sidebar", "over the page")] if said.startswith("ok ") else []
words_of = lambda: [f"{t['name']} {t['text']}" for t in things()]
shown = lambda words: any(words in w for w in words_of())
def there(words, what): say(bool(until(5, lambda: shown(words))), what, words_of())
def gone(words, what): say(bool(until(5, lambda: not shown(words))), what, words_of())
def click(key):
    t = until(5, lambda: next((t for t in things() if t["key"] == key), None))
    if not t: return say(False, f"{key} is there to press", [t["key"] for t in things()])
    x, y, w, h = t["at"]
    at = f"{x + w // 2} {y + h // 2}"
    ask(f"move {at}"); time.sleep(0.2); ask(f"click {at}"); time.sleep(0.4)
def shot(name):
    time.sleep(1.2)  # macOS takes a frame late for a window nobody sees, and can hold one back until a picture is taken
    ask(f"shot {out}/{name}-first.png"); time.sleep(0.5)
    took = ask(f"shot {out}/{name}.png 2x")
    if os.path.exists(f"{out}/{name}-first.png"): os.unlink(f"{out}/{name}-first.png")
    if took.startswith("err"): say(False, f"a picture of {name}", took)
def mode(m): call("theme.set", {"theme": None, "mode": m}); time.sleep(0.8)

until(20, lambda: call("browser.settings-set", {"suggestEnabled": False}, soft=True))
folders = {}
for name in ("atlas", "harbour", "lantern"):
    folders[name] = f"{run}/home/{name}"; os.makedirs(folders[name], exist_ok=True)
def start(title, folder, text="/say Done."):
    got = call("threads.start", {"provider": "mock", "cwd": folders[folder], "title": title, "text": text})
    return got.get("threadId") or got.get("id") or got["thread"]["id"]
chats = {t: start(t, f, x) for t, f, x in (
    ("Draw the tide chart", "atlas", "/say Done."), ("Name the colours of the tide", "atlas", "/say Done."), ("Tie the knots", "harbour", "/say Done."),
    ("Which harbour first", "harbour", "/ask x"), ("Light the lantern", "lantern", "/wait"), ("Old tide notes", "lantern", "/say Done."), ("Pack the maps", "atlas", "/say Done."))}
until(15, lambda: shown("Pack the maps"))
time.sleep(1.5)
for t in ("Old tide notes", "Pack the maps"): call("threads.archive", {"threadId": chats[t], "archived": True})
for site in ("tide-tables", "bird-calls", "river-levels"): call("browser.open", {"url": f"http://{site}.test/", "newTab": True})
for title, url in (("Tide almanac", "http://almanac.test/"), ("Paper sizes", "http://paper.test/")): call("browser.bookmark-add", {"title": title, "url": url})
there("River levels", "the made-up tabs are in the sidebar")
gone("Pack the maps", "an archived chat leaves the list")
shot("00-sidebar")

def box(key): return next((t["at"] for t in things() if t["key"] == key), None)
def seek():
    """Its glass is pressed first when it is shut, as a person does."""
    if not box("side-find-input"): click("side-find-input-box")
    until(5, lambda: box("side-find-input")); click("side-find-input")

# The search, over a bright page.
shut = box("side-find-input-box")
say(bool(shut) and shut[2] == shut[3] and not box("side-find-input"), "the search is only its glass", shut)
seek()
ask("type tide")
there("Old tide notes", "an archived chat is found")
for words in ("Draw the tide chart", "Tide tables", "Tide almanac"): there(words, f"{words} is found")
gone("River levels", "what does not match is not there")
shot("01-search-dark-bright-page")
tabs = len(call("browser.tabs", {"private": True})["tabs"])
ask("key - esc"); ask("type tables"); time.sleep(0.4); ask("key - enter")
there("River levels", "opening one brings the sidebar back")
now = call("browser.tabs", {"private": True})["tabs"]
say(len(now) == tabs and any(t["active"] and "tide-tables" in t["url"] for t in now), "the open tab is shown, not opened again", now)

seek(); ask("type harbour"); there("Tie the knots", "a chat is found by its project"); shot("02-search-by-project")
ask("key - esc"); there("River levels", "Escape brings the sidebar back")
seek(); ask("type zzzz"); there("Nothing found", "nothing found is said"); shot("03-nothing-found")
ask("key - esc"); gone("Nothing found", "Escape empties it")

mode("light"); shot("04-sidebar-light"); seek(); ask("type tide"); there("Old tide notes", "the search in light"); shot("05-search-light")
ask("key - esc"); time.sleep(0.3)
part("the search")
# Many: 40 chats of 12 folders stand in the one open list, and one that is found is shown where it stands.
LONG = "a-project-with-a-name-far-longer-than-any-row-of-the-sidebar-has-room-for"
more = [LONG] + [f"place-{n}" for n in range(1, 9)]
for name in more: folders[name] = f"{run}/home/{name}"; os.makedirs(folders[name], exist_ok=True)
for n in range(40 - len(chats)): start(f"Errand {n + 1}", more[n % len(more)])
until(30, lambda: len(call("threads.list")["threads"]) >= 40)
mode("dark"); there("River levels", "the list begins where it did"); shot("06-many")
x, y, w, h = box("new-tab"); ask(f"move {x + w / 2} {y + h / 2}"); ask(f"wheel {x + w / 2} {y + h / 2} -300"); there("Errand 33", "its end is reached"); shot("07-many-at-the-end")
wide = [t for t in things() if t["part"] == "sidebar" and t["key"].startswith("thread-") and t["at"][0] + t["at"][2] > x + w + 1]
say(not wide, "a long project's name makes no row wider than the sidebar", wide)
seek(); ask("type " + LONG[:20]); there("Errand 1", "the long project's chats are found by its name"); shot("08-long-project")

print("failed" if bad else "all well", flush=True)
part("many")
sys.exit(1 if bad else 0)
