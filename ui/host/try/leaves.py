#!/usr/bin/env python3
"""leaves.py <run> <pid>: a walk for chromium.sh (TRY=leaves.py). A page with unsaved words asks before it is left, however it is closed:
after a Cancel it stands there with its words and can be closed again, and what comes back is what closed. The site is this file's own
server, which the browser has as its proxy."""
import http.server, json, os, re, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, part, press, ready, say, shot, until
PARTS = ("each way", "again and again", "a page behind", "several", "clear", "its window", "the private window")  # chromium.sh fails a walk of which one was never played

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

def key(chord, rest=0.3): ask(f"key {chord}"); time.sleep(rest)
def tabs(): return sorted(call("browser-native.tabs")["tabs"], key=lambda t: (t["window"], t["index"]))
def name(t): return t["url"].removeprefix("http://").removesuffix(".test/")
def open_(window=None): return [name(t) for t in tabs() if ".test" in t["url"] and window in (None, t["window"])]
def front(): return next((name(t) for t in tabs() if t["active"]), None)
def id_of(page): return next((t["id"] for t in tabs() if name(t) == page), None)
def rows(): return [e["name"] for e in els() if e["part"] == "sidebar" and re.fullmatch(r"tab-\d+", e["key"]) and e["role"].lower() == "button"]
def note(): return next((e.get("text") or e["name"] for e in els() if e["key"] == "seam-closed-title"), "")
def asking():
    """The questions that are up: the windows of the app's own beside ours."""
    return re.findall(r"(NativeWidgetMac\w*|NSPanel|\w*Alert\w*):\d:", ask("windows all"))
def opens(page):
    heard.clear(); call("browser.open", {"url": f"http://{page}.test/", "newTab": True})
    if not until(30, lambda: f"{page}-drawn" in heard): sys.exit(f"{page} was never drawn: {heard}")
    time.sleep(0.5)
def writes(page):
    """A person writes in the page that is seen, which from then on asks."""
    ask("move 800 230"); ask("click 800 230"); time.sleep(0.3); ask("type low")
    if not until(5, lambda: f"{page}-words-low" in heard): sys.exit(f"nothing can be written in {page}: {heard}")
def asks(what):
    up = until(8, asking); say(bool(up) and len(up) == 1, f"{what}: one question comes: {up}"); time.sleep(0.5); return bool(up)
def answer(how):
    ask("float-key-window"); ask(f"floatkey - {'enter' if how == 'Leave' else 'esc'}")
    say(bool(until(5, lambda: not asking())), f"{how} answers it: {asking()}"); ask("key-window"); time.sleep(0.4)
def stands(what, want):
    """The browser has these pages, and the sidebar a row for each: no more, and none twice."""
    ok = until(8, lambda: sorted(open_()) == sorted(want) and sorted(r for r in rows() if r != "New tab") == sorted(want))
    say(bool(ok), f"{what}: {open_()}, rows {rows()}"); shot("wrong-" + re.sub(r"\W+", "-", what)[:40]) if not ok else None
def back(what, how, want):
    """Undo or Shift-Command-T, and what is there then."""
    if how == "Undo":
        if not until(4, lambda: at("seam-closed-undo")): return say(False, f"{what}: no Undo is offered")
        press("seam-closed-undo")
    else: key("cmd+shift t", 0.3)
    stands(f"{what}, then {how}", want)

def shut(page):
    if id_of(page): call("browser.close", {"tabs": [id_of(page)]}, soft=True)

def fresh():
    """One and two alone are there: a cell that failed does not make the next ones fail."""
    if sorted(open_()) == ["one", "two"]: return
    ask("key-window"); print(f"     tidied: {open_()}")
    keep = {}
    for t in tabs(): keep.setdefault(name(t), t["id"])
    for t in tabs():
        if t["id"] in (keep.get("one"), keep.get("two")): continue
        call("browser.close", {"tabs": [t["id"]]}, soft=True)
        if until(1, asking): ask("float-key-window"); ask("floatkey - enter"); until(4, lambda: not asking()); ask("key-window")
    for page in ("one", "two"):
        if page not in open_(): opens(page)
    until(8, lambda: sorted(rows()) == ["one", "two"])

