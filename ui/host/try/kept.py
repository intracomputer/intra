#!/usr/bin/env python3
"""kept.py <run> <pid>: a walk for chromium.sh (TRY=kept.py). A tab keeps its own name (`kept`) while its id ends: through sleep, closing and Undo,
another window, a quit and a kill. No two open tabs ever have one name, and a private tab's name is in no file. The first ⇧⌘T after a start brings
the page closed last. Then "Duplicate tab": the copy has the Back list, stands beside its tab, and is a tab of its own. The site is this file's own
server, the browser's proxy."""
import http.server, json, os, re, signal, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, at, call, done, els, gone, part, press, ready, run, say, shot, until
PARTS = ("names", "sleep", "closed and back", "another window", "an agent", "private", "copies", "after a quit", "after a kill")

PAGE = "<!doctype html><title>%s</title><textarea id=words style='position:fixed;inset:80px 40px auto;height:200px;font-size:30px'></textarea>"
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host, path = self.headers.get("Host", ""), self.path[self.path.find("/", 8):].strip("/")
        if not host.endswith(".test") or host == "broken.test": self.close_connection = True; return
        page = (PAGE % (host[:-5] + (" " + path if path else ""))).encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def key(chord, rest=0.6): ask(f"key {chord}"); time.sleep(rest)
def tabs(**how): return sorted(call("browser-native.tabs", how or None)["tabs"], key=lambda t: (t["window"], t["index"]))
def all_tabs(): return tabs(private=True)
def by(name, all=None): return next((t for t in (all or all_tabs()) if t.get("kept") == name), None)
def by_id(id): return next((t for t in all_tabs() if t["id"] == id), None)
def closed(): return call("browser-native.closed-tabs")["entries"]
def opens(url, **how):
    t = call("browser.open", {"url": url, "newTab": True, **how})["tab"]["id"]
    until(15, lambda: (n := by_id(t)) and not n["loading"]); time.sleep(0.3); return by_id(t)
def closes(url): call("browser.close", {"tabs": [opens(url)["id"]]}); time.sleep(1); return url
def shown(window=None): return next((t for t in all_tabs() if t["active"] and window in (None, t["window"])), None)
def unlike(what, f=all_tabs):
    """No two open tabs have one name, and each has one."""
    names = [t.get("kept") for t in f()]
    say(all(re.fullmatch(r"[0-9A-Fa-f]{32}", n or "") for n in names) and len(set(names)) == len(names), f"{what}: {len(names)} tabs, {len(set(names))} names" + ("" if len(set(names)) == len(names) else f": {[(t['url'], t.get('kept')) for t in f()]}"))
def rows(): return [e for e in els() if e["part"] == "sidebar" and e["role"].lower() == "button" and re.fullmatch(r"(tab|pinned-tile|bookmark)-\w+", e["key"])]
def right(key_):
    there = until(8, lambda: at(key_))
    if not there: say(False, f"no {key_} on screen: {[e['key'] for e in rows()]}"); return
    x, y, w, h = there; ask(f"move {x + 30} {y + h / 2}"); time.sleep(0.2); ask(f"rclick {x + (30 if w > 60 else w / 2)} {y + h / 2}"); time.sleep(0.6)
def items(): return [e["name"] for e in els() if e["role"].lower().replace(" ", "") == "menuitem"]
def item(name):
    e = until(4, lambda: next((e for e in els() if e["role"].lower().replace(" ", "") == "menuitem" and e["name"] == name), None))
    if not e: say(False, f"no {name} in the menu: {items()}"); key("- esc"); return False
    x, y, w, h = e["at"]; ask(f"move {x + w / 2} {y + h / 2}"); time.sleep(0.15); ask(f"click {x + w / 2} {y + h / 2}"); time.sleep(0.8); return True

BOOK = f"{run}/kept.json"
def files_with(word):
    """The files of the run that have these letters, as they are or two bytes each."""
    found, wide = [], word.encode("utf-16-le"); time.sleep(0.2)
    for d, _, fs in os.walk(run):
        for f in fs:
            p = os.path.join(d, f)
            if p == BOOK or os.path.islink(p): continue
            try: data = open(p, "rb").read()
            except OSError: continue
            if word.encode() in data or wide in data: found.append(os.path.relpath(p, run))
    return found

