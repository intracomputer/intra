#!/usr/bin/env python3
"""quiet.py <run> <pid>: a walk for chromium.sh (TRY=quiet.py). A page that plays in an agent's tab is silent, through a navigation and in what it
opens, until the person looks at it, and again after; the person's own tab of that site plays on. Every site is this file's own server."""
import http.server, json, os, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import call, done, part, ready, say, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

TONE = """<!doctype html><title>still</title><button id=play>Play</button><button id=kid onclick="window.open('/kid')">Kid</button><button id=pop onclick="window.open('/pop', '', 'width=420,height=320')">Pop</button><script>
play.onclick = () => { const a = new AudioContext(), o = a.createOscillator(); o.connect(a.destination); o.start(); setInterval(() => { if (a.currentTime > 0.5) document.title = 'plays' }, 100) }</script>"""
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(TONE))); self.end_headers(); self.wfile.write(TONE.encode())
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
def post(path, body, token):
    r = urllib.request.Request(app.hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=130) as a: return json.load(a)
agent = post("/mcp/token", {"thread": "walk"}, app.hub["token"])["token"]
def script(source): return post("/mcp", {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": source}}}, agent)
def tab(path): return next((t for all in [call("browser-native.tabs")] for t in all["tabs"] + all.get("popups", []) if t["url"] == f"http://tone.test{path}"), None)
def is_heard(path, wanted, what):
    until(5, lambda: tab(path)["audible"] == wanted)
    if not wanted: time.sleep(1)
    t = tab(path)
    say(t["audible"] == wanted and t["title"] == "plays" and not t["muted"], f"{what}: {'heard' if t['audible'] else 'silent'}, its page {t['title']}, its site {'muted' if t['muted'] else 'not muted'}")
def plays(path):
    script("await page.locator('#play').click()"); until(10, lambda: (t := tab(path)) and t["title"] == "plays")

mine = call("browser.open", {"url": "http://mine.test/", "newTab": True})["tab"]["id"]
# First that the walk can hear at all.
own = call("browser.open", {"url": "http://tone.test/own", "newTab": True})["tab"]["id"]
script(f"await attach('{own}')"); plays("/own")
is_heard("/own", True, "the person's own tab")
call("browser.activate", {"tab": mine})
is_heard("/own", True, "the person's own tab, behind")
script("await open('http://tone.test/one')"); plays("/one")
is_heard("/one", False, "an agent's tab that plays, behind")
script("await page.goto('http://tone.test/two')"); plays("/two")
is_heard("/two", False, "after it went to another page")
call("browser.activate", {"tab": tab("/two")["id"]})
is_heard("/two", True, "once the person looks at it")
call("browser.activate", {"tab": mine})
is_heard("/two", False, "after the person left it")
script("await page.locator('#kid').click()"); until(8, lambda: tab("/kid"))
script(f"await attach('{tab('/kid')['id']}')"); plays("/kid")
is_heard("/kid", False, "a page that the agent's page opened")
call("browser.activate", {"tab": tab("/kid")["id"]})
is_heard("/kid", True, "that one, once the person looks at it")
call("browser.activate", {"tab": mine})
script("await attach('%s'); await page.locator('#pop').click()" % tab("/two")["id"]); until(8, lambda: tab("/pop"))
script(f"await attach('{tab('/pop')['id']}')"); plays("/pop")
is_heard("/pop", False, "a small window that the agent's page opened, behind")
# A script in a terminal comes with the person's own token, and is an agent's all the same.
def terminal(source): return call("browser.run", {"script": source})
front = next(t["id"] for t in call("browser-native.tabs")["tabs"] if t["active"])
terminal("await open('http://tone.test/shell')"); until(8, lambda: tab("/shell"))
terminal("await attach(); await page.locator('#play').click()"); until(10, lambda: tab("/shell")["title"] == "plays")
is_heard("/shell", False, "a page that a script in a terminal opened")
say(next(t["id"] for t in call("browser-native.tabs")["tabs"] if t["active"]) == front, "the page in front stayed in front")
call("browser.close", {"tabs": [tab("/shell")["id"]]})
# Closing never leads to an agent's tab.
def shown(): return next(t for t in call("browser-native.tabs")["tabs"] if t["active"])
near = call("browser.open", {"url": "http://near.test/", "newTab": True})["tab"]["id"]
script("await open('http://tone.test/after', {newTab: true})"); until(8, lambda: tab("/after"))
def lands(closed, wanted, what):
    call("browser.activate", {"tab": closed}); until(5, lambda: shown()["id"] == closed)
    call("browser.close", {"tabs": [closed]}); until(8, lambda: shown()["id"] != closed); time.sleep(1)
    say(wanted(shown()), f"{what}: on {shown()['url']}")
lands(near, lambda t: "tone.test/own" in t["url"] or "mine.test" in t["url"], "the person's tab beside an agent's closed")
for t in call("browser-native.tabs")["tabs"]:
    if t["id"] not in (mine,) and "tone.test/own" in t["url"]: call("browser.close", {"tabs": [t["id"]]})
until(8, lambda: not tab("/own"))
lands(mine, lambda t: ".test" not in t["url"], "the person's last tab closed, agents' ones stay")
part("played")
done()
