#!/usr/bin/env python3
"""windows.py <run> <pid>: a walk for chromium.sh (TRY=windows.py). A second window of the browser shows, lights, addresses and closes its own
pages, and never one of the first, where a person has words in a field all along; and the first does the same beside it. The site is this
file's own server, which the browser has as its proxy: each page says every 300 ms what is written in it and which load of it it is."""
import http.server, json, os, sys, threading, time, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, gone, into, part, press, ready, run, say, seen, shot, until
PARTS = ("the second window", "rows", "three windows", "the private window", "closed", "started again")  # chromium.sh fails a walk of which one was never played

PAGE = """<!doctype html><title>%s</title><textarea id=words style="position:fixed;inset:80px 40px auto;height:200px"></textarea><script>
const load = Math.random().toString(36).slice(2)
setInterval(() => fetch('/says?' + new URLSearchParams({ load, words: words.value }), { method: 'POST' }), 300)
</script>"""
pages = {}  # by its title: which load of it, what is written there, and when it last said so
class Pages(http.server.BaseHTTPRequestHandler):
    def name(self): return self.headers.get("Host", "").removesuffix(".test")
    def do_GET(self):
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        if self.name() == "slow": time.sleep(6)
        page = (PAGE % self.name()).encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_POST(self):
        said = urllib.parse.parse_qs(urllib.parse.urlsplit(self.path).query, keep_blank_values=True)
        pages[self.name()] = (said["load"][0], said["words"][0], time.time()); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def key(chord, rest=0.4): ask(f"key {chord}"); time.sleep(rest)
def tabs(): return call("browser-native.tabs")["tabs"]
def of(window): return [t for t in sorted(tabs(), key=lambda t: t["index"]) if t["window"] == window]
def named(window): return [t["url"].removeprefix("http://").removesuffix(".test/") for t in of(window)]
def front(window): return next((t["url"].removeprefix("http://").removesuffix(".test/") for t in of(window) if t["active"]), None)
def rows(): return [e for e in els() if e["part"] == "sidebar" and e["key"].startswith("tab-") and e["role"].lower() == "button" and e["key"][4:].isdigit()]
def lit(): return [e["name"] for e in rows() if "selected" in (e.get("state") or [])]
def go(name, chord="cmd l"):
    """Types an address once the field has the keyboard, which on a busy Mac takes longer than a person waits."""
    key(chord, 0.1); field = lambda: json.loads(ask("see")[3:])["screen"]["focus"]
    if not until(10, lambda: "Search or enter address" in field()): say(False, f"{chord} opens no field for {name}: {field()}")
    ask(f"type http://{name}.test/"); key("- enter")
def new_window():
    """Command N, and the driver goes on in the new window. The browser's own name for it."""
    before = {t["window"] for t in tabs()}; ask("menu New Window")
    name = until(10, lambda: next((t["window"] for t in tabs() if t["window"] not in before), None))
    if not name: sys.exit("no new window came")
    time.sleep(0.8); return name
def shut(window):
    """Its own Close Window, as with Shift-Command-W."""
    into(window); ask("key-window"); ask("menu Close Window"); say(bool(until(5, lambda: not of(window))), f"Close Window closes it with all its pages: {named(window)}"); ask("key-window"); time.sleep(0.8)

if "WALK_AGAIN" in os.environ:  # the same data, after the app was quit with two windows open
    kept = json.load(open(f"{run}/windows.json")); stands = lambda: sorted(named(w) for w in {t["window"] for t in tabs()})
    say(bool(until(15, lambda: stands() == kept)), f"both windows are back with their pages: {stands()}, before {kept}"); time.sleep(1.5)
    mine, theirs = sorted({t["window"] for t in tabs()}, key=lambda w: len(of(w)))
    for w in (mine, theirs):
        into(w); say(sorted(e["name"] for e in rows()) == sorted(named(w)) and lit() == [front(w)], f"each lists its own and lights the one it shows: {[e['name'] for e in rows()]}, lit {lit()}"); shot(f"again-{len(of(w))}")
    was = named(mine); go("quay"); say(bool(until(6, lambda: "quay" in named(theirs))) and named(mine) == was, f"an address is its own: {named(theirs)}, the other has {named(mine)}")
    n = len(of(theirs)); key("cmd w", 0.8); say(bool(until(5, lambda: len(of(theirs)) == n - 1)) and named(mine) == was, f"and Command W: {named(theirs)}, the other has {named(mine)}")
    part("started again"); done()

