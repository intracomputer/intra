#!/usr/bin/env python3
"""lists.py <run> <pid>: a second walk for chromium.sh (TRY=lists.py), run by walk.sh beside the app. It fills this run's
own profile with made-up sites and asks the real browser what the screens ask: the icon of every list's rows (#2520), an
import while another's icons still come, and where an address goes from a tab that keeps its site (158). Then it takes
the pictures a person would see. Every site is this file's own server, which the browser has as its proxy: nothing here
reaches the network. Exits 1 when something failed."""
import glob, http.server, json, os, shutil, sqlite3, struct, sys, threading, time, zlib
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at as on_screen, attempt, call, done, els, out, part, press, ready, run, say, shot, until
PARTS = ("icons", "a download", "the private window", "tabs that keep their site", "the history cleared")  # chromium.sh fails a walk of which one was never played
def png(rgb, size=32):
    row = b"\0" + bytes(rgb) * size
    part = lambda k, d: struct.pack(">I", len(d)) + k + d + struct.pack(">I", zlib.crc32(k + d))
    return b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)) + part(b"IDAT", zlib.compress(row * size)) + part(b"IEND", b"")

COLORS = {"past": (90, 20, 60), "kept": (200, 200, 40), "exact": (230, 60, 60), "deep": (40, 160, 80), "landed": (60, 90, 230), "private": (200, 40, 200), "files": (240, 160, 20), "brought": (20, 180, 190), "early": (120, 80, 200)}

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.path = "/" + self.path.split("/", 3)[3] if self.path.startswith("http://") else self.path  # as a proxy is asked
        host = self.headers.get("Host", "").split(".")[0]
        if self.path == "/icon.png" and host in COLORS:
            return self.give(200, "image/png", png(COLORS[host]))
        if host == "moved":
            self.send_response(302); self.send_header("Location", f"http://landed.test/to"); self.send_header("Content-Length", "0"); self.end_headers(); return
        if self.path == "/get.bin":
            return self.give(200, "application/octet-stream", b"x" * 2048, [("Content-Disposition", "attachment; filename=tides.bin")])
        if self.path == "/favicon.ico" or (self.path == "/icon.png"):
            return self.give(404, "text/plain", b"")
        link = '<link rel="icon" type="image/png" href="/icon.png">' if host in COLORS else ""
        return self.give(200, "text/html; charset=utf-8", f"<!doctype html><title>{host.capitalize()} tide page</title>{link}<h1>{host}</h1>".encode())
    def give(self, code, kind, body, more=()):
        self.send_response(code); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body)))
        for k, v in more: self.send_header(k, v)
        self.end_headers(); self.wfile.write(body)
    def log_message(self, *a): pass

    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http

PORT = int(os.environ["TRY_PORT"])
pages = http.server.ThreadingHTTPServer(("127.0.0.1", PORT), Pages)
other = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pages)
for server in (pages, other): threading.Thread(target=server.serve_forever, daemon=True).start()
# No port: Chromium looks for a host's icon among the pages at its usual port only.
at = lambda host, path="/": f"http://{host}.test{path}"
web = lambda host, path="/": f"http://{host}{path}"

# Another browser to import from: one bookmark and its icon. First of all: Browser looks once, as it starts.
src = f"{run}/home/Library/Application Support/Google/Chrome/Default"
def favicons(d, page, host):
    os.makedirs(d, exist_ok=True)
    f = sqlite3.connect(d + "/Favicons")
    f.executescript("""CREATE TABLE meta(key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR);
      INSERT INTO meta VALUES('version','8'),('last_compatible_version','8');
      CREATE TABLE favicons(id INTEGER PRIMARY KEY,url LONGVARCHAR NOT NULL,icon_type INTEGER DEFAULT 1);
      CREATE TABLE favicon_bitmaps(id INTEGER PRIMARY KEY,icon_id INTEGER NOT NULL,last_updated INTEGER DEFAULT 0,image_data BLOB,width INTEGER DEFAULT 0,height INTEGER DEFAULT 0,last_requested INTEGER DEFAULT 0);
      CREATE TABLE icon_mapping(id INTEGER PRIMARY KEY,page_url LONGVARCHAR NOT NULL,icon_id INTEGER,page_url_type INTEGER DEFAULT 0);""")
    f.execute("INSERT INTO favicons VALUES(1,?,1)", (page + "icon.png",))
    f.execute("INSERT INTO favicon_bitmaps VALUES(1,1,13380000000000000,?,32,32,0)", (png(COLORS[host]),))
    f.execute("INSERT INTO icon_mapping(id,page_url,icon_id) VALUES(1,?,1)", (page,))
    f.commit(); f.close()