if os.environ.get("WALK_AGAIN"):
    was, how = json.load(open(BOOK)), {"1": "quit", "2": "kill"}[os.environ["WALK_AGAIN"]]
    until(20, lambda: len(all_tabs()) >= len(was["open"])); time.sleep(3)
    now = {t.get("kept"): t for t in all_tabs()}
    for o in was["open"]:
        t = now.get(o["kept"]); same = bool(t) and t["url"].rstrip("/") == o["url"].rstrip("/")
        say(same and t["id"] != o["id"] and t["pinned"] == o["pinned"], f"after a {how}: {o['what']} has its name and a new id" if same and t["id"] != o["id"] else f"after a {how}: {o['what']} {o['url']}: was {o}, is {t}")
    unlike(f"after a {how}")
    say(not any(t.get("agentSpace") for t in all_tabs()), f"after a {how}: no tab is an agent's")
    say(not files_with(was["private"]), f"after a {how}: the private tab's name is in no file: {files_with(was['private'])[:5]}")
    say(bool(files_with(was["open"][0]["kept"])), f"while a normal one's is: {files_with(was['open'][0]['kept'])[:5]}")
    had = {t["id"] for t in all_tabs()}; key("cmd+shift t", 2.5); came = [t["url"] for t in all_tabs() if t["id"] not in had]
    say(came == [was["gone"]], f"after a {how}: the first ⇧⌘T brings the page closed last, and nothing that is open: {came}"); unlike(f"after a {how}, and ⇧⌘T")
    shot(f"after-{how}")
    if how == "quit":
        mine = opens("http://late.test/"); was["gone"] = closes("http://shut-too.test/"); was["open"].append({"what": "a tab opened a moment before the kill", "id": mine["id"], "kept": mine["kept"], "url": mine["url"], "pinned": False})
        for o in was["open"]:
            t = by(o["kept"]); o["id"] = t["id"] if t else ""
        was["open"] = [o for o in was["open"] if o["id"]]; json.dump(was, open(BOOK, "w")); time.sleep(6)
        part("after a quit"); os.kill(int(sys.argv[2]), signal.SIGKILL); say(bool(until(10, gone)), "killed")
    else: part("after a kill")
    done()

# --- what there is
start = all_tabs()
page = opens("http://page.test/"); home = page["window"]
one, two = opens("http://twin.test/"), opens("http://twin.test/")
pinned = opens("http://pinned.test/"); call("browser-native.pin", {"tabs": [pinned["id"]]})
loose = opens("http://marked.test/"); key("cmd d", 1.5); key("- esc", 0.6)
book = until(5, lambda: next((i for f in call("browser.bookmark-tree")["folders"] for i in f["items"] if "marked" in i["url"]), None))
call("browser.close", {"tabs": [loose["id"]]}); time.sleep(0.8); press(f"bookmark-{book['id']}")
marked = until(10, lambda: next((t for t in all_tabs() if "marked.test" in t["url"] and not t["loading"]), None)); say(bool(marked) and not at(f"tab-{marked['id']}"), "the bookmark's row opens its tab, which has no row of its own")
grouped = opens("http://grouped.test/"); right(f"tab-{grouped['id']}"); item("Add to new group"); key("- enter")
in_group = lambda t: (x := at(f"tab-{t['id']}")) and (y := at(f"tab-{page['id']}") or at(f"tab-{by(page['kept'])['id']}")) and x[0] > y[0]
say(bool(until(5, lambda: in_group(grouped))), f"the grouped tab stands in its group: {at('tab-' + grouped['id'])}")
asleep = opens("http://asleep.test/")
key("cmd t"); ask("type http://blank-was.test/"); key("- enter", 1.5)
blank = call("browser.open", {"url": "chrome://newtab/", "newTab": True})["tab"]["id"]; time.sleep(1); blank = by_id(blank)
for t in start:
    if ".test" not in t["url"] and t["id"] != blank["id"]: call("browser.close", {"tabs": [t["id"]]}, soft=True)
time.sleep(1); shot("start")
ONLY = os.environ.get("KEPT_ONLY", "").split(",") if os.environ.get("KEPT_ONLY") else None
KINDS = {"a page": page, "one of two with one address": one, "the other of the two": two, "a pinned tab": pinned, "a bookmark's tab": marked, "a tab in a group": grouped, "a blank tab": blank}
say("kept" in (page or {}), f"the list of tabs tells the name: {sorted(page)}")
if "kept" not in page: done()
names = {what: t["kept"] for what, t in KINDS.items()}
unlike("at the start"); part("names")

