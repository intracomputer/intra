#!/usr/bin/env python3
"""marks.py <run> <pid>: a walk for chromium.sh (TRY=marks.py). Several rows marked with Command, the one that is seen among them: they
look marked at once, Command W closes those and no other, and one Undo brings all of them back. A pinned page is only left by Command W;
its own Close puts it to rest, and Shift-Command-T opens it there. The site is this file's own server, the browser's proxy."""
import http.server, os, re, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, into_private, part, press, ready, run, say, shot, until
PARTS = ("marking", "closing", "a page that asks", "a pinned page", "chats", "two windows", "the private window")  # chromium.sh fails a walk of which one was never played

PAGE = """<!doctype html><title>%s</title><textarea id=words style="position:fixed;inset:80px 40px auto;height:200px;font-size:30px"></textarea><script>
const tell = what => navigator.sendBeacon('/say?' + document.title + '-' + what)
words.oninput = () => tell('words-' + words.value)
if (document.title.startsWith('asks')) addEventListener('beforeunload', e => { if (words.value) e.preventDefault() })
requestAnimationFrame(() => requestAnimationFrame(() => tell('drawn')))
</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        page = (PAGE % host[:-5]).encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_POST(self): heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def key(chord, rest=0.5): ask(f"key {chord}"); time.sleep(rest)
def tabs(**how): return sorted(call("browser-native.tabs", how or None)["tabs"], key=lambda t: (t["window"], t["index"]))
def name(t): return t["url"].removeprefix("http://").removesuffix(".test/")
def open_(window=None): return [name(t) for t in tabs() if ".test" in t["url"] and window in (None, t["window"])]
def side(kind): return [e for e in els() if e["part"] == "sidebar" and re.fullmatch(kind, e["key"]) and e["role"].lower() == "button"]
ROW = r"(tab|thread)-(?!.*-act-)[\w-]*\d[\w-]*"
def rows(): return [e["name"] for e in side(ROW)]
def lit(): return [e["name"] for e in side(ROW + r"|pinned-tile-\d+") if "selected" in (e.get("state") or [])]
def note(): return next((e.get("text") or e["name"] for e in els() if e["key"] == "seam-closed-title"), "")
def asking(): return re.findall(r"(NativeWidgetMac\w*|NSPanel|\w*Alert\w*):\d:", ask("windows all"))
def opens(page):
    heard.clear(); call("browser.open", {"url": f"http://{page}.test/", "newTab": True})
    if not until(30, lambda: f"{page}-drawn" in heard): sys.exit(f"{page} was never drawn: {heard}")
    time.sleep(0.5)
def writes(page):
    ask("move 800 230"); ask("click 800 230"); time.sleep(0.3); ask("type low")
    if not until(5, lambda: f"{page}-words-low" in heard): sys.exit(f"nothing can be written in {page}: {heard}")
def answer(how, what):
    up = until(8, asking); say(bool(up) and len(up) == 1, f"{what}: one question comes: {up}"); time.sleep(0.5)
    if not up: return
    ask("float-key-window"); ask(f"floatkey - {'enter' if how == 'Leave' else 'esc'}"); until(5, lambda: not asking()); ask("key-window"); time.sleep(0.5)
def spot(row):
    e = until(8, lambda: next((e for e in side(ROW + r"|pinned-tile-\d+") if e["name"] == row), None))
    if not e: sys.exit(f"no row {row}: {rows()}")
    x, y, _, h = e["at"]; return x + 40 if "tile" not in e["key"] else x + 15, y + h / 2
def click(row, mods="", how="click"): x, y = spot(row); ask(f"move {x} {y}"); time.sleep(0.15); ask(f"{how} {x} {y} {mods}".strip()); time.sleep(0.4)
def is_(what, want, f):
    """What `f` gives comes to be `want`."""
    ok = until(8, lambda: f() == want); say(bool(ok), f"{what}: {f()}" + ("" if ok else f", not {want}"))
    if not ok: shot("wrong-" + re.sub(r"\W+", "-", what)[:40])
def undo():
    if not until(4, lambda: at("seam-closed-undo")): return say(False, "no Undo is offered")
    press("seam-closed-undo")

ALL = ["one", "two", "three", "four"]
for page in ALL: opens(page)
for t in tabs():
    if ".test" not in t["url"]: call("browser.close", {"tabs": [t["id"]]}, soft=True)
is_("before", ALL, rows)
def fresh(front="three"):
    """The four pages alone, that one seen."""
    if asking(): ask("float-key-window"); ask("floatkey - enter"); time.sleep(1); ask("key-window")
    for t in tabs():
        if ".test" in t["url"] and name(t) not in ALL: call("browser.close", {"tabs": [t["id"]]}, soft=True); time.sleep(0.5)
        if until(0.8, asking): ask("float-key-window"); ask("floatkey - enter"); time.sleep(0.8); ask("key-window")
    for page in ALL:
        if page not in open_(): print(f"     tidied: {page}"); opens(page)
    until(8, lambda: sorted(rows()) == sorted(ALL)); click(front); until(5, lambda: lit() == [front])

fresh(); click("one", "cmd"); is_("the first Command-click marks the page that is seen too", ["one", "three"], lit)
click("four", "cmd"); is_("the next one adds its row", ["one", "three", "four"], lit); ask("move 800 500"); shot("three-marked")
click("one", "cmd"); is_("Command-click on a marked row takes out that one", ["three", "four"], lit)
click("three", "cmd"); is_("and the page that is seen as any other", ["four"], lit)
click("two"); is_("a plain click clears the marks and shows that page", ["two"], lit)
click("four", "cmd"); key("- esc"); is_("Escape clears them", ["two"], lit)
click("four", "cmd"); is_("marked again", ["two", "four"], lit); heard.clear(); key("cmd t", 0.8); ask("type http://five.test/"); key("- enter"); until(20, lambda: "five-drawn" in heard)
is_("a page opened with Command T ends the marking", ["five"], lit); shot("new-tab-unmarked")
part("marking")

fresh(); click("one", "cmd"); click("four", "cmd"); key("cmd w"); is_("Command W closes the marked ones, the one seen among them", ["two"], rows)
is_("the browser has the others", ["two"], open_); is_("the note counts them", "Closed 3 tabs", note); is_("the next one shows", ["two"], lit)
undo(); is_("one Undo brings back all of them, where they stood", ALL, rows); is_("and so has the browser", ALL, open_)
fresh(); click("one", "cmd"); click("three", "cmd"); key("cmd w"); is_("the page seen, taken out of the marks, stays", ["two", "three", "four"], rows)
key("cmd+shift t"); is_("Shift-Command-T brings the other back", ALL, rows)
fresh(); click("one", "cmd"); key("cmd w"); is_("two at once", ["two", "four"], rows); key("cmd w"); is_("the next Command W is for the page that is seen", 1, lambda: len(rows()))
key("cmd+shift t"); is_("Shift-Command-T, the last one closed first", 2, lambda: len(rows())); key("cmd+shift t"); is_("then the two", sorted(ALL), lambda: sorted(rows()))
part("closing")

for how in ("Cancel", "Leave"):
    fresh(); opens("asks"); writes("asks"); click("three"); click("one", "cmd"); click("asks", "cmd"); is_("three are marked", ["one", "three", "asks"], lit)
    key("cmd w"); answer(how, "a page that asks, marked behind")
    is_(f"{how}", ["two", "four"] + (["asks"] if how == "Cancel" else []), rows)
    is_("the note counts what closed", f"Closed {2 if how == 'Cancel' else 3} tabs", note)
    undo(); is_(f"{how}, then Undo", sorted(ALL + ["asks"]), lambda: sorted(rows()))
fresh(); opens("asks"); writes("asks"); click("one", "cmd"); is_("the page that asks is the one seen", ["one", "asks"], lit); key("cmd w"); answer("Leave", "a page that asks, marked and seen")
is_("both are closed", ["two", "three", "four"], rows); key("cmd+shift t"); is_("Shift-Command-T has both back", sorted(ALL + ["asks"]), lambda: sorted(rows()))
part("a page that asks")

fresh("one"); one = next(t["id"] for t in tabs() if name(t) == "one"); call("browser.pin", {"tabs": [one]}); is_("one is pinned", ["two", "three", "four"], rows)
tiles = lambda: [e["name"] for e in side(r"pinned-tile-\d+")]
def pinned(): return next((t for t in tabs() if t["pinned"]), {})
is_("it is seen as a tile", ["one"], lit); key("cmd w"); time.sleep(0.8)
is_("Command W on it goes on to the next page", ["two"], lit); say(tiles() == ["one"] and pinned() and not pinned().get("frozen") and not note() and not at("seam-refused"), f"it stays, awake, and nothing is said: {tiles()}, {note()!r}, {[e['name'] for e in els() if e['part'] == 'toast']}")
shot("pinned-left")
click("one"); is_("it is seen again", ["one"], lit); click("three", "cmd"); click("four", "cmd"); key("cmd w"); is_("rows marked while it is seen: those close", ["two"], rows); say(tiles() == ["one"], f"and it stays: {tiles()}")
undo(); is_("Undo", ["two", "three", "four"], rows)
click("one"); click("one", how="rclick"); press("unload"); is_("its own Close goes on to the next", ["two"], lit); is_("and it rests in its place", ["one"], tiles); shot("pinned-closed")
key("cmd+shift t"); is_("Shift-Command-T opens it there", ["one"], lit); say(bool(until(8, lambda: pinned().get("active"))) and tiles() == ["one"], f"pinned as it was: {pinned()}"); is_("and nothing else came", ["two", "three", "four"], rows)
call("browser.unpin", {"tabs": [pinned()["id"]]}); is_("unpinned", sorted(ALL), lambda: sorted(rows()))
part("a pinned page")

work = os.path.join(run, "tides"); os.makedirs(work, exist_ok=True)
CHATS = ["Read the gauge", "Draw the chart", "Run the pumps"]
for title in CHATS: call("threads.start", {"provider": "mock", "title": title, "text": "/say Done."}); time.sleep(0.3)
is_("three chats", sorted(CHATS), lambda: sorted(r for r in rows() if r not in ALL))
chats = lambda: sorted(r for r in rows() if r in CHATS)
click(CHATS[0]); is_("one is seen", [CHATS[0]], lit); click(CHATS[1], "cmd"); is_("the first Command-click marks the chat that is seen too", sorted(CHATS[:2]), lambda: sorted(lit())); shot("chats-marked")
click(CHATS[1], "cmd"); is_("Command-click takes out that one", [CHATS[0]], lit); click(CHATS[1], "cmd")
key("cmd w"); is_("Command W closes both", [CHATS[2]], chats); is_("the note counts them", "Closed 2 threads", note); undo(); is_("Undo brings back both", sorted(CHATS), chats)
click(CHATS[0]); click(CHATS[1], "cmd"); click(CHATS[1], how="rclick"); press("bulk-archive"); is_("Archive takes along the chat that is seen", [CHATS[2]], chats)
until(4, lambda: at("Undo")) and press("Undo"); is_("and its Undo brings back both", sorted(CHATS), chats)
click(CHATS[2]); click(CHATS[0], "cmd"); click(CHATS[2]); is_("a plain click clears the marks", [CHATS[2]], lit)
part("chats")

fresh(); home = tabs()[0]["window"]; ask("menu New Window"); other = until(10, lambda: next((t["window"] for t in tabs() if t["window"] != home), None))
if not other: sys.exit("no second window came")
time.sleep(0.8); pages = lambda: [r for r in rows() if r not in CHATS and r != "New tab"]
until(6, lambda: "one" not in rows() or (ask("other-window"), time.sleep(0.6), "one" not in rows())[2])
def go(page, chord):
    heard.clear(); key(chord, 0.6); ask(f"type http://{page}.test/"); key("- enter")
    if not until(20, lambda: f"{page}-drawn" in heard): say(False, f"{page} was never drawn")
    time.sleep(0.6)
go("sand", "cmd l"); go("salt", "cmd t"); go("silt", "cmd t"); is_("the second window has three pages", ["sand", "salt", "silt"], pages)
click("sand", "cmd"); is_("marked there", ["sand", "silt"], lit); key("cmd w"); is_("Command W there closes those", ["salt"], pages); say(open_(home) == ALL, f"the first window keeps its own: {open_(home)}")
undo(); is_("Undo brings them back there", ["salt", "sand", "silt"], lambda: sorted(open_(other))); shot("second-window")
ask("menu Close Window"); until(8, lambda: not open_(other)); ask("key-window"); time.sleep(0.8)
part("two windows")

into_private(lambda: ask("key cmd+shift n")); go("dark", "cmd l"); go("dusk", "cmd t"); go("asks-dim", "cmd t"); writes("asks-dim")
click("dark", "cmd"); is_("marked in the private window", ["dark", "asks-dim"], lit); key("cmd w"); answer("Cancel", "a private page that asks, marked"); is_("Cancel keeps that one", ["asks-dim", "dusk"], lambda: sorted(pages())); shot("private")
click("asks-dim"); click("dusk", "cmd"); key("cmd w"); answer("Leave", "again, with the last ones"); say(bool(until(8, lambda: "asks-dim" not in rows())), f"Leave closes them: {rows()}")
part("the private window")
done()
