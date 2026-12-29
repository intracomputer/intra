#!/usr/bin/env python3
"""icons.py <run> <pid>: a walk for chromium.sh (TRY=icons.py). A bookmark shows after a restart the icon it showed before (the owner,
2026-12-24: "I restarted and bookmarks lost favicon"). Five made-up ones: one that redirects, one that a press takes to another host
of its site, the same on a site with a port, one whose script sets the icon late, and one with none. Each is opened by its row. Then two
pages are opened by their address, the second is bookmarked with Cmd-D, and Cmd-Q comes at once: what is new must be there again too,
the first in the open list. The app is quit and started again, and the rows are looked at in the picture, not in what the hub says. Every site is this file's own
server, which the browser has as its proxy. It needs ffmpeg."""
import glob, http.server, os, shutil, sqlite3, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, gone, icon, icon_in, out, part, press, ready, run, say, seen, until
PARTS = ("opened", "started again")  # chromium.sh fails a walk of which one was never played

# Its name: the address saved, the host whose icon it shows, that icon's colours from the top.
MARKS = {
    "Moved": ("http://moved.test/start", "landed.test", "RB"),
    "Mail": ("http://mail.harbour.test/inbox", "login.harbour.test", "GR"),
    "Bench": ("http://bench.test:8099/", "bench.test:8099", "BR"),
    "Scripted": ("http://scripted.test/", "scripted.test", "BG"),
    "Plain": ("http://plain.test/", None, None),
    "late.test/": ("http://late.test/", "late.test", "GB"),
}
LATE, LOOSE = "late.test/", "loose.test/"
OLD = [name for name in MARKS if name != LATE]
SHOWN = {name: two for name, (_, _, two) in MARKS.items()} | {LOOSE: "RG"}
ICONS = {host: two for _, host, two in MARKS.values() if host} | {"loose.test": "RG"}
LINK = "<a href='%s' style='position:fixed;inset:0;font:40px sans-serif'>Go on</a>"
PAGES = {
    "landed.test/": "<link rel=icon href=/icon.png>",
    "mail.harbour.test/inbox": LINK % "http://login.harbour.test/in",
    "login.harbour.test/in": "<link rel=icon href=/icon.png>",
    "bench.test:8099/": LINK % "/login",
    "bench.test:8099/login": "<link rel=icon href=/icon.png>",
    "scripted.test/": "<script>setTimeout(() => { const l = document.createElement('link'); l.rel = 'icon'; l.href = '/icon.png'; document.head.append(l) }, 800)</script>",
    "plain.test/": "",
    "late.test/": "<link rel=icon href=/icon.png>",
    "loose.test/": "<link rel=icon href=/icon.png>",
}

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = "/" + self.path.split("/", 3)[3] if self.path.startswith("http://") else self.path  # as a proxy is asked
        host = self.headers.get("Host", "")
        if host == "moved.test": return self.give(302, "text/plain", b"", [("Location", "http://landed.test/")])
        if path == "/icon.png" and host in ICONS: return self.give(200, "image/png", icon(ICONS[host]))
        if host + path not in PAGES: return self.give(404, "text/plain", b"")
        self.give(200, "text/html; charset=utf-8", f"<!doctype html><title>{host}{path}</title>{PAGES[host + path]}".encode())
    def give(self, code, kind, body, more=()):
        self.send_response(code); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body)))
        for k, v in more: self.send_header(k, v)
        self.end_headers(); self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
again = "WALK_AGAIN" in os.environ
ready()

def items(): return {i["title"]: i for f in call("browser.bookmark-tree", {"private": True})["folders"] for i in f["items"]}
def row(name):
    if name == LOOSE:
        id = next((t["id"] for t in tabs() if LOOSE in t["url"]), None) or sys.exit(f"{name} is not open: {tabs()}")
        return f"tab-{id}"
    id = items()[name]["id"]
    return until(10, lambda: next((e["key"] for e in els() if e["key"].startswith("bookmark") and e["key"].endswith(id)), None)) or sys.exit(f"{name} has no row: {[e['key'] for e in els()]}")
def tabs(): return call("browser.tabs", {"private": True})["tabs"]

def look(when, rest, names):
    """The rows, until they are as they must be or `rest` seconds passed."""
    want = {name: SHOWN[name] for name in names}
    end, n = time.time() + rest, 0
    while True:
        n += 1; name = f"{'after' if again else 'before'}-{n}"
        picture = seen(name); got = {one: icon_in(picture, at(row(one))) for one in names}
        if got == want or time.time() > end: break
        os.remove(f"{out}/{name}.png"); time.sleep(1)
    for one in names:
        said = "" if one == LOOSE else f"; the list says {items()[one].get('favicon') or 'none'}"
        say(got[one] == want[one], f"{when}: {one} shows {got[one] or 'no icon'}, must show {want[one] or 'no icon'}{said}")

if again:
    say(sorted(items()) == sorted(MARKS), f"the bookmarks are there again: {sorted(items())}")
    open_now = until(10, lambda: any(LOOSE in t["url"] for t in tabs()))
    say(bool(open_now), f"the page that was open is open again: {[t['url'] for t in tabs()]}")
    look("after a restart", 30, [name for name in MARKS if name in items()] + ([LOOSE] if open_now else [])); part("started again"); done()

for name in OLD: call("browser.bookmark-add", {"title": name, "url": MARKS[name][0]})
until(10, lambda: sorted(items()) == sorted(OLD)); time.sleep(0.5)
for name in OLD:
    url, host, _ = MARKS[name]
    press(row(name))
    here = lambda: next((t for t in tabs() if t["active"] and not t["loading"]), {"url": "", "title": ""})
    if name in ("Mail", "Bench"):
        if not until(15, lambda: here()["url"] == url): say(False, f"{name} did not open: {here()['url']}")
        time.sleep(0.5); ask("move 800 400"); ask("click 800 400")
    there = until(15, lambda: (t := here()) and (host or "plain.test") in t["url"] and (not host or t.get("favicon")) and t)
    say(bool(there), f"{name}: its tab is at {here()['url']}{' and has its icon' if host else ''}")
look("open", 10, OLD)

def mapped():
    """The pages the browser's own store has an icon for, from a copy: it keeps the file locked."""
    file = next(p for p in glob.glob(f"{run}/**/Default/Favicons", recursive=True) if not p.startswith(f"{run}/home/"))
    for end in ("", "-journal", "-wal"):
        if os.path.exists(file + end): shutil.copy(file + end, f"{run}/copy-icons{end}")
    d = sqlite3.connect(f"{run}/copy-icons")
    try: return sorted({u for u, in d.execute("SELECT page_url FROM icon_mapping")})
    finally: d.close()
for name in (LOOSE, LATE):
    opened = time.time()
    ask("key cmd t"); ask(f"type http://{name}"); ask("key - enter")
    say(bool(until(15, lambda: next((t for t in tabs() if name in t["url"] and t.get("favicon")), None))), f"{name}: its tab has its icon")
ask("key cmd d"); say(bool(until(5, lambda: LATE in items())), "Cmd-D bookmarks it")
made = time.time()
ask("key cmd q"); print(f"     Cmd-Q came {time.time() - opened:.1f} s after the page was opened and {time.time() - made:.1f} s after its bookmark", flush=True)
say(bool(until(20, gone)), "Cmd-Q ends the app")
# Not a check of ours: which bookmarks the browser itself has nothing for is why the page is noted at all.
print(f"     the browser's store has an icon for {mapped()}", flush=True)
part("opened")
done()
