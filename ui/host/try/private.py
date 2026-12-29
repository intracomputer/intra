#!/usr/bin/env python3
"""private.py <run> <pid>: a walk for chromium.sh (TRY=private.py). A private window beside the person's own (#2924): opened from a page,
another private one, Settings, a chat and with no window at all; what each of the two lists with either in front; its cookie; what is on
the disk after it; and Command Q with it in front. Each page is this file's own: it says which cookie it came with."""
import http.server, json, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, gone, into, part, press, ready, run, say, shot, until
PARTS = ("opened", "from a private one", "from elsewhere", "side by side", "what it hides", "a bookmark undone", "with no window", "closed", "started again")

icons = []
asked = []  # each page asked for: its name and the cookie
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        path = "/" + self.path.split("/", 3)[-1] if "://" in self.path else self.path
        if path == "/icon.svg": icons.append(host[:-5])
        if path == "/icon.svg": body, kind = b'<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><rect width="32" height="32" fill="red"/></svg>', "image/svg+xml"
        elif path == "/": asked.append((host[:-5], self.headers.get("Cookie", ""))); body, kind = f"<!doctype html><title>{host[:-5]}</title><link rel=icon href=/icon.svg><h1>{host[:-5]}</h1>".encode(), "text/html"
        else: return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body)))
        if path == "/" and host.startswith("cove"): self.send_header("Set-Cookie", "who=hidden; Max-Age=86400")
        self.end_headers(); self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def key(chord, rest=0.4): ask(f"key {chord}"); time.sleep(rest)
def tabs(): return sorted((call("browser-native.tabs", soft=True) or {"tabs": []})["tabs"], key=lambda t: (t["window"], t["index"]))
def of(window): return [t["url"].removeprefix("http://").removesuffix(".test/") for t in tabs() if t["window"] == window]
def dark(): return {t["window"] for t in tabs() if t.get("profile") == "private"}
def rows(): return [e for e in els() if e["part"] == "sidebar" and e["role"].lower() == "button" and e["key"].startswith("tab-") and e["key"][4:].isdigit()]
def words(): return " ".join(f"{e['name']} {e.get('text') or ''}" for e in els())
def focus(): return json.loads(ask("see")[3:])["screen"]["focus"]
def shown(): return call("browser-native.profile-shown")["profile"]
def another(how, what):
    """A private window comes, and no other window. The driver goes in."""
    before, mine = {t["window"] for t in tabs()}, [(t["window"], t["id"], t["active"]) for t in tabs()]
    how(); got = until(10, lambda: {t["window"] for t in tabs()} - before)
    if not got: sys.exit(f"{what}: no window came")
    time.sleep(1.2); w, = got
    say(w in dark() and [(t["window"], t["id"], t["active"]) for t in tabs() if t["window"] != w] == mine, f"{what}: one private window comes, and every other tab is as it was"); into(w); return w
def go(name, chord="cmd l"):
    n = len(asked); key(chord, 0.6); ask(f"type http://{name}.test/"); key("- enter")
    if not until(15, lambda: any(a[0] == name for a in asked[n:])): say(False, f"{name} is asked for: {asked[n:]}, focus {focus()}")
    until(8, lambda: any(t["title"] == name for t in tabs())); time.sleep(0.5); return next((c for h, c in asked[n:] if h == name), None)
def again(name):
    """The page a person sees is loaded again: the cookie it came with."""
    n = len(asked); key("cmd r"); until(15, lambda: any(a[0] == name for a in asked[n:])); return next((c for h, c in asked[n:] if h == name), None)
def shut(window):
    into(window); ask("menu Close Window"); say(bool(until(8, lambda: not of(window))), "a window is closed"); ask("key-window"); time.sleep(0.6)
def marks(): return {i["title"]: i["id"] for f in call("browser-native.bookmarks")["folders"] for i in f["items"]}
def holds(words):
    """The files of this run, the driver's own aside, that hold one of these words."""
    found = []
    for d, _, fs in os.walk(run):
        for f in fs:
            if f in ("out", "in", "sock.in", "d.sock", "frame.log"): continue
            try: got = open(os.path.join(d, f), "rb").read()
            except OSError: continue
            if any(w.encode() in got or w.encode("utf-16-le") in got for w in words): found.append(os.path.join(d, f).removeprefix(run))
    return found
HIDDEN = ("cove.test", "grotto.test", "cavern.test")

if "WALK_AGAIN" in os.environ:
    kept = json.load(open(f"{run}/private.json")); until(15, lambda: [t["url"] for t in tabs()] == kept)
    say([t["url"] for t in tabs()] == kept and not dark(), f"after Command Q over a private window only the person's own is back: {[t['url'] for t in tabs()]}")
    key("cmd+shift t", 2); say(not any(h in t["url"] for t in tabs() for h in HIDDEN), "and Shift-Command-T brings none of it"); say(not holds(HIDDEN), f"nor is it in a file: {holds(HIDDEN)[:5]}"); part("started again"); done()

