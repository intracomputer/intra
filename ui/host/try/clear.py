#!/usr/bin/env python3
"""clear.py <run> <pid>: a walk for chromium.sh (TRY=clear.py, TRY_LONG=1). "Clear browsing data" as a person uses it: each kind, each
range, a clearing that takes long, two windows, a private one, Command Q in the middle, and what is there after two starts. Between
the first two starts the made-up visits and cookies are moved back in time in this run's own profile. A clearing is held open by
stopping this app's own network process, which is the one that throws cookies and the cache away. Each page is this file's own."""
import glob, http.server, json, os, shutil, signal, sqlite3, subprocess, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, attempt, call, done, els, gone, into, part, press, ready, run, say, shot, until
PARTS = ("made", "the last hour", "cookies alone", "the cache alone", "a long one", "within a second", "the private window", "quit in the middle", "after it", "the rest")

HOURS = {"recent": 0, "noon": 5, "old": 72, "older": 480, "ancient": 2160}
asked = []  # each request: site, path, cookie
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "").removesuffix(".test"); path = "/" + self.path.split("/", 3)[-1] if "://" in self.path else self.path
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        asked.append((host, path, self.headers.get("Cookie", "")))
        if path == "/pic.svg": return self.give("image/svg+xml", b'<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"/>', [("Cache-Control", "max-age=86400")])
        if path == "/get.txt": return self.give("text/plain", b"x" * 2048, [("Content-Disposition", "attachment; filename=tides.txt")])
        if path == "/slow.bin":
            self.send_response(200); self.send_header("Content-Type", "application/octet-stream"); self.send_header("Content-Disposition", "attachment; filename=slow.bin"); self.send_header("Content-Length", "100000"); self.end_headers()
            try:
                while True: self.wfile.write(b"x" * 10); self.wfile.flush(); time.sleep(0.5)
            except OSError: return
        self.give("text/html", f'<!doctype html><title>{host}</title><h1>{host}</h1><img src=/pic.svg>'.encode(), [("Set-Cookie", "who=me; Max-Age=8640000"), ("Cache-Control", "no-store")])
    def give(self, kind, body, more):
        self.send_response(200); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body)))
        for k, v in more: self.send_header(k, v)
        self.end_headers(); self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def tabs(): return call("browser.tabs", {"private": True})["tabs"]
def named(): return sorted(t["url"].removeprefix("http://").split(".test")[0] for t in tabs() if ".test" in t["url"])
def visit(name, **more):
    n = len(asked); t = call("browser.open", {"url": f"http://{name}.test/", "newTab": True, **more})["tab"]["id"]
    if not until(20, lambda: any(a[0] == name and a[1] == "/" for a in asked[n:])): sys.exit(f"{name} never came")
    until(10, lambda: any(x["id"] == t and x["title"] == name for x in tabs())); time.sleep(0.5); return t
def profile(name):
    return next(p for p in glob.glob(f"{run}/prof/**/{name}", recursive=True) if "/Default/" in p)
def stored(name, sql):
    file = profile(name)
    for end in ("", "-journal", "-wal"):
        if os.path.exists(file + end): shutil.copy(file + end, f"{run}/copy-{name}{end}")
        elif os.path.exists(f"{run}/copy-{name}{end}"): os.remove(f"{run}/copy-{name}{end}")
    d = sqlite3.connect(f"{run}/copy-{name}")
    try: return d.execute(sql).fetchall()
    finally: d.close()
def past(): return {r["url"].removeprefix("http://").split(".test")[0] for r in call("browser.history-query", {"private": True, "limit": 200})["rows"] if ".test" in r["url"]} & set(HOURS)
def signed(): return {h.removesuffix(".test") for h, in stored("Cookies", "SELECT host_key FROM cookies")} & set(HOURS)
def state(): return call("browser-native.clear-state")
def reads(words): return any(words in (e["name"] or "") or words in str(e.get("text") or "") for e in els())
def look(words, cap=10): return bool(until(cap, lambda: reads(words)))
def off(key): return next(("disabled" in (e.get("state") or []) for e in els() if e["key"] == key), None)
def opened():
    ask("key-window"); said = ask("menu Clear Browsing Data")
    if not until(10, lambda: at("clear-go")): shot("never-opened"); sys.exit(f"the dialog never opened: {said}, {ask('window-info')}, {[(e['key'], e['name']) for e in els()][:14]}")