brought = "https://brought.invalid/"
def bookmarks(d, title, url):
    os.makedirs(d, exist_ok=True)
    folder = lambda name, *all: {"type": "folder", "name": name, "children": list(all)}
    mark = {"type": "url", "name": title, "url": url, "date_added": "13380000000000000"}
    with open(d + "/Bookmarks", "w") as file: json.dump({"roots": {"bookmark_bar": folder("Bar", mark), "other": folder("Other"), "synced": folder("Mobile")}}, file)
bookmarks(src, "Brought tide page", brought)
# Another one waits in the same list. The app reads which there are as it starts.
bookmarks(f"{run}/home/Library/Application Support/Vivaldi/Default", "Second", "https://second.invalid/")
favicons(src, brought, "brought")
# A second one, read by Browser's program alone: history and its icon, no bookmark. Last visited three years ago.
past, years = "https://past.invalid/deep", 3 * 365 * 86400
past_src = f"{run}/home/Library/Application Support/Aside/User Data/Default"
favicons(past_src, past, "past")
h = sqlite3.connect(past_src + "/History")
h.execute("CREATE TABLE urls(id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER, typed_count INTEGER, last_visit_time INTEGER, hidden INTEGER DEFAULT 0)")
h.execute("INSERT INTO urls VALUES(1,?,'Água past page',9,0,?,0)", (past, int((time.time() - years + 11644473600) * 1e6)))
h.commit(); h.close()

ready()

def icon_files():
    return {os.path.join(d, f) for d, _, fs in os.walk(run) if d.endswith("IntraFavicons") for f in fs}

def color(path):
    """The first pixel of a PNG this browser wrote (8-bit RGB or RGBA, any filter on row 0)."""
    b = open(path, "rb").read(); i, data, kind = 8, b"", 0
    while i < len(b):
        n, k = struct.unpack(">I4s", b[i:i + 8])
        if k == b"IHDR": kind = b[i + 17]
        if k == b"IDAT": data += b[i + 8:i + 8 + n]
        i += 12 + n
    return tuple(zlib.decompress(data)[1:4])

def icon_colors(): return {color(f) for f in icon_files() if f.endswith(".png")}

def stored(name, sql):
    """What Chromium's own file says, from a copy: it keeps the file locked."""
    file, = [p for p in glob.glob(f"{run}/**/Default/{name}", recursive=True) if not p.startswith(f"{run}/home/")]
    for end in ("", "-journal", "-wal"):
        if os.path.exists(file + end): shutil.copy(file + end, f"{run}/copy-{name}{end}")
        elif os.path.exists(f"{run}/copy-{name}{end}"): os.remove(f"{run}/copy-{name}{end}")
    d = sqlite3.connect(f"{run}/copy-{name}")
    try: return d.execute(sql).fetchall()
    finally: d.close()

def rows(v, got=None):
    got = {} if got is None else got
    if isinstance(v, dict):
        if isinstance(v.get("url"), str): got[v["url"]] = v.get("favicon") or ""
        for x in v.values(): rows(x, got)
    elif isinstance(v, list):
        for x in v: rows(x, got)
    return got

def shows(where, got, url, host):
    path = got.get(url)
    ok = path is not None and ((path and os.path.exists(path) and color(path) == COLORS[host]) if host else path == "")
    say(bool(ok), f"{where}: {url} has {'the icon of ' + host if host else 'no icon'}" + ("" if ok else f" (got {path!r})"))

def tabs(): return call("browser.tabs", {"private": True})["tabs"]
def visit(url, title, icon=True):
    call("browser.open", {"url": url, "newTab": True})
    t = until(15, lambda: next((t for t in tabs() if t["title"] == title and (t.get("favicon") or not icon)), None))
    if not t: say(False, f"{url} opened as {title}: {[(t['url'], t['title'], t.get('favicon')) for t in tabs()]}"); return
    time.sleep(0.4)
    call("browser.close", {"tabs": [t["id"]]})