for n in ("harbour", "tide", "lantern"): call("browser.open", {"url": f"http://{n}.test/", "newTab": True})
if not until(20, lambda: all(n in pages for n in ("harbour", "tide", "lantern"))): sys.exit(f"the pages never came: {pages}")
one = tabs()[0]["window"]
for t in of(one):
    if ".test" not in t["url"]: call("browser.close", {"tabs": [t["id"]]}, soft=True)
until(5, lambda: named(one) == ["harbour", "tide", "lantern"])
press("tide"); time.sleep(0.6); ask("move 800 230"); ask("click 800 230"); ask("type low water at six")
if not until(5, lambda: pages["tide"][1] == "low water at six"): sys.exit(f"nothing can be written in the page: {pages['tide']}")
load, first = pages["tide"][0], named(one)

def whole(what, shows="tide"):
    """The first window has all its pages, the one it showed in front, and the words are there, on the page as it was loaded."""
    # A page nobody sees tells it once in a while.
    until(3, lambda: named(one) == first and front(one) == shows)
    good = named(one) == first and front(one) == shows and pages["tide"][:2] == (load, "low water at six")
    say(good, f"{what}: the first window is as it was" if good else f"{what}: the first window has {named(one)}, {front(one)} in front, and the page with words {pages['tide'][:2]}")
    return good

# Asked from a window that is there, a window of its own is one, and no tab in that window (#2892).
call("browser-native.open", {"url": "http://skiff.test/", "window": True})
own = until(10, lambda: next((t["window"] for t in tabs() if t["window"] != one), None))
say(bool(own) and named(one) == first, f"an address asked to open in a window of its own has one: {own}, the first has {named(one)}")
if own: shut(own); whole("that window closed")

