#!/usr/bin/env python3
"""native.py <run> <pid>: a walk for chromium.sh (TRY=native.py). What the browser itself answers: where an act landed
(#2572's cursor), its bookmarks by profile, inside one another and renamed (#2588), and the tab that came back. Every
site is this file's own server, which the browser has as its proxy. Exits 1 when something failed."""
import http.server, json, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, attempt, call, done, follow, part, ready, say, shot, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

PAGE = """<!doctype html><title>none</title><style>body{margin:0;height:4000px}button,input,textarea,#box{box-sizing:border-box;margin:0;position:absolute;left:300px;width:200px;height:40px}</style>
<button id=far style="top:2500px">Far</button><input id=field style="top:1200px"><input id=box type=checkbox style="top:1800px"><p style="position:absolute;top:100px">Top</p>
<script>const tell = what => navigator.sendBeacon('/say?' + what); tell('up'); if (location.host == 'early.test') setInterval(() => tell('second'), 1000); addEventListener('mousedown', () => tell('pressed'), true)
for (const kind of ['click','dblclick','mousemove']) addEventListener(kind, e => { document.title = kind + ' ' + e.clientX + ' ' + e.clientY + ' ' + (e.target.id || '-') })</script>"""

said_by = []  # what each page itself told: its host and the word
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(PAGE))); self.end_headers(); self.wfile.write(PAGE.encode())
    def do_POST(self): said_by.append((self.headers.get("Host"), self.path.split("?")[-1])); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
native = lambda verb, **given: call(f"browser-native.{verb}", given)
def refused(code, verb, **given):
    said = attempt(f"browser-native.{verb}", given); return said.get("error", {}).get("code") == code

# --- where an act landed
tab = call("browser.open", {"url": "http://acts.test/", "newTab": True})["tab"]["id"]
title = lambda: next(t["title"] for t in call("browser.tabs")["tabs"] if t["id"] == tab)
until(10, lambda: title() == "none")
act = lambda **given: native("act", tab=tab, **given)
def lands(what, event, on, **given):
    """The page itself says where the pointer was: the answer must say the same."""
    said = act(**given); at = said.get("at")
    heard = until(5, lambda: (t := title().split())[0] == event and t[3] == on and t) or title().split()
    say(said["done"] and bool(at) and len(heard) == 4 and abs(at["x"] - float(heard[1])) <= 1 and abs(at["y"] - float(heard[2])) <= 1, f"{what} says where it landed: {said}, the page says {heard}")
    return at
at = lands("a click far down the page", "click", "far", kind="click", selector="#far")
say(bool(at) and at["y"] < 1000, "in the page as it stands after the scroll")
lands("a double click", "dblclick", "far", kind="click", selector="#far", count=2)
lands("a click on a point", "click", "-", kind="click", x=40, y=60)
lands("a hover", "mousemove", "far", kind="hover", selector="#far")
lands("a check", "click", "box", kind="check", selector="#box")
said = act(kind="check", selector="#box"); say(said["done"] and "at" not in said, f"a box already checked has no place: {said}")
for kind, text in (("fill", "one"), ("type", "two"), ("fill", "")):
    said = act(kind=kind, selector="#field", text=text)
    say(said["done"] and abs(said.get("at", {"x": 0})["x"] - 400) <= 1 and 0 < said["at"]["y"] < 1000, f"{kind} {text!r} says the field's middle: {said}")
said = act(kind="type", text="x"); say(said["done"] and "at" not in said, f"typing with no field named has no place: {said}")
said = act(kind="scroll", selector="#far", dy=10); say(said["done"] and "at" not in said, f"nor has a scroll: {said}")
said = act(kind="click", selector="#nothing"); say(not said["done"] and "at" not in said, f"nor what was not done: {said}")
call("browser-native.native", {"action": "zoom-in", "tab": tab})
lands("a click on a zoomed page", "click", "far", kind="click", selector="#far")
call("browser-native.native", {"action": "zoom-reset", "tab": tab})