# --- sleep
for what, name in names.items():
    if ONLY and what not in ONLY: continue
    t = by(name)
    if not t: say(False, f"{what} is gone"); continue
    if t["active"]: call("browser-native.activate", {"tab": by(names["a page"] if what != "a page" else names["one of two with one address"])["id"]}); time.sleep(0.5)
    said = call("browser-native.freeze", {"tab": t["id"]}, soft=True); time.sleep(0.8); z = by(name)
    if not z or not z.get("frozen"): print(f"     {what}: the browser does not put it to sleep: {said}"); continue
    say(z["id"] != t["id"] and z["url"] == t["url"], f"{what}, asleep: its name is the same, its id is new"); old = z["id"]
    call("browser-native.activate", {"tab": z["id"]}); until(8, lambda: not (by(name) or {}).get("frozen")); w = by(name)
    say(bool(w) and not w.get("frozen") and w["url"] == t["url"], f"{what}, awake again: its name is the same")
    if what == "a tab in a group": say(bool(until(4, lambda: in_group(w))), f"and it stands in its group still: {at('tab-' + w['id'])}")
    if what == "a bookmark's tab": say(not at("tab-" + w["id"]), "and it is the bookmark's still: no row of its own")
unlike("after the sleeps"); shot("after-sleep"); part("sleep")

# --- closed, and back
for rest, how in ((1.2, "after a moment"), (0.0, "at once")):
    for what, name in names.items():
        if ONLY and what not in ONLY: continue
        t = by(name)
        if not t: say(False, f"{what} is gone before it was closed {how}"); continue
        call("browser-native.activate", {"tab": t["id"]}); until(5, lambda: (by(name) or {}).get("active")); time.sleep(0.5)
        ask("key cmd w"); time.sleep(rest); ask("key cmd+shift t"); back = until(6, lambda: (n := by(name)) and n["id"] != t["id"] and n) or by(name); time.sleep(0.4)
        if what == "a pinned tab":  # it only rests, and stays where it is
            say(bool(back), f"{what} closed and back {how}: its name is the same, id {'new' if back and back['id'] != t['id'] else 'the same'}, shown {back and back['active']}"); continue
        say(bool(back) and back["id"] != t["id"] and back["url"].rstrip("/") == t["url"].rstrip("/"), f"{what} closed and back {how}: its name is the same, its id is new" if back and back["id"] != t["id"] else f"{what} closed and back {how}: {back}; open {[(x['url'], x['kept'][:4]) for x in all_tabs()]}; closed {closed()[:3]}")
        if what == "a tab in a group": say(bool(until(4, lambda: in_group(by(name)))), f"and it stands in its group {how}: {at('tab-' + by(name)['id'])}")
        if what == "a bookmark's tab": say(bool(until(3, lambda: not at("tab-" + by(name)["id"]))), f"and it is the bookmark's {how}: no row of its own")
    unlike(f"closed and back {how}")
# Both of the two with one address, the first one closed last: each comes back as itself.
a, b = names["one of two with one address"], names["the other of the two"]
for n in (b, a): call("browser.close", {"tabs": [by(n)["id"]]}); time.sleep(0.8)
got = []
for _ in (a, b):
    key("cmd+shift t", 1.5); got.append([n for n in (a, b) if by(n)])
say(got == [[a], [a, b]], f"two of one address closed: the last closed comes first, each as itself: {[len(g) for g in got]}")
shot("after-undo"); part("closed and back")