home = tabs()[0]["window"]; into(home); go("harbour"); go("tide", "cmd t"); go("lantern", "cmd t"); call("browser-native.bookmark-add", {"title": "Pier", "url": "http://pier.test/"}); own = of(home)
one = another(lambda: ask("key cmd+shift n"), "Shift-Command-N from a page")
say(until(5, lambda: "ddress" in str(focus()) or "earch" in str(focus())), f"its field has the keyboard: {focus()}"); say(of(home) == own, f"the person's has its pages: {of(home)}"); shot("opened")
n = len(asked); shut(one); into(home); ask("key cmd+shift n"); w = until(10, dark); ask("other-window"); ask("key-window"); ask("type http://grotto.test/"); key("- enter"); until(15, lambda: any(a[0] == "grotto" for a in asked[n:]))
one, = w; into(one); say(of(one) == ["grotto"] and of(home) == own, f"an address entered at once lands there: {of(one)}, the person's has {of(home)}")
say(go("cove") == "", "a page comes without a cookie"); say(again("cove") == "who=hidden", "and the next time with its own"); part("opened")

two = another(lambda: ask("key cmd+shift n"), "from a private window"); say(go("cove") == "who=hidden", "a second private window shares the cookie"); shut(two); into(one); say(again("cove") == "who=hidden", "and it is there while the first is open"); part("from a private one")

into(home); key("cmd ,", 1.2); two = another(lambda: ask("key cmd+shift n"), "from Settings"); shot("from-settings"); shut(two); into(home); key("- esc", 0.8)
was = next(t["id"] for t in tabs() if t["window"] == home and t["active"]); ask("menu New Thread"); until(8, lambda: at("ask-input")); ask("type /say Done."); key("- enter"); say(bool(until(15, lambda: at("composer-input"))), "a chat is in front"); two = another(lambda: ask("key cmd+shift n"), "from a new chat"); shut(two); into(home); two = another(lambda: ask("menu New Private Window"), "from the menu bar"); shut(two); into(home); press(f"tab-{was}"); part("from elsewhere")

def in_both(what, holds_true):
    for name, w in (("the person's", home), ("the private", one)):
        into(w); say(until(5, lambda: holds_true(words())), f"  {what}: {name} window's sidebar says so")
for front, (name, w) in enumerate((("the person's window", home), ("the private window", one))):
    into(w); say(shown() == ("work" if w == home else "private"), f"with {name} in front")
    made = call("browser-native.bookmark-add", {"title": f"Mole{front}", "url": f"http://mole{front}.test/"}); in_both("a bookmark added", lambda s: f"Mole{front}" in s); into(w)
    call("browser-native.bookmark-rename", {"bookmarkId": marks()[f"Mole{front}"], "title": f"Jetty{front}"}); in_both("renamed", lambda s: f"Jetty{front}" in s and f"Mole{front}" not in s); into(w)
    call("browser-native.bookmark-remove", {"bookmarkId": marks()[f"Jetty{front}"]}); in_both("removed", lambda s: f"Jetty{front}" not in s); into(w)
    fresh = call("browser.open", {"url": f"http://quay{front}.test/", "newTab": True, "background": True})["tab"]["id"]
    since = time.time(); icon = until(30, lambda: next((t.get("favicon") for t in tabs() if t["id"] == fresh), None)); say(bool(icon) and os.path.exists(icon), f"  a page first seen now, in the person's window, gets its icon: {icon}, after {time.time() - since:.1f} s; {next(t for t in tabs() if t['id'] == fresh)}, its icon asked for {icons.count(f'quay{front}')} times, {icons}")
    say(next(t["window"] for t in tabs() if t["id"] == fresh) == home, "  and it opened there"); call("browser.close", {"tabs": [fresh]}); time.sleep(0.6)
    closed = [e["url"] for e in call("browser-native.closed-tabs", {"private": True})["entries"]]; say(any(f"quay{front}" in u for u in closed) and not any(h in u for u in closed for h in HIDDEN), f"  the closed tabs are the person's: {closed}")
    if w == one:
        before = [t["id"] for t in tabs()]; key("cmd+shift t", 1.5); say([t["id"] for t in tabs()] == before, "  Shift-Command-T in the private one brings nothing, here or there")
        go("cavern", "cmd t"); key("cmd w", 1.2); before = [t["id"] for t in tabs()]; key("cmd+shift t", 1.5); say([t["id"] for t in tabs()] == before, "  nor a page of its own that was closed")
    into(home); key("cmd+shift t", 2); say("quay" + str(front) in of(home), f"  Shift-Command-T in the person's brings its page: {of(home)}"); call("browser.close", {"tabs": [t["id"] for t in tabs() if f"quay{front}" in t["url"]]}); time.sleep(0.6)