# --- a closed tab
gone = call("browser.open", {"url": "http://closed.test/", "newTab": True})["tab"]["id"]
until(10, lambda: any(t["id"] == gone and t["title"] == "none" for t in call("browser.tabs")["tabs"]))
native("close", tabs=[gone])
entry = until(10, lambda: next((e["id"] for e in native("closed-tabs")["entries"] if "closed.test" in e["url"]), None))
back = native("reopen-closed", id=entry or "1")
say(back["done"] and any(t["id"] == back.get("tab") and "closed.test" in t["url"] for t in call("browser.tabs")["tabs"]), f"a tab opened again is named: {back}")
native("close", tabs=[back["tab"]])  # one is left closed, for the look after the profile switches

# --- several tabs in one call (#2645)
six = {n: native("open", url=f"http://{n}.test/", newTab=True, background=True)["tab"]["id"] for n in "abcdef"}
name = {i: n for n, i in six.items()}
def letters(tabs): return "".join(name[t["id"]] + ("!" if t["pinned"] else "") for t in sorted(tabs, key=lambda t: (t["window"], t["index"])) if t["id"] in name)
until(10, lambda: len([t for t in call("browser.tabs")["tabs"] if t["id"] in name and not t["loading"]]) == 6)
told, rows, events = [], {}, []
def heard(event, said):
    events.append(event)
    if event == "snapshot": rows.clear(); rows.update({t["id"]: t for t in said["tabs"]})
    elif event == "tab.updated": rows[said["tab"]["id"]] = said["tab"]
    elif event == "tab.removed": rows.pop(said["tab"], None)
    told.append(letters(rows.values()))
follow("browser.tabs", heard); until(5, lambda: told)
# one tab opened or closed is told as rows
events.clear(); one = native("open", url="http://g.test/", newTab=True, background=True)["tab"]["id"]
until(5, lambda: rows.get(one, {}).get("title") == "none"); opened = list(events)
events.clear(); native("close", tabs=[one]); until(5, lambda: "tab.removed" in events); time.sleep(0.3)
say("tab.updated" in opened and "tab.removed" in events and "snapshot" not in opened + events, f"one tab opened is told as {sorted(set(opened))}, and closed as {sorted(set(events))}")
place = lambda n: next(t["index"] for t in native("tabs")["tabs"] if t["id"] == six[n])
def several(what, now, verb, names, **more):
    """One call, one step: whoever follows the tabs sees them as they were and as they are, and nothing between."""
    was = letters(native("tabs")["tabs"]); time.sleep(0.4); told.clear()
    said = native(verb, tabs=[six[n] for n in names], **more); time.sleep(0.6)
    ids = said["closed"] if verb == "close" else [t["id"] for t in said["tabs"]]
    say(ids == [six[n] for n in names] and letters(native("tabs")["tabs"]) == now and bool(told) and set(told) <= {was, now}, f"{what}: {was} to {letters(native('tabs')['tabs'])}, told as {sorted(set(told))}")
start = place("a")
several("tabs that stand apart move together, in the order given", "bceadf", "move", "ad", index=start + 3)
several("back over others, the other way round", "dabcef", "move", "da", index=start)
several("one alone", "abcdef", "move", "d", index=start + 3)
several("past the end is the end", "bcdefa", "move", "a", index=999)
several("several are pinned, in the order given", "e!c!bdfa", "pin", "ec")
pins = place("e")
several("and one between them", "e!f!c!bda", "pin", "f", index=pins + 1)
several("unpinned to a place", "f!becda", "unpin", "ec", index=place("b") - 1)
several("unpinned to no place, they come first", "fbecda", "unpin", "f")
was = letters(native("tabs")["tabs"])
private = call("browser-native.open", {"url": "http://hidden.test/", "newTab": True, "profile": "private", "background": True})["tab"]["id"]
for verb, more in (("move", {"index": 0}), ("pin", {}), ("unpin", {})):
    say(refused(-32000, verb, tabs=[six["a"], "none"], **more) or "No such tab" in str(attempt(f"browser-native.{verb}", {"tabs": [six["a"], "none"], **more})), f"{verb} with one that is not there is refused")
    say("more than one window" in str(attempt(f"browser-native.{verb}", {"tabs": [six["a"], private], **more})), f"{verb} over two windows is refused")
    say("error" in attempt(f"browser-native.{verb}", {"tabs": [], **more}) and "error" in attempt(f"browser-native.{verb}", {"tab": six["a"], **more}), f"{verb} of none, or in the old form, is refused")