# --- another window
name = names["a page"]; t = by(name); right(f"tab-{t['id']}"); item("Move to new window"); moved = until(6, lambda: (n := by(name)) and n["window"] != home and n)
say(bool(moved), f"Move to new window: its name goes with it{'' if not moved else ', id ' + ('the same' if moved['id'] == t['id'] else 'new')}")
if moved:
    ask("other-window"); time.sleep(0.8)
    ask("key-window"); ask("menu Close Window"); until(6, lambda: not by(name)); time.sleep(0.8); ask("key-window")
    say(not by(name), "that window closed"); key("cmd+shift t", 2.0); back = until(6, lambda: by(name))
    say(bool(back), f"the window brought back: the tab has its name, in a window {'of its own' if back and back['window'] != home else 'that was there'}")
    # The rest is played in the first window alone.
    ask("other-window"); time.sleep(0.8)
    if not at(f"tab-{back['id']}"): ask("other-window"); time.sleep(0.8)
    ask("key-window"); ask("menu Close Window"); say(bool(until(6, lambda: not by(name))), "closed again"); time.sleep(0.8)
    if not at(f"pinned-tile-{by(names['a pinned tab'])['id']}"): ask("other-window"); time.sleep(0.8)
    ask("key-window"); names["a page"] = opens("http://page.test/")["kept"]; say(by(names["a page"])["window"] == home, "and the first window goes on")
unlike("after another window"); shot("another-window"); part("another window")

# --- an agent
def post(path, body, token):
    r = urllib.request.Request(app.hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=130) as a: return json.load(a)