visit(at("exact", "/page"), "Exact tide page")
visit(at("deep", "/a/b"), "Deep tide page")
visit(at("moved", "/from"), "Landed tide page")
visit(at("plain", "/none"), "Plain tide page", icon=False)

def tools(): press("More"); press("Tools…"); until(5, lambda: on_screen("Close tools"))
def bring(source):
    """The person presses Import in the Tools sheet. What its row says once the button gave way to it."""
    press(f"tools-import-go-{source}:Default")
    if not until(30, lambda: not on_screen(f"tools-import-go-{source}:Default")): say(False, f"{source} is brought over: {[e['name'] for e in els()]}")
    all = els(); start = next(i for i, e in enumerate(all) if e["key"] == f"tools-import-{source}:Default")
    ends = (i for i, e in enumerate(all) if i > start and (e["key"] == "sidebar-toggle" or e["key"].startswith("tools-import-") and f"{source}:" not in e["key"]))
    return [e["name"] for e in all[start:next(ends, len(all))]]

# Brought over from another browser, icon and all.
tools(); bring("chrome")
marked = lambda: rows(call("browser.bookmark-tree"))
until(15, lambda: marked().get(brought))
shows("bookmarks, brought over", marked(), brought, "brought")

# There is one history (#2535): what is imported is in every list that reads it, with its icon, however old.
found = lambda q: rows(call("browser.history-query", {"query": q, "private": True}))
bring("aside"); press("Close tools")
until(15, lambda: found("água").get(past))
shows("history, imported", found("água"), past, "past")
shows("omnibox, imported", rows(call("browser.omnibox", {"query": "água past"})), past, "past")
tools(); again = bring("aside"); press("Close tools")
say(any("Nothing new" in w for w in again) and len(found("past.invalid")) == 1, f"imported again, it is there once: {again}")
call("browser.history-delete", {"url": past})
say(past not in found("") and past not in rows(call("browser.omnibox", {"query": "past"})), "deleted in History, it is in no list")
say(bool(until(10, lambda: COLORS["past"] not in icon_colors())), "nor is its icon's file left")

# The list an earlier Browser kept beside it goes into it once, old pages too, and the file goes.
old = f"{run}/root/browser/data/history.json"
def kept_page(i): return f"https://kept{i}.invalid/{i}"
entry = lambda i: {"url": kept_page(i), "title": f"Kept page {i}", "visitedAtMs": int((time.time() - years) * 1000) + i, "visits": 2}
with open(old + ".tmp", "w") as file: json.dump({"entries": [entry(i) for i in range(5000)]}, file)
os.rename(old + ".tmp", old)
call("browser.omnibox", {"query": ""})
say(bool(until(30, lambda: not os.path.exists(old))), "the old list went")
got = stored("History", "SELECT count(*), count(DISTINCT url), sum(visit_count) FROM urls WHERE url LIKE 'https://kept%'")[0]
say(got == (5000, 5000, 10000), f"its 5,000 pages are in Chromium's history on the disk, each once: {got}")
newest = call("browser.history-query", {"query": "kept", "limit": 3})["rows"]
say([r["url"] for r in newest] == [kept_page(i) for i in (4999, 4998, 4997)], f"with their old times: {newest}")
older = call("browser.history-query", {"query": "kept", "limit": 2, "beforeMs": newest[-1]["visitedAtMs"]})["rows"]
say([r["url"] for r in older] == [kept_page(i) for i in (4996, 4995)], "and the window before them")
say(not any("kept" in u for u in rows(call("browser.top-sites", {"limit": 12, "private": True}))), "old pages are none of New Tab's sites")

# Bookmarks of pages no tab ever showed: a bare host, the address before a redirect, a page with no icon.
for title, url in (("Bare", at("deep")), ("Before the redirect", at("moved", "/from")), ("Plain", at("plain"))):
    call("browser.bookmark-add", {"title": title, "url": url})
until(8, lambda: marked().get(at("deep")) and marked().get(at("moved", "/from")))
got = marked()
shows("bookmarks, a bare host", got, at("deep"), "deep")
shows("bookmarks, before a redirect", got, at("moved", "/from"), "landed")
shows("bookmarks, no icon", got, at("plain"), "")