def choose(kinds, span=None):
    """Opens the dialog and picks: `kinds` of p(ages), c(ookies), the cache k."""
    opened()
    for letter, name in (("p", "Visited pages"), ("c", "Cookies and site data"), ("k", "Cache")):
        if (letter in kinds) != (letter == "p"): press(f"clear-kind-{name}")
    if span: press("clear-range"); press(span)
    until(5, lambda: off("clear-go") is False)
def clear(kinds, span=None):
    choose(kinds, span); press("clear-go")
    ok = until(60, lambda: not at("clear-go")); say(bool(ok), f"cleared {kinds}, {span or 'as it opens'}: the dialog is gone"); time.sleep(0.5)
def net():
    """This app's own network process: a child of the app this walk was given, by its own name."""
    got = subprocess.run(["pgrep", "-P", sys.argv[2], "-f", "network.mojom.NetworkService"], capture_output=True, text=True).stdout.split()
    if len(got) != 1: sys.exit(f"not one network process of this app: {got}")
    return int(got[0])
held = None
def hold():
    global held; held = net(); os.kill(held, signal.SIGSTOP)
def let_go():
    global held
    if held: os.kill(held, signal.SIGCONT); held = None
def windows(): return {t["window"] for t in call("browser-native.tabs")["tabs"]}
def other(): ask("other-window"); time.sleep(0.6); ask("key-window")
def seek(what, true):
    """The driver goes to the window where this is so: one under a dialog lists no rows to know it by."""
    for _ in range(8):
        if until(1.5, true): ask("key-window"); return
        ask("other-window"); time.sleep(0.4)
    say(False, f"no window {what}")
def another():
    had = windows(); ask("menu New Window"); new = until(10, lambda: windows() - had); time.sleep(1); return next(iter(had)), next(iter(new))
again = os.environ.get("WALK_AGAIN")

if not again:
    for n in HOURS: visit(n)
    call("browser.bookmark-add", {"title": "recent", "url": "http://recent.test/"})
    call("browser.pin", {"tabs": [next(t["id"] for t in tabs() if t["title"] == "old")]})
    call("browser.open", {"url": "http://old.test/get.txt", "newTab": True})
    got = lambda: [d for d in call("browser.downloads")["downloads"] if "get.txt" in d["url"]]
    until(15, got); time.sleep(1); print("    ", got()); json.dump([os.path.join(d, f) for d, _, fs in os.walk(run) for f in fs if f.startswith("tides")], open(f"{run}/files.json", "w"))
    say(past() == set(HOURS), f"five pages were visited: {past()}")
    say(until(35, lambda: signed() == set(HOURS)), f"and each left a cookie: {signed()}")
    ask("key cmd q")
    if not until(20, gone): sys.exit("Command Q did not end the app")
    h, c = sqlite3.connect(profile("History")), sqlite3.connect(profile("Cookies"))
    for name, hours in HOURS.items():
        back, like = hours * 3600 * 10**6, f"http://{name}.test/%"
        h.execute("UPDATE visits SET visit_time = visit_time - ? WHERE url IN (SELECT id FROM urls WHERE url LIKE ?)", (back, like))
        h.execute("UPDATE urls SET last_visit_time = last_visit_time - ? WHERE url LIKE ?", (back, like))
        c.execute("UPDATE cookies SET creation_utc = creation_utc - ? WHERE host_key = ?", (back, f"{name}.test"))
    h.commit(); c.commit(); h.close(); c.close()
    part("made"); done()