say(letters(native("tabs")["tabs"]) == was, f"and nothing moved: {was}")
native("activate", tab=six["b"]); time.sleep(0.5)
several("the shown one closes with two behind it", "fcd", "close", "bea")
say(any(t["active"] for t in native("tabs")["tabs"]) and native("close", tabs=["none", six["f"]])["closed"] == [six["f"]], "another is shown, and closing one that is gone closes the rest")
native("close", tabs=[six["c"], six["d"], private])
until(10, lambda: call("browser-native.profile-shown")["profile"] == "work")

# --- bookmarks
def listed(**given): return native("bookmarks", **given)
def folder(id): return next((f for f in listed()["folders"] if f["id"] == id), None)
def names(id): return [b["title"] for b in (folder(id) or {"items": []})["items"]]
say(listed(profile="work").get("profile") == "work", "the list says it is Work's")
outer = native("folder-add", title="Outer", profile="work")["folder"]["id"]
marks = {n: native("bookmark-add", folderId=outer, title=n, url=f"http://{n.lower()}.test/", profile="work")["bookmark"]["id"] for n in "ABCD"}
inner = native("folder-add", title="Inner", parentId=outer, index=0)["folder"]["id"]
second = native("folder-add", title="Second", parentId=outer, index=2)["folder"]["id"]
last = native("folder-add", title="Last", parentId=outer)["folder"]["id"]
got = [(folder(i).get("parentId"), folder(i).get("index")) for i in (inner, second, last)]
say(got == [(outer, 0), (outer, 2), (outer, 6)] and "parentId" not in folder(outer), f"folders say what they are in and where: {got}, {folder(outer)}")
other = native("folder-add", title="Elsewhere", parentId="other")["folder"]["id"]
say(folder(other).get("parentId") == "other", f"one in Other bookmarks says so: {folder(other)}")
before = listed()["folders"]
say(refused(-32000, "folder-add", title="Lost", parentId="no-such") and refused(-32000, "folder-add", title="Lost", parentId=marks["A"]) and listed()["folders"] == before, "no folder is made in what is none")
for name, index, want in (("A", 1, "BACD"), ("A", 3, "BCDA"), ("A", 0, "ABCD"), ("D", 1, "ADBC"), ("A", 99, "DBCA"), ("B", 1, "DBCA"), ("D", 0, "DBCA")):
    native("bookmark-move", bookmarkId=marks[name], folderId=outer, index=index)
    say("".join(names(outer)) == want, f"{name} moved to {index} makes {want}, folders between or not: {names(outer)}")
say(native("bookmark-rename", bookmarkId=marks["B"], title="Bee", profile="work")["renamed"] and names(outer) == ["D", "Bee", "C", "A"], f"a bookmark takes a new title in its place: {names(outer)}")
say(not native("bookmark-rename", bookmarkId=outer, title="No")["renamed"] and folder(outer)["title"] == "Outer", "a folder is no bookmark to rename")
# As a hand does it: the row is where it was dropped, on screen and in the browser.
def see(key): return next((e["at"] for e in json.loads(ask("see")[3:])["screen"]["els"] if e["key"] == key), None)
row = lambda name: until(8, lambda: see(f"bookmark-{marks[name]}"))
if not row("A"): ask(f"hclick bookmark-folder-{outer}-head")
def dragged(name, to, below, want):
    a, b = row(name), row(to)
    if not (a and b): return say(False, f"{name} and {to} are in the sidebar: {a}, {b}")
    ask(f"drag {a[0] + 40} {a[1] + a[3] / 2} {b[0] + 40} {b[1] + b[3] * (0.8 if below else 0.2)}")
    ids = {i: n for n, i in marks.items()}
    held = lambda: "".join(ids[b["id"]] for b in folder(outer)["items"])
    drawn = lambda: "".join(sorted(marks, key=lambda n: (see(f"bookmark-{marks[n]}") or [0, 0])[1]))
    until(5, lambda: held() == want); time.sleep(1)
    say(held() == want and drawn() == want, f"{name} dropped {'under' if below else 'over'} {to} lands there, {want}: the browser has {held()}, the sidebar {drawn()}")