work = os.path.join(run, "Work"); os.makedirs(work, exist_ok=True)
chat = call("threads.start", {"provider": "mock", "cwd": work, "title": "Tabs", "text": "/say Done."})["thread"]["id"]
token = post("/mcp/token", {"thread": chat}, app.hub["token"])["token"]
def script(source):
    told = post("/mcp", {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": source}}}, token)
    return told["error"]["message"] if "error" in told else "".join(p.get("text", "") for p in told["result"]["content"])
said = script("JSON.stringify(await browser.tabs.list())")
say("twin.test" in said and "kept" not in said and not any(n in said for n in names.values()), f"an agent is told the tabs and no name of one: {said[:160]}" if "twin.test" in said else said)
raw = post("/rpc", {"jsonrpc": "2.0", "id": 5, "method": "browser.tabs", "params": {}}, token)
say(not any(n in json.dumps(raw) for n in names.values()), f"nor by the call itself: {json.dumps(raw)[:200]}")
raw = post("/rpc", {"jsonrpc": "2.0", "id": 6, "method": "browser.closed-tabs", "params": {}}, token)
say('"kept"' not in json.dumps(raw), f"nor in the closed ones: {json.dumps(raw)[:200]}")
script("await open('http://agents.test/')"); told = lambda: call("browser.tabs", {"private": True})["tabs"]; theirs = until(8, lambda: next((t for t in told() if "agents.test" in t["url"]), None))
held = lambda: {tab for space in call("browser.space-list")["spaces"] for tab in space["tabs"]}
say(bool(theirs) and theirs["id"] in held() and not at(f"tab-{theirs['id']}"), f"an agent's tab is its own, with no row: {held()}")
if theirs:
    call("browser-native.freeze", {"tab": theirs["id"]}, soft=True); time.sleep(1.5); z = next((t for t in told() if t.get("kept") == theirs["kept"]), None) if theirs.get("kept") else by_id(theirs["id"])
    print(f"     asleep it is {z and {k: z.get(k) for k in ('id', 'window', 'agentSpace', 'frozen')}}, was {theirs['id']}")
    say(not z or z["id"] == theirs["id"] or z["id"] not in held(), "after its sleep the agent's list has no such tab", )
    lists = script(f"JSON.stringify(await browser.tabs.list())"); print("     the agent lists it:", "agents.test" in lists)
    print("     and in the person's list it has a row:", bool(z and at(f"tab-{z['id']}")), sorted(held()))
    if z: call("browser.close", {"tabs": [z["id"]]}, soft=True)
unlike("after an agent"); part("an agent")

# --- copies
def pages_of(id): return {k: v for k, v in call("browser-native.tab-pages", {"tab": id}).items() if k in ("back", "forward", "entries", "pages")} or call("browser-native.tab-pages", {"tab": id})
def bare(p): return json.dumps({k: [(e["title"], e["url"]) for e in v] for k, v in p.items()}).replace(" ", "")
def copy_of(t, by_menu=True):
    before = {x["kept"] for x in all_tabs()}
    if by_menu:
        right(f"tab-{t['id']}")
        if not item("Duplicate tab"): return None
    else: call("browser-native.native", {"action": "duplicate", "tab": t["id"]})
    c = until(8, lambda: next((x for x in all_tabs() if x["kept"] not in before), None)); until(8, lambda: not by(c["kept"])["loading"]) if c else None; time.sleep(0.5)
    return by(c["kept"]) if c else None
def copied(what, t, c):
    """It stands right after its tab, in front, has its page and a name of its own."""
    t = by(t["kept"])
    good = c and c["url"] == t["url"] and c["index"] == t["index"] + 1 and c["window"] == t["window"] and c["active"] and c["kept"] != t["kept"]
    say(bool(good), f"{what}: the copy stands right after it, in front, with a name of its own" if good else f"{what}: {t} and the copy {c}")
    return good
deep = opens("http://deep.test/1")
for n in (2, 3, 4): call("browser-native.navigate", {"tab": deep["id"], "kind": "url", "url": f"http://deep.test/{n}"}); until(8, lambda: by_id(deep["id"])["title"] == f"deep {n}"); time.sleep(0.4)
for n in (3, 2): call("browser-native.navigate", {"tab": deep["id"], "kind": "back"}); until(8, lambda: by_id(deep["id"])["title"] == f"deep {n}"); time.sleep(0.4)
c = copy_of(by_id(deep["id"])); copied("two back of four pages", deep, c)
if c:
    say(bare(pages_of(c["id"])) == bare(pages_of(deep["id"])), f"its Back and Forward are its tab's: {bare(pages_of(c['id']))[:300]}")
    key("cmd [", 1.0); say(by_id(c["id"])["title"] == "deep 1" and by_id(deep["id"])["title"] == "deep 2", f"Back in the copy: {by_id(c['id'])['title']}, its tab stays at {by_id(deep['id'])['title']}")
    key("cmd ]", 1.0); key("cmd ]", 1.0); say(by_id(c["id"])["title"] == "deep 3", f"and Forward: {by_id(c['id'])['title']}"); shot("copy-deep")
    for t in (c, deep):
        call("browser.close", {"tabs": [t["id"]]}); time.sleep(0.8)
    key("cmd+shift t", 1.5); first = bool(by(deep["kept"])) and not by(c["kept"]); key("cmd+shift t", 1.5)
    say(first and bool(by(c["kept"])), "closed, both come back as themselves, the last closed first")
g = by(names["a tab in a group"]); call("browser-native.activate", {"tab": g["id"]}); time.sleep(0.5); c = copy_of(g)
if copied("in a group", g, c):
    say(bool(until(5, lambda: at(f"tab-{c['id']}"))), "it has a row"); shot("copy-in-group")
    x1, x2 = at(f"tab-{by(g['kept'])['id']}"), at(f"tab-{c['id']}"); say(bool(x1 and x2) and x1[0] == x2[0] and 0 < x2[1] - x1[1] < 60, f"under its tab in the group: {x1}, {x2}")
z = by(names["one of two with one address"]); call("browser-native.activate", {"tab": deep and by(deep["kept"])["id"]}); time.sleep(0.4); call("browser-native.freeze", {"tab": z["id"]}, soft=True); time.sleep(1); z = by(z["kept"])
c = copy_of(z); copied(f"asleep ({z.get('frozen')})", z, c); print(f"     its tab sleeps still: {by(z['kept']).get('frozen')}")
broken = opens("http://broken.test/"); c = copy_of(broken); copied("a page that failed", broken, c); shot("copy-failed")
words = opens("http://words.test/"); ask("move 800 230"); ask("click 800 230"); time.sleep(0.3); ask("type low water"); time.sleep(0.6); c = copy_of(words); copied("a page with words typed", words, c); shot("copy-words")
right_of, left_of = opens("http://east.test/"), opens("http://west.test/"); call("browser-native.split", {"tabs": [right_of["id"], left_of["id"]]}); time.sleep(1); n = len(all_tabs())
c = copy_of(by_id(left_of["id"])); now = all_tabs(); pairs = {}
for t in now:
    if t.get("split"): pairs.setdefault(t["split"], []).append(t["url"])
say(len(now) == n + 2 and sorted(map(tuple, pairs.values())) == [("http://east.test/", "http://west.test/")] * 2, f"of a split both halves, as a split of their own: {pairs}, {len(now) - n} new"); shot("copy-split")
m = by(names["a bookmark's tab"]); call("browser-native.activate", {"tab": m["id"]}); time.sleep(0.6); ask("wheel 100 500 3000"); time.sleep(0.6); row = f"bookmark-{book['id']}" if at(f"bookmark-{book['id']}") else None
if not row: say(False, f"the bookmark has no row: {[(e['key'], e['role'], e['at']) for e in els() if e['part'] == 'sidebar'][:14]}"); shot("no-bookmark-row")
else:
    right(row); print("     a bookmark's menu:", items())
    if "Duplicate tab" in items(): before = {x["kept"] for x in all_tabs()}; item("Duplicate tab"); c = until(6, lambda: next((x for x in all_tabs() if x["kept"] not in before), None))
    else: key("- esc"); c = copy_of(m, False)
    say(bool(c) and bool(until(5, lambda: at(f"tab-{c['id']}"))), "of a bookmark's tab: the copy is a row of its own among the open tabs"); shot("copy-bookmark")
ask("wheel 100 500 3000"); time.sleep(1); p = by(names["a pinned tab"]); print("     the pinned tab:", {k: p.get(k) for k in ("id", "frozen", "pinned", "index")}, at(f"pinned-tile-{p['id']}")); right(f"pinned-tile-{p['id']}"); shot("pinned-menu"); say(bool(items()) and "Duplicate tab" not in items(), f"a pinned tab's menu has no Duplicate: {items()}"); key("- esc")
# A person's tab an agent works in.
mine = opens("http://lent.test/"); script(f"await attach('{mine['id']}'); await page.title()"); c = copy_of(mine)
if copied("a tab an agent works in", mine, c):
    say(not c.get("agentSpace") and c["id"] not in json.dumps(call("browser.agent-activity")), "the copy is the person's, and no agent is said to work in it")
for bad_tab, what in ((mine["id"], "a person's tab"),):
    raw = post("/rpc", {"jsonrpc": "2.0", "id": 7, "method": "browser.native", "params": {"action": "duplicate", "tab": bad_tab}}, token); n = len(all_tabs()); time.sleep(0.5)
    say("error" in raw, f"an agent may not copy {what}: {json.dumps(raw)[:200]}")
unlike("after the copies"); part("copies")

# --- private
had = [t["kept"] for t in all_tabs()]; key("cmd+shift n", 2.5); ask("other-window"); time.sleep(0.8); key("cmd l", 0.3); ask("type http://secret-page.test/"); key("- enter", 2.0)
now = [t["kept"] for t in all_tabs() if t.get("profile") != "private"]; say(now == had, "the normal window has what it had" if now == had else f"the normal window had {len(had)} tabs and has {len(now)}: new {[(t['url'], t['profile']) for t in all_tabs() if t['kept'] in set(now) - set(had)]}, gone {len(set(had) - set(now))}")
hidden = until(8, lambda: next((t for t in all_tabs() if t.get("profile") == "private" and "secret" in t["url"]), None)); say(bool(hidden) and bool(hidden.get("kept")), f"a private tab has a name: {bool(hidden)}")
if hidden:
    say("kept" in json.dumps(hidden) and hidden["kept"] not in json.dumps(call("browser.tabs", {})), "one who may not see the window is not told it"); time.sleep(3)
    say(not files_with(hidden["kept"]), f"it is in no file while the window is open: {files_with(hidden['kept'])[:5]}")
    ask("key-window"); ask("menu Close Window"); until(6, lambda: not by(hidden["kept"])); ask("key-window"); time.sleep(3)
    say(not files_with(hidden["kept"]), f"nor when it is closed: {files_with(hidden['kept'])[:5]}"); key("cmd+shift t", 1.5); say(not by(hidden["kept"]), "and ⇧⌘T does not bring it back")
part("private")

call("browser-native.activate", {"tab": by(names["a page"])["id"] if by(names["a page"]) else all_tabs()[0]["id"]}); time.sleep(1)
gone_last = closes("http://shut.test/"); what_of = {v: k for k, v in names.items()}
json.dump({"gone": gone_last, "private": hidden["kept"] if hidden else "nothing-was-private", "open": [{"what": what_of.get(t["kept"], t["title"] or t["url"]), "id": t["id"], "kept": t["kept"], "url": t["url"], "pinned": t["pinned"]} for t in tabs() if t.get("profile") != "private" and not t.get("agentSpace")]}, open(BOOK, "w"))
time.sleep(4); ask("key cmd q"); say(bool(until(20, gone)), "quit"); done()