if again == "1":
    until(15, lambda: len(named()) >= 5); stood = named()
    say(past() == set(HOURS) and signed() == set(HOURS), f"the same pages and cookies, of other times: {past()}, {signed()}")
    recent = next(t["id"] for t in tabs() if t["url"] == "http://recent.test/"); call("browser.close", {"tabs": [recent]}); until(5, lambda: "recent" not in named())
    opened(); say(reads("Clear visited pages") and reads("The last hour"), "it opens with the last hour of visited pages"); shot("opens")
    say(until(5, lambda: off("clear-go") is False), "and can be pressed"); press("clear-cancel"); say(until(5, lambda: not at("clear-go")) and past() == set(HOURS), "Cancel clears nothing")
    clear("p"); say(look("Cleared visited pages"), "and it is told"); shot("told")
    say(until(5, lambda: past() == set(HOURS) - {"recent"}), f"the last hour of pages is gone, older ones are there: {past()}")
    say(signed() == set(HOURS), f"every cookie stands: {signed()}")
    was = named(); ask("key cmd+shift t"); time.sleep(1.5); say(named() == was, f"a tab closed in that hour does not come back: {named()}")
    say(named() == [n for n in stood if n != "recent"], f"the open tabs stand: {named()}")
    say("http://recent.test/" in json.dumps(call("browser.bookmark-tree")), "and its bookmark"); part("the last hour")

    clear("c", "The last 24 hours")
    say(until(40, lambda: signed() == {"old", "older", "ancient"}), f"cookies of the day alone are gone: {signed()}")
    say(past() == set(HOURS) - {"recent"}, f"and no page: {past()}"); part("cookies alone")

    pics = lambda: sum(a[:2] == ("cached", "/pic.svg") for a in asked)
    one = visit("cached"); two = visit("cached"); kept = pics(); clear("k", "All time"); three = visit("cached")
    say(kept == 1 and until(8, lambda: pics() == 2), f"the picture was kept, and is asked for again once the cache went: {kept}, then {pics()}")
    say(past() == set(HOURS) - {"recent"} and signed() == {"old", "older", "ancient"}, "pages and cookies stand"); call("browser.close", {"tabs": [one, two, three]}); part("the cache alone")

    one, two = another(); into(one, some=True); ended = state()["ended"]; choose("c", "The last hour"); hold()
    try:
        press("clear-go"); since = time.time()
        say(look("It goes on if you close this.") and off("clear-go") is True, "while it runs it says so, and its button can't be pressed"); shot("runs")
        press("clear-cancel"); say(look("Still clearing"), "closed, it says that it goes on")
        opened(); say(look("Clearing…") and off("clear-go") is True, "opened again, it still runs"); into(two, some=True)
        opened(); say(look("Something is being cleared already, from another window.") and off("clear-go") is True, "another window says that something is being cleared"); shot("other-window")
        got = attempt("browser-native.clear-data", {"confirmed": True, "range": "hour", "kinds": ["cookies"]})
        say("error" in got, f"a second one is refused: {got.get('error')}")
        seek("shows the clearing it began", lambda: reads("It goes on if you close this")); say(not until(75 - (time.time() - since), lambda: not reads("oes on if you close this.")) and off("clear-go") is True, f"past the time a call has it still says so, after {time.time() - since:.0f} s"); shot("late")
        say(state()["running"] is True and state()["ended"] == ended, f"and so does the browser: {state()}")
    finally: let_go()
    say(until(15, lambda: not at("clear-go")) and look("Cleared cookies"), "let go, it ends, the dialog goes and it is told"); shot("ended")
    say(state()["ended"] == ended + 1 and not state()["running"], f"it ended once: {state()}")
    seek("has the dialog", lambda: at("clear-go")); say(until(5, lambda: off("clear-go") is False), "the other window's button can be pressed again"); press("clear-cancel"); say(not reads("Cleared cookies"), "and that window is told nothing of it"); part("a long one")

    for _ in range(2): choose("c", "The last hour"); other()
    hold()
    try:
        press("clear-go", how="press"); ask("other-window"); ask("key-window"); press("clear-go")
        say(look("Something is being cleared already, from another window."), "pressed in both within a second, the second says why not"); shot("second")
        say(not reads("private window"), "and speaks of no private window")
    finally: let_go()
    until(15, lambda: not state()["running"]); say(until(6, lambda: off("clear-go") is False), "then it can be pressed again"); press("clear-go"); say(until(20, lambda: not at("clear-go")), "and a third goes"); other()
    say(until(10, lambda: not at("clear-go")), "the first one ended too"); part("within a second")

    visit("cove", profile="private", private=True); time.sleep(1)
    n = len(asked); normal = [t for t in tabs() if t.get("profile") != "private"]; say(len(normal) < len(tabs()), "a private window has a page signed in")
    ask("key-window"); ask("menu Clear Browsing Data"); time.sleep(1); inside = reads("A private window keeps nothing to clear")
    for _ in range(3):
        if inside: break
        ask("other-window"); time.sleep(0.6); ask("key-window")
        if at("clear-go"): press("clear-cancel")
        ask("menu Clear Browsing Data"); time.sleep(1); inside = reads("A private window keeps nothing to clear")
    say(inside and not at("clear-go"), "asked in a private window, it says that there is nothing"); shot("private")
    other(); clear("c", "The last hour")
    n = len(asked); call("browser.open", {"url": "http://cove.test/", "newTab": True, "profile": "private", "private": True}); until(8, lambda: any(a[:2] == ("cove", "/") for a in asked[n:]))
    say(any(a[0] == "cove" and "who=me" in a[2] for a in asked[n:]), f"the private page is still signed in after the person's own were cleared: {asked[n:]}")
    for t in [t["id"] for t in tabs() if t.get("profile") == "private"]: call("browser.close", {"tabs": [t], "private": True}, soft=True)
    part("the private window")

    json.dump(named(), open(f"{run}/stood.json", "w")); time.sleep(2)
    choose("pc", "The last 7 days"); hold()
    try: press("clear-go"); say(look("Clearing…"), "it runs"); ask("key cmd q"); time.sleep(1.5)
    finally: let_go()
    say(bool(until(20, gone)), "and the app ends"); part("quit in the middle"); done()

