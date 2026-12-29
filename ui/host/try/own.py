#!/usr/bin/env python3
"""own.py <run> <pid>: a walk for chromium.sh (TRY=own.py) beside the app. A scripted agent keeps the person's own things
in the real browser: it lists made-up bookmarks, makes a folder and moves three into it, which the sidebar shows at once;
it deletes only what the person approves; it works their tabs, history, New Tab's sites and settings, and one undo takes
that back; and what is on a locked site or in the private window stays
unseen (#2572). Every site is made up, this file's own server, which the browser has as its proxy. Exits 1 when something failed; the pictures
stay in TRY_OUT."""
import http.server, json, os, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, call, done, out, part, ready, shot, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

def say(ok, what, got=""): app.say(ok, what if ok else f"{what}\n     {str(got)[:900]}")

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        name = host[:-5].title() + self.path[self.path.find("/", 8):].replace("/", " ")
        page = f"<!doctype html><title>{name}</title><p>lemon, lemon and lemon</p>".encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

ready()
def post(path, body, token):
    r = urllib.request.Request(app.hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=130) as a: return json.load(a)
work = os.path.join(out, "Recipes"); os.makedirs(work, exist_ok=True)
CHAT = call("threads.start", {"provider": "mock", "cwd": work, "title": "Sort the recipes", "text": "/say Done."})["thread"]["id"]
WHO = f"chat:{CHAT}"
agent = post("/mcp/token", {"thread": CHAT}, app.hub["token"])["token"]
def script(source):
    told = post("/mcp", {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": source}}}, agent)
    if "error" in told: return told["error"]["message"]
    return "".join(p.get("text", "") for p in told["result"]["content"])
def later(source):
    got = []
    t = threading.Thread(target=lambda: got.append(script(source))); t.start()
    return lambda: (t.join(60), got[0] if got else "no answer")[1]
def see(key): return next((e["at"] for e in json.loads(ask("see")[3:])["screen"]["els"] if e["key"] == key), None)
def row(key, cap=4): return until(cap, lambda: see(key))
def press(key):
    at = row(key) or [0, 0, 0, 0]
    return ask(f"hclick {at[0] + at[2] / 2} {at[1] + at[3] / 2}")
def folders(): return {f["title"]: [i["title"] for i in f["items"]] for f in call("browser-native.bookmarks")["folders"]}

ask("key ctrl 1"); time.sleep(0.6)

# --- bookmarks
for title, url, folder in (("Lemon tart", "https://food.invalid/tart", None), ("My bank", "https://www.chase.com/", None), ("Rye bread", "https://food.invalid/rye", None), ("Tides", "https://sea.invalid/", "Reading"), ("Onion soup", "https://food.invalid/soup", "Reading"), ("Card", "https://chase.com/card", "Money")):
    call("browser-native.bookmark-add", {"title": title, "url": url, **({"folderId": folder} if folder else {})})
said = script("JSON.stringify(await browser.bookmarks.list())")
say("Onion soup" in said and "Looked at the bookmarks" in said, "the agent lists the bookmarks, and the chat is told", said)
say("chase" not in said and "My bank" not in said, "a locked site's are not in it", said)
shot("bookmarks-before")
said = script("const recipes = await browser.bookmarks.addFolder('Recipes'); const moved = await browser.bookmarks.move(await browser.bookmarks.search('food'), recipes); recipes.id")
say("moved 3 bookmarks to “Recipes”" in said, "it makes a folder and moves three into it", said)
say(folders().get("Recipes") == ["Lemon tart", "Rye bread", "Onion soup"], "they are in the browser's own bookmarks", folders())
made = next((f["id"] for f in call("browser-native.bookmarks")["folders"] if f["title"] == "Recipes"), "")
since = time.time()
head = f"bookmark-folder-{made}-head"
say(row(head), f"the sidebar shows the folder ({(time.time() - since) * 1000:.0f} ms after the answer)", ask("see"))
moved = [i["id"] for f in call("browser-native.bookmarks")["folders"] if f["id"] == made for i in f["items"]]
say(until(4, lambda: not any(see(f"bookmark-{i}") for i in moved)), "the three left where they were", ask("see"))
press(head)
under = lambda: (top := see(head)) and all((at := see(f"bookmark-{i}")) and at[1] > top[1] for i in moved)
say(until(4, under), "opened, the folder holds the three", ask("see"))
shot("bookmarks-after")

# --- the person's answer
# The hub takes it from a press in the window alone, and a yes counts only once the question stood long enough to be read.
CARD = f"tab-{WHO}"
def yes(key): row(key); time.sleep(1.5); press(key)
def in_chat(key):
    ask("key ctrl 2"); there = row(key, 6)
    if there: yes(key); until(6, lambda: not see(key))
    ask("key ctrl 1"); time.sleep(0.4)
    return there
def reply(action):
    asked = until(6, lambda: next((c["step"] for c in call("browser.agent-activity")["control"] if c["tab"] == WHO), None))
    return asked if asked and in_chat(f"approval-{'accept' if action == 'approve' else 'decline'}-{CARD}") else ""
def undo(): return "undone" if in_chat(f"approval-accept-undo-{WHO}") else "error: no undo is offered"
answer = later("await browser.bookmarks.remove(await browser.bookmarks.search('rye'))")
ask("key ctrl 2"); time.sleep(0.6)
named = lambda: next((e["key"] for e in json.loads(ask("see")[3:])["screen"]["els"] if e["part"] == "sidebar" and "Sort the recipes" in (e["name"], e["text"])), None)
press(until(5, named) or "the chat's row")
say(row(f"approval-accept-{CARD}") and "Delete the bookmark “Rye bread”" in ask("see"), "the person is asked in the chat, with what goes", ask("see"))
shot("asked-in-chat"); press(f"approval-decline-{CARD}")
said = answer()
say("the person said no" in said and "Rye bread" in folders()["Recipes"], "refused, nothing is deleted", said)
answer = later("await browser.bookmarks.remove(await browser.bookmarks.search('rye'))")
yes(f"approval-accept-{CARD}")
said = answer()
say("deleted 1 bookmark" in said and folders().get("Recipes") == ["Lemon tart", "Onion soup"], "approved, it is gone and the rest stays", said)
script("await browser.bookmarks.add({title: 'Plum jam', url: 'https://food.invalid/jam'})")
say(row(f"approval-accept-undo-{WHO}"), "the chat offers what changed back", ask("see"))
shot("undo-in-chat"); press(f"approval-accept-undo-{WHO}")
say(until(5, lambda: not any("Plum jam" in f for f in folders().values())) and until(4, lambda: not see(f"approval-accept-undo-{WHO}")), "one press there takes it back, and it is offered no more", folders())
# A folder with a folder between its bookmarks, as the browser itself has it: gone, and back in the same order.
native = lambda verb, **given: call(f"browser-native.{verb}", given)
trips = native("folder-add", title="Trips", index=1)["folder"]["id"]
native("bookmark-add", folderId=trips, title="Ferry", url="https://sea.invalid/ferry")
rome = native("folder-add", title="Rome", parentId=trips)["folder"]["id"]
native("bookmark-add", folderId=rome, title="Forum", url="https://rome.invalid/forum")
native("bookmark-add", folderId=trips, title="Train", url="https://rail.invalid/")
twin = native("bookmark-add", title="Ferry home", url="https://sea.invalid/ferry")["bookmark"]["id"]
native("bookmark-move", bookmarkId=twin, folderId=trips, index=9)  # the same address twice
def shape():
    all = native("bookmarks")["folders"]; name = {f["id"]: f["title"] for f in all}
    return sorted((f["title"], name.get(f.get("parentId"), f.get("parentId", "")), f.get("index", -1), [(i["title"], i["url"]) for i in f["items"]]) for f in all)
before = shape()
answer = later("await browser.bookmarks.rename(await browser.bookmarks.search('train'), 'Night boat'); await browser.bookmarks.removeFolder('Trips')")
say(row(f"approval-accept-{CARD}") and "Delete the bookmarks folder “Trips” with 1 folder and 4 bookmarks" in ask("see"), "a folder is asked for with what is in it", ask("see"))
shot("folder-asked"); yes(f"approval-accept-{CARD}")
said = answer()
say("deleted the bookmarks folder “Trips”" in said and not {"Trips", "Rome"} & set(folders()), "approved, it is gone with all in it", (said, folders()))
press(f"approval-accept-undo-{WHO}")
say(until(8, lambda: shape() == before), "one press makes it again, each thing in its place and by its old name", (before, shape()))
ask("key ctrl 1"); time.sleep(0.6)

# --- the person's tabs, with one undo
def person(url): return call("browser.open", {"url": url, "newTab": True})["tab"]["id"]
def tabs(): return {t["id"]: t for t in call("browser-native.tabs")["tabs"]}
tart, rye, tide = person("http://food.test/tart"), person("http://food.test/rye"), person("http://sea.test/tide")
until(10, lambda: all(tabs()[t]["title"].startswith(("Food", "Sea")) for t in (tart, rye, tide)))
said = script("JSON.stringify(await browser.tabs.list())")
say(all(t in said for t in ("food.test/tart", "food.test/rye", "sea.test/tide")), "the agent lists the person's tabs", said)
said = script(f"await browser.tabs.group(['{tart}', '{rye}'], 'Recipes'); await browser.tabs.pin('{tide}'); (await browser.tabs.open('http://pear.test/')).id")
say(tabs()[tide].get("pinned") and any("pear.test" in t["url"] for t in tabs().values()), "it groups two, pins one and opens one", said)
say(until(4, lambda: "Recipes" in ask("see").split("bookmark-folder")[0] or ask("see").count("Recipes") > 1), "the sidebar shows the group", ask("see"))
shot("tabs-after")
until(10, lambda: any("pear.test" in t["url"] and not t.get("loading") for t in tabs().values()))
said = undo()
say("error" not in said and not tabs()[tide].get("pinned") and not any("pear.test" in t["url"] for t in tabs().values()), "one undo takes all three back", (said, tabs()))
script("await browser.tabs.open('http://pear.test/')")
kept = until(10, lambda: next((i for i, t in tabs().items() if "pear.test" in t["url"] and not t.get("loading")), None))
call("browser.navigate", {"tab": kept, "kind": "url", "url": "http://pear.test/more"})
until(10, lambda: tabs()[kept].get("canGoBack"))
said = undo()
say(kept in tabs(), "a tab the person went on in stays after an undo", said)
answer = later(f"await browser.tabs.close(['{tart}', '{rye}'])")
asked = reply("approve")
say(asked.startswith("close 2 tabs: "), "closing asks, with which", asked)
said = answer()
say(tart not in tabs() and rye not in tabs(), "approved, both are closed", said)
other = post("/mcp/token", {"thread": "other"}, app.hub["token"])["token"]
post("/mcp", {"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": "await open('http://theirs.test/'); await page.close()"}}}, other)
listed = until(6, lambda: any("theirs.test" in t["url"] for t in call("browser-native.closed-tabs")["entries"]))
said = script("JSON.stringify(await browser.tabs.closed())")
say("food.test/rye" in said and "theirs.test" not in said, f"the closed tabs have no other agent's (the browser itself lists it: {bool(listed)})", said)

