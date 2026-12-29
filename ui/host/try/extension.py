#!/usr/bin/env python3
"""extension.py <run> <pid>: a walk for chromium.sh (TRY=extension.py). An extension's button in the header, used like a
person (#2568): the uBlock Origin the browser brings, and a second extension with a popup. Every site is this file's own
server, which the browser has as its proxy: nothing here reaches the network. Exits 1 when something failed."""
import http.server, json, os, signal, subprocess, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, part, ready, say, shot, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

BLOCKER, BAR = "uBlock Origin", "Intra Fixture Bar"
AD = "ib.adnxs.com"  # a host every ad list has
asked = []

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "").split(":")[0]
        asked.append(host)
        if host == AD: return self.give("text/javascript", "document.title = 'Ad shown'; document.body.append('BUY THIS')")
        if not host.endswith(".test"): return self.send_error(404)
        self.give("text/html; charset=utf-8", f"<!doctype html><title>No ad</title><h1>News</h1><script src='http://{AD}/ttj?id=1'></script>")
    def give(self, kind, words):
        self.send_response(200); self.send_header("Content-Type", kind); self.send_header("Cache-Control", "no-store"); self.send_header("Content-Length", str(len(words)))
        self.end_headers(); self.wfile.write(words.encode())
    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

ready()

def see(key):
    """Where the piece of ours with this key stands: x, y, w, h."""
    return next((e["at"] for e in json.loads(ask("see")[3:])["screen"]["els"] if e["key"] == key), None)
def press(key, how="hclick"):
    at = until(5, lambda: see(key))
    if not at: say(False, f"{key} is there to press"); return
    ask(f"{how} {at[0] + at[2] / 2} {at[1] + at[3] / 2}")
def popup():
    """The window over ours, from our top left corner: x, y, w, h."""
    fx, fy, fw, fh = map(float, ask("frame").split()[1:])
    for one in ask("windows").removeprefix("ok ").split():
        if not one.startswith("NativeWidgetMac"): continue
        x, y, size = one.split(":")[2].split(","); w, h = map(float, size.split("x"))
        return (float(x) - fx, fy + fh - float(y) - h, w, h)
def opens(key, name, what, most=(500, 700)):
    """A press on `key` opens the popup under the piece `name`, whole and in our window."""
    press(key)
    p, b = until(8, lambda: (p := popup()) and p[2] > 60 and p[3] > 60 and p), see(name)
    say(bool(p) and abs(p[1] - b[1] - b[3]) < 14 and p[0] < b[0] + b[2] / 2 < p[0] + p[2] and p[0] >= 0 and p[0] + p[2] <= 1441 and p[2] <= most[0] and p[3] <= most[1], f"{what} opens its popup under its button: button {b}, popup {p}, windows {ask('windows all')}")
    ask("float-key-window")  # as macOS makes it when it opens in front of the person
    return p
def again(key, name, what):
    """A second press on `key` closes the popup and leaves it closed; the next one, at once after, opens it."""
    press(key); say(bool(until(3, lambda: not popup())), f"a second press on {what} closes its popup")
    time.sleep(1); say(not popup(), "and it is still closed a second later")
    opens(key, name, f"{what}, a third time")
    press(key); until(3, lambda: not popup()); opens(key, name, f"{what}, pressed again at once after it closed"); press(key)
    say(bool(until(3, lambda: not popup())), "one more press closes it")
def escape(): ask("floatkey - esc"); say(bool(until(3, lambda: not popup())), "Escape closes it"); ask("key-window")
def outside(): ask("hclick 500 600"); say(bool(until(3, lambda: not popup())), "a press on the page closes it")
def shown(id): return next((x for x in call("browser.extension-list")["extensions"] if x["id"] == id), {})
def title(): return next(t["title"] for t in call("browser.tabs")["tabs"] if t["id"] == tab)

found = {}
until(10, lambda: found.update({x["name"]: x["id"] for x in call("browser.extension-list")["extensions"]}) or len(found) == 2)
say(set(found) == {BLOCKER, BAR}, f"both extensions are there: {found}")
ublock, bar = found[BLOCKER], found[BAR]
tab = call("browser.open", {"url": "http://news.test/", "newTab": True})["tab"]["id"]
until(10, lambda: shown(ublock).get("badge") == "1")
x = shown(ublock)
say(x["pinned"] and x["badge"] == "1" and os.path.isfile(x["icon"]), f"uBlock has its own icon and counts what it blocked: {x}")
say(title() == "No ad" and AD not in asked, "the ad is not asked for")
shot("page")