def cross(page): row = f"tab-{id_of(page)}"; press_row(row); press(f"{row}-act-close")
def press_row(row):
    r = until(5, lambda: at(row))
    if r: ask(f"move {r[0] + 60} {r[1] + r[3] / 2}"); time.sleep(0.4)
def menu(page): press(f"tab-{id_of(page)}", how="rclick"); time.sleep(0.4); press("Close tab")
WAYS = {"Command W": lambda page: ask("key cmd w"), "its cross": cross, "its menu": menu}

opens("one"); opens("two")
for t in tabs():
    if ".test" not in t["url"]: call("browser.close", {"tabs": [t["id"]]}, soft=True)
stands("before", ["one", "two"])
for what, way in WAYS.items():
    fresh(); opens("asks"); writes("asks"); way("asks")
    if not asks(what): continue
    if what == "Command W":
        # The app waits for the answer, so macOS gives a second Command W to the question: at once, and once the row is there again.
        for late in (0.6, 4.0):
            time.sleep(late); got = ask("floatkey cmd w"); time.sleep(0.8)
            say("Alert" in got and len(asking()) == 1 and sorted(open_()) == ["asks", "one", "two"], f"a second Command W, {late} s on, closes nothing: {open_()}, {got}")
        shot("question")
    answer("Cancel"); stands(f"{what}, Cancel", ["one", "two", "asks"])
    say(front() == "asks" and note() == "", f"it is the page that is seen, and nothing says that it closed: {front()}, {note()!r}")
    ask("click 800 230"); ask("type er"); say(bool(until(4, lambda: any(h in ("asks-words-lower", "asks-words-erlow") or len(h) == 16 for h in heard))), f"its words are there and one writes on: {heard[-1:]}")
    way("asks"); asks(f"{what} again"); answer("Leave"); stands(f"{what} again, Leave", ["one", "two"])
    back(what, "Shift-Command-T", ["one", "two", "asks"])
    say(front() == "asks", f"and it is seen: {front()}"); shut("asks"); stands("closed for the next", ["one", "two"])
part("each way")

fresh(); opens("asks"); writes("asks")
for n in range(1, 4): ask("key cmd w"); asks(f"closing {n}"); answer("Cancel"); stands(f"Cancel {n}", ["one", "two", "asks"])
time.sleep(3.5)  # longer than the window waits for a word of the browser
say(sorted(rows()) == ["asks", "one", "two"], f"later nothing changed: {rows()}")
# What closed before is what comes back, not the page that stayed.
press(f"tab-{id_of('two')}"); time.sleep(0.5); key("cmd w", 0.5); stands("two closed", ["one", "asks"]); press(f"tab-{id_of('asks')}"); time.sleep(0.5)
ask("key cmd w"); asks("closing 4"); answer("Cancel"); back("after a Cancel", "Shift-Command-T", ["one", "two", "asks"])
press(f"tab-{id_of('asks')}"); time.sleep(0.5); ask("hold cmd w 6"); asks("Command W held down"); time.sleep(1.0)
answer("Leave"); stands("held down, Leave", ["one", "two"])

fresh(); opens("asks"); writes("asks")
ask("key cmd w"); until(8, asking); ask("float-key-window"); ask("floatkey - esc"); until(4, lambda: not asking()); ask("key-window"); time.sleep(0.6)
cross("asks"); asks("the cross right after a quick Cancel"); answer("Leave"); stands("a quick Cancel, then Leave", ["one", "two"])
part("again and again")

fresh(); opens("asks"); writes("asks"); press(f"tab-{id_of('one')}"); time.sleep(0.6)
cross("asks"); asks("the cross of a page behind"); answer("Cancel"); stands("behind, Cancel", ["one", "two", "asks"])
cross("asks"); asks("its cross again"); answer("Leave"); stands("behind, Leave", ["one", "two"])
part("a page behind")