got = rows(call("browser.history-query", {"private": True}))
shows("history", got, at("exact", "/page"), "exact"); shows("history", got, at("landed", "/to"), "landed"); shows("history", got, at("plain", "/none"), "")
got = rows(call("browser.autocomplete", {"query": "exact", "private": True})); shows("suggestions", got, at("exact", "/page"), "exact")
call("browser.top-sites-add", {"url": at("deep")})
got = rows(call("browser.top-sites", {"limit": 12, "private": True})); shows("New tab's sites", got, at("deep"), "deep")

part("icons")
# A download, from the page it came from.
visit(at("files", "/list"), "Files tide page")
call("browser.open", {"url": at("files", "/get.bin"), "newTab": True})
line = until(15, lambda: next((d for d in call("browser.downloads")["downloads"] if "get.bin" in d["url"]), None))
time.sleep(0.5)
shows("downloads", rows(call("browser.downloads")), at("files", "/get.bin"), "files")

part("a download")
# What a person sees. Before the profiles change: a window that went and came back gives no picture here.
ask("key ctrl 1"); time.sleep(0.8)
ask("key cmd y"); time.sleep(1.2); shot("history"); ask("key - esc"); time.sleep(0.5)
ask("key cmd t"); time.sleep(1); shot("newtab"); ask("type tide"); time.sleep(1.5); shot("suggestions"); ask("key - esc"); time.sleep(0.5)
ask("key cmd k"); time.sleep(0.6); ask("type Downloads"); time.sleep(0.8); ask("key - enter"); time.sleep(1); shot("downloads")

# A page a tab showed, deleted: the tab's own copy of its icon goes too, and a bookmark's of another site stays.
call("browser.history-delete", {"url": at("files", "/list")})
say(bool(until(10, lambda: COLORS["files"] not in icon_colors())), "a visited page deleted leaves no icon file")
until(10, lambda: marked().get(at("deep")) and os.path.exists(marked()[at("deep")]))
shows("bookmarks, after a page was deleted", marked(), at("deep"), "deep")

# The private window: its page's icon is nowhere on the disk, nor anything it asked for.
before = icon_files()
call("browser.open", {"url": at("private", "/secret"), "newTab": True, "profile": "private", "private": True})
t = until(15, lambda: next((t for t in tabs() if t["title"] == "Private tide page"), None))
say(bool(t), "the private page opened")
time.sleep(1)
attempt("browser.autocomplete", {"query": "private", "profile": "private", "private": True})
got = rows(call("browser.history-query", {"profile": "private", "private": True}))
call("browser.omnibox", {"query": "", "profile": "private", "private": True})
time.sleep(1)
say(icon_files() == before, f"the private window wrote no icon ({len(before)} files before, {len(icon_files())} after)")
say(not any("private.test" in u for u in rows(call("browser.history-query"))), "the private page is in no history")
if t: call("browser.close", {"tabs": [t["id"]], "private": True}, soft=True)
time.sleep(0.5)

# An import a person starts while the icons of the one before still come is not refused for it.
tools(); bring("chrome"); bring("vivaldi"); press("Close tools")
say(bool(until(10, lambda: "https://second.invalid/" in marked())), "an import started while another's icons come ends as it does")