shot("side"); part("side by side")

own = of(home)
for name, w, never in (("the person's", home, ("cove", "grotto", "cavern")), ("the private", one, ("harbour", "lantern"))):
    into(w)
    # In the private one the box of New tab may suggest the person's own history, as Chrome does.
    for chord in ("cmd k", "cmd t", "cmd y") if w == home else ("cmd k", "cmd y"):
        key(chord, 1.0)
        for word in never[:1] if chord != "cmd y" else ("",):
            if word: ask(f"type {word[:3]}"); time.sleep(1.2)
            heard = [e["name"] for e in els() if e["part"] != "sidebar" and any(n in e["name"].replace(".test", "").split() for n in never)]; say(not heard, f"{chord} in {name} window shows none of the other's: {heard}")
        shot(f"{chord.replace(' ', '-')}-{'own' if w == home else 'dark'}"); key("- esc", 0.4); key("- esc", 0.4)
    if w == home:
        for t in tabs():
            if t["window"] == home and t["url"].startswith("about:"): call("browser.close", {"tabs": [t["id"]]}, soft=True)
hist = json.dumps(call("browser-native.history-query", {"query": "", "limit": 100})); say("harbour" in hist and not any(h in hist for h in HIDDEN), "the history has the person's pages alone")
say(not any(h in json.dumps(call("browser.tabs")) for h in HIDDEN), "one who may not see it hears of none"); part("what it hides")

into(one); row = lambda: next((e["key"] for e in els() if e["part"] == "sidebar" and e["name"] == "Pier"), None)
if until(5, row):
    press(row(), how="rclick"); time.sleep(0.6); names = [e["name"] for e in els() if e["role"].lower() == "menu item"]; press(next((n for n in names if n.startswith(("Delete", "Remove"))), "Delete"))
    say(until(5, lambda: "Pier" not in marks()), f"a bookmark deleted in the private window goes at once: {marks()}"); shot("deleted"); press("Undo"); say(until(5, lambda: "Pier" in marks()), "Undo there brings it back"); in_both("and", lambda s: "Pier" in s)
else: say(False, f"the private window lists the bookmark: {[e['name'] for e in els() if e['part'] == 'sidebar']}")
part("a bookmark undone")

shut(one); into(home); say(not dark(), "the last private window is closed"); time.sleep(2); say(not holds(HIDDEN), f"no file has its addresses: {holds(HIDDEN)[:5]}"); say(all(n in of(home) for n in ("harbour", "tide", "lantern")), f"the person's stands: {of(home)}")
one = another(lambda: ask("key cmd+shift n"), "a new one"); say(go("cove") == "", "comes without the cookie")
shut(home); into(one); say(of(one) == ["cove"], f"the person's window closed first, the private one stays: {of(one)}"); n = {t["window"] for t in tabs()}
call("browser.open", {"url": "http://buoy.test/", "newTab": True}); got = until(10, lambda: {t["window"] for t in tabs()} - n); say(bool(got) and not got & dark() and of(one) == ["cove"], f"a link then opens a window of the person's own: {[(t['window'] in dark(), t['url']) for t in tabs()]}")
for w in list({t["window"] for t in tabs()}): shut(w)
part("closed")
say(not gone(), "with every window closed the app goes on"); say(not tabs(), "no window is open"); print("    ", ask("menu New Private Window")); w = until(10, dark); say(bool(w) and len({t["window"] for t in tabs()}) == 1, f"New Private Window with none open brings one: {[(t['window'] in dark(), t['url']) for t in tabs()]}")
ask("offscreen"); into(next(iter(w))); say(go("grotto") is not None, "an address loads in it"); say("Couldn't" not in words(), "and no note says that something did not load"); shot("alone")
key("cmd n", 0.5); home = until(10, lambda: next((t["window"] for t in tabs() if t["window"] not in dark()), None)); say(bool(home) and len({t["window"] for t in tabs()}) == 2, f"Command N there opens a window of the person's own: {[(t['window'] in dark(), t['url']) for t in tabs()]}")
hist = json.dumps(call("browser-native.history-query", {"query": "", "limit": 100})); say("harbour" in hist and not any(h in hist for h in HIDDEN), "and the person's History has none of it")
time.sleep(1); into(home); go("harbour"); go("tide", "cmd t"); part("with no window")
until(8, lambda: all(not t["loading"] for t in tabs())); time.sleep(2); json.dump([t["url"] for t in tabs() if t["window"] == home], open(f"{run}/private.json", "w"))
into(next(iter(dark()))); go("cavern"); say(shown() == "private", "the private window is in front"); ask("key cmd q"); say(bool(until(20, gone)), "and Command Q ends the app"); done()