# --- history, New Tab's sites
answer = later("JSON.stringify([await browser.history.search('food'), await browser.sites.list()])")
asked = reply("approve")
say(asked.startswith("see your history"), "history is asked for", asked)
said = answer()
say("food.test/tart" in said, "then it is told", said)
answer = later("await browser.history.remove('http://food.test/tart')")
asked = reply("approve"); said = answer()
say(asked.startswith("delete the page") and not call("browser-native.history-query", {"query": "tart", "limit": 10})["rows"], "a page is deleted when they say so", (asked, said))
said = script("await browser.sites.add({title: 'Plums', url: 'http://plum.test/'})")
say("Plums" in json.dumps(call("browser.top-sites")), "it puts a site on New Tab", said)
said = undo()
say("Plums" not in json.dumps(call("browser.top-sites")), "and an undo takes it off", said)

# --- a page, the extensions, the settings
said = script("await open('http://food.test/lemon'); JSON.stringify(await page.find('lemon'))")
say('"total":3' in said.replace(" ", ""), "it finds in its page", said)
said = script("JSON.stringify(await browser.extensions.list())")
say("Looked at which extensions are on" in said, "it lists the extensions", said)
answer = later("await browser.settings.set({suggestEnabled: true})")
asked = reply("takeOver"); answer()
say("goes to Google" in asked and not call("browser.settings")["suggestEnabled"], "search suggestions ask first, and stay off after a no", asked)
said = script("await browser.settings.set({addressInSidebar: true})")
say(call("browser.settings")["addressInSidebar"], "it moves the address to the sidebar", said)
time.sleep(1); shot("address-in-sidebar")
say("error" not in undo() and not call("browser.settings")["addressInSidebar"], "and an undo moves it back")

# --- the private window
call("browser-native.native", {"action": "private-window"})
until(8, lambda: call("browser-native.profile-shown")["profile"] == "private")
said = script("JSON.stringify(await browser.bookmarks.addFolder('Trips'))")
say("error" not in said and "Trips" in str(call("browser-native.bookmarks")) and "rivate" not in said, "with the private window in front the agent adds a folder as ever, and hears nothing of that window", said)

part("played")
done()
