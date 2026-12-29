#!/usr/bin/env python3
"""preferences.py <run> <pid>: a walk for chromium.sh (TRY=preferences.py). The browser's own settings from our page: set by a press, there
after the app was quit and started again, and one an extension holds. Then the box searches with the engine in use. Every site is this
file's own server, which the browser has as its proxy. It never presses the default browser nor the folder: macOS would ask."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, attempt, call, done, els, gone, outside, part, press, ready, say, shot, until
PARTS = ("set", "after a restart", "held by an extension")  # chromium.sh fails a walk of which one was never played

asked = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", ""); asked.append(host + self.path); page = b"<!doctype html><title>found</title>"
        self.send_response(200 if host.endswith(".test") else 404); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def now(): return call("browser-native.preferences")
def engine(): return next((e["name"] for e in now()["engines"] if e["id"] == now()["engine"]), None)
def codes(): return [l["code"] for l in now()["languages"]]
def page():
    if not at("settings-tab-Browsing"): ask("key cmd ,")
    press("settings-tab-Browsing"); until(5, lambda: at("engine-pick"))
def words(): return [e["name"] for e in els() if e["name"]]
def quit():
    try: ask("menu Quit Intra")
    except OSError: pass
    say(until(25, gone), "the app is gone after Quit from its menu")

turn = os.environ.get("WALK_AGAIN", "0"); until(15, lambda: attempt("browser-native.preferences").get("result"))
if turn == "0":
    page(); before = now()
    press("engine-pick"); press("Kagi"); say(until(4, lambda: engine() == "Kagi"), f"the engine is the one pressed: {engine()}")
    press("spelling-on"); say(until(4, lambda: now()["checksSpelling"] != before["checksSpelling"]), "the spelling check is turned round")
    press("asks-on"); say(until(4, lambda: now()["asksWhere"] != before["asksWhere"]), "so is the question where to save")
    press("language-add-open"); time.sleep(0.5); ask("type portug"); time.sleep(0.8); ask("key - enter")
    say(until(4, lambda: len(codes()) == len(before["languages"]) + 1), f"a language is added: {codes()}")
    was = now()
    for bad in ({"engine": "2"}, {"checksSpelling": True, "engine": "nobody has this one"}, {"nothing": True}):
        got = outside("browser-native.preferences-set", bad); say("error" in got and now() == was, f"with no press nothing is set, {bad}: {got.get('error')}")
    with open(os.path.join(sys.argv[1], "was"), "w") as f: f.write(repr((engine(), was["checksSpelling"], was["asksWhere"], codes())))
    time.sleep(1); part("set"); quit(); done()

was = eval(open(os.path.join(sys.argv[1], "was")).read())
got = (engine(), now()["checksSpelling"], now()["asksWhere"], codes())
if turn == "1":
    say(got == was and not now()["held"], f"all four are as they were left: {got}, left as {was}"); page(); say("Kagi" in words(), "and the page says so"); shot("again")
    part("after a restart"); quit(); done()
say(engine() == "Quick Find" and any(h["setting"] == "engine" and h.get("name") == "Quick Find" for h in now()["held"]), f"the extension has the engine, and it is told: {now()['held']}, {engine()}")
say(got[1:] == was[1:], "nothing else went with it"); page()
say(any("Quick Find" in w for w in words()), f"the page names who holds it: {[w for w in words() if 'Quick' in w]}"); shot("held")
state = next(e.get("state") for e in els() if e["key"] == "engine-pick"); press("engine-pick"); time.sleep(0.5)
say("disabled" in (state or ()) and not at("Kagi") and engine() == "Quick Find", f"its list does not open: {state}")
ask("key - esc"); time.sleep(0.5); ask("key cmd t"); time.sleep(0.8); ask("key cmd l"); ask("type zebra lamp"); time.sleep(0.5); ask("key - enter")
say(until(10, lambda: any(a.startswith("find.test") and "/?q=zebra" in a for a in asked)), f"Enter searches with it: {[a for a in asked if 'find' in a]}; the tabs: {[(x['url'], x['active']) for x in call('browser-native.tabs')['tabs']]}"); shot("searched")
part("held by an extension"); done()