def several():
    # The page that is seen, "one", is marked with the first of them.
    for page in ("two", "asks"): r = at(f"tab-{id_of(page)}"); ask(f"click {r[0] + 60} {r[1] + r[3] / 2} cmd"); time.sleep(0.2)
    press(f"tab-{id_of('asks')}", how="rclick"); time.sleep(0.4); press("Close 3 tabs")
def clear(): press("tabs-clear")
for what, way, front_page in (("several", several, "one"), ("clear", clear, "three")):
    for how in ("Cancel", "Leave"):
        fresh(); opens("asks"); writes("asks"); opens("three"); press(f"tab-{id_of(front_page)}"); time.sleep(0.5)
        way(); asks(f"{what}")
        answer(how); left = ["three"] if what == "several" else [p for p in ("three",) if p in open_()]
        kept = left + (["asks"] if how == "Cancel" else [])
        stands(f"{what}, {how}", kept); say(bool(until(5, lambda: note().startswith("Closed "))), f"the note counts what closed: {note()!r}")
        if (what, how) == ("clear", "Cancel"): shot("clear-cancel")
        # Undo stands for five seconds.
        back(f"{what}, {how}", "Undo" if (what, how) in (("several", "Cancel"), ("clear", "Leave")) else "Shift-Command-T", ["one", "two", "three", "asks"])
        # One that came back asks again when the browser brought its words back too.
        shut("three"); cross("asks")
        if how == "Cancel": asks(f"{what}, the one that stayed")
        if until(1.5, asking): answer("Leave")
        stands("for the next", ["one", "two"])
    part(what)

fresh(); home = tabs()[0]["window"]; ask("menu New Window"); other = until(10, lambda: next((t["window"] for t in tabs() if t["window"] != home), None))
if not other: sys.exit("no second window came")
time.sleep(0.8)
def in_other(): return "one" not in rows()
until(6, lambda: in_other() or (ask("other-window"), time.sleep(0.6), in_other())[2])
def go(page, chord="cmd l"):
    heard.clear(); key(chord, 0.1); field = lambda: json.loads(ask("see")[3:])["screen"]["focus"]
    if not until(10, lambda: "Search or enter address" in field()): say(False, f"{chord} opens no field for {page}: {field()}")
    ask(f"type http://{page}.test/"); key("- enter"); until(20, lambda: f"{page}-drawn" in heard); time.sleep(0.6)
go("asks"); go("asks-too", "cmd t")
say(sorted(open_(other)) == ["asks", "asks-too"], f"the second window has two pages: {open_(other)}"); writes("asks-too")
ask("menu Close Window"); asks("Close Window"); answer("Cancel"); time.sleep(1.0)
say("asks-too" in open_(other) and open_(home) == ["one", "two"], f"Cancel keeps the window and the page: {open_(other)}; the first has {open_(home)}"); shot("window-cancel")
ask("menu Close Window"); asks("Close Window again"); answer("Leave"); say(bool(until(8, lambda: not open_(other))), f"Leave closes it: {open_(other)}; the first has {open_(home)}")
ask("key-window"); time.sleep(0.8); stands("the first window", ["one", "two"]); fresh()
part("its window")

key("cmd+shift n", 2.0); go("asks-dark"); private = lambda: [e["name"] for e in els() if e["part"] == "sidebar" and e["key"].startswith("tab-") and e["name"] == "asks-dark"]
writes("asks-dark"); ask("key cmd w"); asks("in the private window"); answer("Cancel"); say(bool(until(5, private)), f"Cancel keeps it: {private()}"); shot("private-cancel")
ask("key cmd w"); asks("in the private window again"); answer("Leave"); say(bool(until(6, lambda: not private())), f"Leave closes it: {private()}")
part("the private window")
done()