two = new_window(); ask("other-window"); time.sleep(0.5)
say(lit() == ["New tab"] and len(rows()) == 1, f"a new window lists and lights its own page alone: {[e['name'] for e in rows()]}, lit {lit()}"); shot("new-window"); whole("a new window")
def ground():
    """The colours of the middle of the page."""
    w, raw = seen("loading"); tall = len(raw) // 3 // w
    return {raw[(y * w + x) * 3:][:3] for y in range(tall * 2 // 5, tall * 3 // 5, 3) for x in range(w * 2 // 5, w * 3 // 5, 3)}
# While a page loads from New tab there is an empty ground, not the browser's own page behind ours (#2902).
go("slow"); time.sleep(1.5); colours = ground()
say("slow" not in pages and len(colours) == 1, f"while a page loads from New tab the ground is empty: {len(colours)} colours, {sorted(colours)[:3]}")
until(10, lambda: "slow" in pages)
go("quay"); say(bool(until(6, lambda: named(two) == ["quay"])), f"an address goes to the page a person sees: {named(two)}"); whole("an address typed in the second")
go("pier"); until(6, lambda: named(two) == ["pier"] and "pier" in pages)
key("cmd ["); say(bool(until(6, lambda: named(two) == ["quay"])), f"back is its own: {named(two)}"); whole("back in the second")
key("cmd ]"); say(bool(until(6, lambda: named(two) == ["pier"])), f"forward too: {named(two)}"); whole("forward in the second")
was = until(4, lambda: pages.get("pier"))
key("cmd r"); say(bool(until(6, lambda: pages["pier"][0] != was[0])), "reload loads its own page"); whole("reload in the second")
key("cmd f", 0.8); ask("type water"); time.sleep(0.6); shot("find"); key("- esc"); whole("find in the second")
key("cmd d", 1.2); marks = lambda: [i["title"] for f in call("browser.bookmark-tree")["folders"] for i in f["items"]]
say(bool(until(5, lambda: marks() == ["pier"])), f"a bookmark is of its own page: {marks()}"); key("- esc", 0.6); whole("a bookmark in the second")
# A bookmarked page has its row under Bookmarks and none in the list of tabs, which the rest of this walk counts.
for f in call("browser.bookmark-tree")["folders"]:
    for i in f["items"]: call("browser.bookmark-remove", {"bookmarkId": i["id"]})
say(bool(until(5, lambda: [e["name"] for e in rows()] == ["pier"])), f"without its bookmark it is back among the tabs: {[e['name'] for e in rows()]}")
go("mole", "cmd t"); say(bool(until(6, lambda: named(two) == ["pier", "mole"] and front(two) == "mole")), f"a new page opens in its own window: {named(two)}"); whole("a new page in the second")
say(bool(until(3, lambda: sorted(e["name"] for e in rows()) == ["mole", "pier"])), f"its list has its own: {[e['name'] for e in rows()]}")
key("cmd w", 0.8); say(bool(until(5, lambda: named(two) == ["pier"])), f"Command W closes the page it shows: {named(two)}"); whole("Command W in the second")
part("the second window")

# The row comes wrong now and then: twenty presses in each, and the other never moves.
for n in ("quay", "mole"): go(n, "cmd t"); until(6, lambda: n in named(two))
wrong = []
for i in range(20):
    n = ("quay", "mole")[i % 2]; press(n)
    if not until(2, lambda: front(two) == n and lit() == [n]): wrong.append((i, n, front(two), lit()))
say(not wrong, f"twenty presses on rows in the second light and show the page pressed: {wrong}"); whole("twenty presses in the second"); shot("second-rows")
into(one); wrong = []; showed = front(two)
for i in range(20):
    n = ("harbour", "lantern")[i % 2]; press(n)
    if not until(2, lambda: front(one) == n and lit() == [n]): wrong.append((i, n, front(one), lit()))
say(not wrong, f"twenty in the first: {wrong}"); say(front(two) == showed, f"and the second shows what it showed: {front(two)}, before {showed}"); whole("twenty presses in the first", "lantern"); shot("first-rows")
press("tide"); until(3, lambda: front(one) == "tide"); whole("back on the page with words")
part("rows")

three = new_window(); into(three)
say(lit() == ["New tab"], f"a third window has its own page: {lit()}"); go("buoy"); say(bool(until(6, lambda: named(three) == ["buoy"])), f"and its address: {named(three)}")
showed = named(two); whole("an address in the third"); key("cmd w", 1.0)
say(bool(until(5, lambda: named(three) == ["about:blank"])) and named(two) == showed, f"Command W on its last page leaves an empty one, as in a window alone: {named(three)}, the second has {named(two)}"); whole("Command W in the third")
shut(three); say(named(two) == showed, f"and no other: the second has {named(two)}"); whole("the third closed"); into(two)
part("three windows")

showed = named(two); key("cmd+shift n", 2.5)
private = until(5, lambda: next((t["window"] for t in tabs() if t.get("profile") == "private"), None))
say(bool(private), "the private window is there"); into(private); go("cove"); say(bool(until(6, lambda: named(private) == ["cove"])), f"an address typed there is its own: {named(private)}"); whole("an address in the private window"); say(named(two) == showed, f"and the second is: {named(two)}")
shot("private"); key("cmd w", 2.5); say(bool(until(6, lambda: not of(private))), f"Command W closes its page: {named(private)}"); whole("the private window closed"); say(named(two) == showed, f"and the second is: {named(two)}")
part("the private window")

shut(two); whole("the second closed"); into(one)
say(lit() == ["tide"], f"the first goes on: {lit()}"); go("shoal", "cmd t"); say(bool(until(6, lambda: named(one) == first + ["shoal"])), f"a new page is its own: {named(one)}")
two = new_window(); into(two); go("reef"); until(6, lambda: named(two) == ["reef"]); shut(one)
say(named(two) == ["reef"], f"the first window closed leaves the second: {named(two)}"); into(two)
say(lit() == ["reef"], f"which goes on: {lit()}"); shot("second-alone"); go("sound"); say(bool(until(6, lambda: named(two) == ["sound"])), f"and is written to: {named(two)}")
came = pages["reef"][0]; three = new_window(); into(three); go("reef"); until(6, lambda: named(three) == ["reef"]); go("skerry", "cmd t"); until(6, lambda: named(three) == ["reef", "skerry"])
# The browser keeps no page that has not arrived, nor a window with none: pressed sooner, Command Q lost this whole window once in 28 (2026-12-25).
say(bool(until(20, lambda: pages["reef"][0] != came and "skerry" in pages)), "both pages have arrived")
json.dump(sorted([named(two), named(three)]), open(f"{run}/windows.json", "w"))
part("closed"); since = time.time(); said = ask("key cmd q"); say(bool(until(20, gone)), f"Command Q ends the app: {said}, {time.time() - since:.1f} s")
done()