until(15, lambda: named()); time.sleep(1); stood = json.load(open(f"{run}/stood.json"))
say(named() == stood, f"after the start every tab is there: {named()}, before {stood}")
say(any(t["pinned"] for t in tabs()), "the pinned one is pinned"); say("http://recent.test/" in json.dumps(call("browser.bookmark-tree")), "and the bookmark stands")
say({"older", "ancient"} <= past() and "recent" not in past(), f"older pages are there, and what was cleared before stays gone: {past()}")
say({"older", "ancient"} <= signed() and not {"recent", "noon"} & signed(), f"and cookies: {signed()}")
say(state() ["ended"] == 0 and not state()["running"], f"nothing is said to have ended: {state()}"); part("after it")

clear("pc", "The last 7 days"); say(until(35, lambda: past() == {"older", "ancient"} and signed() == {"older", "ancient"}), f"the last week is gone: {past()}, {signed()}")
row = lambda: any(e["name"] == "older" and e["key"].startswith("history-row-") for e in els())
one, two = another(); into(two, some=True); ask("key cmd y"); say(bool(until(8, row)), "History in another window lists it"); into(one, some=True)
clear("pc", "The last 4 weeks"); say(until(35, lambda: past() == {"ancient"} and signed() == {"ancient"}), f"then the month: {past()}, {signed()}")
seek("shows History", lambda: at("Search history")); say(bool(until(8, lambda: at("Search history") and not row())), "and that window's History has it no more"); shot("history"); into(one, some=True)
call("browser.open", {"url": "http://old.test/slow.bin", "newTab": True}); lists = lambda: [d["url"].rsplit("/", 1)[1] for d in call("browser.downloads")["downloads"]]
until(15, lambda: "slow.bin" in lists()); files = json.load(open(f"{run}/files.json"))
since = time.time(); clear("pck", "All time"); print(f"     all three took {time.time() - since:.1f} s with the presses")
say(until(35, lambda: not past() and not signed()), f"all time leaves none: {past()}, {signed()}")
say(until(5, lambda: "slow.bin" in lists()), f"a download that runs stays in the list: {lists()}"); say("get.txt" not in lists(), "a finished one leaves it")
say(bool(files) and all(map(os.path.exists, files)), f"and its file stays: {files}"); shot("end"); part("the rest"); done()