dragged("D", "B", True, "BDCA"); dragged("B", "A", True, "DCAB"); dragged("B", "D", False, "BDCA")
shot("dragged")
def kept(profile):
    """One store, whatever window asks and whatever one is in front: a call for either profile does what it says, and says it of Work."""
    made = native("bookmark-add", profile=profile, title=f"By {profile}", url=f"http://by-{profile}.test/")["bookmark"]["id"]
    seen = [listed(profile=p) for p in ("work", "private")]
    native("bookmark-rename", profile=profile, bookmarkId=made, title="Renamed"); after = [b["title"] for f in listed()["folders"] for b in f["items"] if b["id"] == made]
    native("bookmark-remove", profile=profile, bookmarkId=made)
    say(seen[0] == seen[1] and seen[0]["profile"] == "work" and made in json.dumps(seen[0]) and after == ["Renamed"] and made not in json.dumps(listed()), f"a bookmark made, renamed and removed for {profile}, with {call('browser-native.profile-shown')['profile']} in front, is so for both: {after}")
kept("work"); kept("private")
say(refused(-32602, "bookmarks", profile="work", watch=True), "a watch takes no profile")
shot("bookmarks")
native("native", action="private-window"); until(10, lambda: call("browser-native.profile-shown")["profile"] == "private"); kept("work"); kept("private")
say(any("closed.test" in e["url"] or "acts.test" in e["url"] for e in native("closed-tabs")["entries"]), "with the private window in front, the closed tabs are still Work's")
native("close", tabs=[t["id"] for t in native("tabs")["tabs"] if t.get("profile") == "private"]); until(10, lambda: call("browser-native.profile-shown")["profile"] == "work")

# --- an act on a page with no size yet: the last, since the window of a Space of its own takes the page's place in the person's
# A page is up before its window gives it a size: the first of a start, or as here one in a Space of its own, whose window is never shown: an agent's call that keeps it awake gives it one.
until(10, lambda: call("browser.tabs", {"private": True})["tabs"])
early = native("open", url="http://early.test/", space="early", isolated=True, background=True)["tab"]["id"]
until(15, lambda: next(t["title"] for t in call("browser.tabs", {"private": True})["tabs"] if t["id"] == early) == "none")
press = lambda: native("act", tab=early, kind="click", selector="#far")
# Soon is five of the page's own seconds: a loaded Mac gives a page nobody sees a turn every ten, while the browser answers at once.
seconds = lambda: said_by.count(("early.test", "second"))
began, before = time.time(), seconds(); said = press(); own = seconds() - before
say(not said["done"] and own <= 5, f"a page that gets no size is refused, and soon: {said} after {own} of its own seconds, {time.time() - began:.1f} s here (5 at most on a calm Mac)")
heard = []; pressing = threading.Thread(target=lambda: heard.append(press())); pressing.start(); time.sleep(0.3)
native("snapshot", tab=early, awake=True); pressing.join(10)
say(bool(heard) and heard[0]["done"] and heard[0]["at"]["y"] > 0, f"one pressed before it has its size is pressed once it has: {heard}")
# The act is for the page it was asked for: when the tab goes to another address meanwhile, that one gets no press.
leaving = native("open", url="http://before.test/", space="leaving", isolated=True, background=True)["tab"]["id"]
one = lambda: next(t for t in call("browser.tabs", {"private": True})["tabs"] if t["id"] == leaving)
until(15, lambda: one()["title"] == "none")
said = native("act", tab=leaving, kind="click", selector="#far"); say(not said["done"], f"the page that will be left has no size: {said}")
heard = []; pressing = threading.Thread(target=lambda: heard.append(native("act", tab=leaving, kind="click", selector="#far"))); pressing.start(); time.sleep(0.1)
native("navigate", tab=leaving, kind="url", url="http://after.test/")
came = until(1.5, lambda: ("after.test", "up") in said_by)  # the list of tabs has the new address while the old page is still up
native("snapshot", tab=leaving, awake=True); pressing.join(10); time.sleep(0.5)
say(bool(came) and bool(heard) and heard[0] == {"done": False, "problem": "The page changed before it was drawn."} and not [h for h, word in said_by if word == "pressed" and h in ("before.test", "after.test")], f"an act whose page was left is refused, and no page gets its press: {heard}, {said_by}")
said = native("act", tab=leaving, kind="click", selector="#far"); say(said["done"] and until(3, lambda: ("after.test", "pressed") in said_by), f"asked for the new page, it lands: {said}")
part("played")
done()