part("the private window")
# A tab that keeps its site. `opened`: where browser.open puts a tab beside it, which is where another site's goes.
def tab_of(id): return next((t for t in tabs() if t["id"] == id), None)
def place(t): return (t["window"], t["index"], t["active"], t["pinned"])
def keeps(kind, start, to, stays, lands=None, profile="work"):
    lands = lands or to
    t = call("browser.open", {"url": start, "newTab": True, "profile": profile, "private": True})["tab"]["id"]
    call("browser.pin", {"tabs": [t], "private": True}) if kind == "pinned" else call("browser-native.keep-site", {"tab": t, "keep": True, "private": True})
    at_start = lambda: tab_of(t)["url"] == start and not tab_of(t)["loading"]
    until(5, lambda: at_start() and not time.sleep(0.2) and at_start())
    probe = call("browser.open", {"url": "about:blank", "newTab": True, "beside": t, "profile": profile, "private": True})["tab"]["id"]
    opened = place(tab_of(probe))
    call("browser.close", {"tabs": [probe], "private": True}); until(5, lambda: not tab_of(probe))
    call("browser-native.activate", {"tab": t, "private": True})
    was, before = place(tab_of(t)), {x["id"] for x in tabs()}
    got = call("browser-native.navigate", {"tab": t, "kind": "url", "url": to, "keepSite": True, "private": True})["tab"]["id"]
    # It tries https first, and shows the old address for a moment when that fails.
    there_now = lambda: (n := tab_of(got)) and n["url"] == lands and not n["loading"]
    until(5, lambda: there_now() and not time.sleep(0.2) and there_now())
    new = [x for x in tabs() if x["id"] not in before]
    here, there = tab_of(t), tab_of(got)
    if stays: ok = got == t and not new and here["url"] == lands and place(here) == was
    else: ok = len(new) == 1 and new[0]["id"] == got and there["url"] == lands and place(there) == opened and here["url"] == start and place(here)[:2] == was[:2] and here["pinned"] == was[3]
    say(ok, f"{kind}: {start} to {to} {'stays in the tab' if stays else 'opens beside it'}" + ("" if ok else f": here {here and (here['url'], place(here))}, new {[(x['url'], place(x)) for x in new]}, browser.open's place {opened}"))
    for x in [t, *[x["id"] for x in new]]: call("browser.close", {"tabs": [x], "private": True})
    until(5, lambda: not tab_of(t))

for kind in ("pinned", "bookmark"):
    app = web("app.example.co.uk", "/home")
    keeps(kind, app, web("accounts.example.co.uk", "/signin"), True)
    keeps(kind, app, web("other.co.uk"), False)
    keeps(kind, app, "HTTP://ACCOUNTS.Example.CO.UK:80/up", True, web("accounts.example.co.uk", "/up"))
    keeps(kind, web("alice.github.io"), web("bob.github.io"), False)
    keeps(kind, web("10.0.0.1"), web("10.0.0.2"), False)
    keeps(kind, web("10.0.0.1"), web("0x0a.1", "/hex"), True, web("10.0.0.1", "/hex"))
    keeps(kind, f"http://localhost:{PORT}/", f"http://localhost:{other.server_port}/", True)
hold = call("browser.open", {"url": web("hold.example"), "newTab": True, "profile": "private", "private": True})["tab"]["id"]
keeps("bookmark", web("app.example.co.uk"), web("accounts.example.co.uk"), True, profile="private")
keeps("bookmark", web("app.example.co.uk"), web("other.co.uk"), False, profile="private")
say(not any("other.co.uk" in t["url"] for t in call("browser.tabs")["tabs"]), "the private window's tabs are nobody else's")
call("browser.close", {"tabs": [hold], "private": True})
time.sleep(0.5)

part("tabs that keep their site")
# Cleared, the history is empty, old pages and icons with it.
call("browser.history-forget", {"range": "all"})
call("browser-native.clear-data", {"confirmed": True, "range": "all", "kinds": ["history"]})
say(not found("") and not rows(call("browser.omnibox", {"query": "kept"})), "cleared, no page is left, however old")
mapped = lambda: {u for u, in stored("Favicons", "SELECT page_url FROM icon_mapping")}
until(15, lambda: at("exact", "/page") not in mapped())
say(not any("past" in u or "exact" in u for u in mapped()) and brought in mapped(), f"nor the icon of one; a bookmark's stays: {mapped()}")
say(bool(until(10, lambda: not icon_colors() & {COLORS["exact"], COLORS["files"]})), "nor an icon's file")
until(10, lambda: marked().get(brought) and os.path.exists(marked()[brought]))
shows("bookmarks, after history was cleared", marked(), brought, "brought")
# The same from the address field: a pinned tab, and an address of another site typed in it.
t = call("browser.open", {"url": web("app.example.co.uk"), "newTab": True})["tab"]["id"]
call("browser.pin", {"tabs": [t]}); time.sleep(0.8)
ask("key - esc"); ask("key ctrl 1"); call("browser-native.activate", {"tab": t}); time.sleep(0.6)
ask("key cmd l"); time.sleep(0.4); ask("type http://other.co.uk"); ask("key - enter")
new = until(8, lambda: next((x for x in tabs() if "other.co.uk" in x["url"]), None))
say(bool(new) and new["active"] and tab_of(t)["url"] == web("app.example.co.uk"), "another site typed in a pinned tab's address field opens beside it, and the pinned tab stays")
part("the history cleared")
done()