button = f"ext-{ublock}"
opens(button, button, "uBlock's button")
shot("popup")
outside()
opens(button, button, "uBlock's button, once more"); escape()
opens(button, button, "uBlock's button, after Escape"); again(button, button, "uBlock's button")

def power():
    """Its big switch, a third of the way down on the middle line."""
    p = popup(); ask(f"hclick {p[0] + p[2] / 2} {p[1] + 100}")
for turned, word in (("off", "Ad shown"), ("on", "No ad")):
    opens(button, button, f"uBlock's button, to turn it {turned}"); time.sleep(0.4)
    asked.clear(); power(); time.sleep(0.6); shot("turned-" + turned)
    escape()
    call("browser-native.navigate", {"tab": tab, "kind": "reload"})
    say(until(8, lambda: title() == word) and (AD in asked) == (turned == "off"), f"turned {turned} for this site and loaded again, the page says {title()!r}; asked for {asked}")

press(button, "rclick")
say(bool(until(3, lambda: see("unpin") and see("manage"))), "a right press gives its menu"); shot("menu"); ask("key - esc")
say(bool(until(3, lambda: not see("unpin"))), "Escape closes it")
press("ext-menu-button")
say(bool(until(3, lambda: see(f"ext-row-{ublock}") and see(f"ext-row-{bar}"))), "the list has both"); shot("list")
opens(f"ext-row-{ublock}", button, "uBlock's row in the list"); escape()
press("ext-menu-button"); until(3, lambda: see(f"ext-row-{bar}"))
opens(f"ext-row-{bar}", "ext-menu-button", "the row of one with no button of its own"); escape()
press("ext-menu-button"); until(3, lambda: see(f"ext-row-{bar}"))
press(f"ext-row-{bar}-act-pin"); until(5, lambda: see(f"ext-{bar}")); ask("key - esc"); time.sleep(0.4)
opens(f"ext-{bar}", f"ext-{bar}", "the other extension's own button"); shot("other"); outside()
opens(f"ext-{bar}", f"ext-{bar}", "the other extension's button, once more"); again(f"ext-{bar}", f"ext-{bar}", "the other extension's button")

press("agent-lock-toggle"); time.sleep(0.5); shot("agents-out"); press("agent-lock-toggle")

def dies():
    """uBlock's process ends, as when macOS takes its memory; the other extension has none."""
    asks = subprocess.run(["ps", "-axo", "pid=,ppid=,command="], capture_output=True, text=True).stdout.splitlines()
    mine = [int(p.split()[0]) for p in asks if p.split()[1] == sys.argv[2] and "--extension-process" in p]
    for p in mine: os.kill(p, signal.SIGKILL)
    return bool(mine) and bool(until(3, lambda: shown(ublock).get("stopped")))
for n in range(1, 5):
    gone = dies(); x = shown(ublock); since = time.time()
    say(gone and x.get("pinned") and os.path.isfile(x["icon"]) and bool(see(button)), f"its process dead ({n}), uBlock keeps its button, its icon and its place in the list: {x}")
    if n == 1: shot("dead")
    back = until(9, lambda: (x := shown(ublock)) and not x.get("stopped"))
    say(bool(back) and os.path.isfile(shown(ublock)["icon"]), f"it is back by itself with its icon, {time.time() - since:.1f} s later")
    time.sleep(0.5)
gone = dies(); since = time.time()
opens(button, button, "uBlock's button, its process dead,")
say(gone and not shown(ublock).get("stopped"), f"the press started it, {time.time() - since:.1f} s after it died"); escape()
for act, pinned in (("unpin", False), ("pin", True)):
    gone = dies()
    said = call("browser.extension", {"id": ublock, "action": act}, soft=True)
    say(gone and bool(said) and bool(until(3, lambda: (x := shown(ublock)) and x["pinned"] == pinned and not x.get("stopped") and bool(see(button)) == pinned)), f"{act} works on it with its process dead: {said}, {shown(ublock)}")
    time.sleep(0.5)
# A page asked for while it starts waits until it filters, as the first pages of the app's own start do.
gone = dies(); asked.clear()
until(9, lambda: not shown(ublock).get("stopped"))
early = call("browser.open", {"url": "http://early.test/", "newTab": True})["tab"]["id"]
until(8, lambda: "early.test" in asked); time.sleep(1)
say(gone and "early.test" in asked and AD not in asked, f"a page opened while uBlock starts has no ad; asked for {asked}")
part("played")
done()
