#!/usr/bin/env python3
"""whose.py <run> <pid>: a walk for chromium.sh (TRY=whose.py). Whose a tab is: those a page in an agent's tab
opens are that agent's and leave the person's in front (#2109), and still are once Browser's program was killed (#2108). Every
site is this file's own server, which the browser has as its proxy."""
import http.server, json, os, signal, subprocess, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, call, done, part, ready, say, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

OPENS = """<!doctype html><title>opens</title><style>a,button{display:block;margin:20px;font-size:24px}</style>
<a id=blank target=_blank href="http://kid.test/blank">Blank</a><a id=rel target=_blank rel=opener href="http://kid.test/rel">Rel</a>
<button id=tab onclick="window.open('http://kid.test/tab')">Tab</button><button id=focus onclick="window.open('http://kid.test/focus').focus()">Focus</button>
<button id=later onclick="const kid = window.open('http://kid.test/later', 'kid'); setTimeout(() => kid.focus(), 700)">Later</button>
<button id=popup onclick="window.open('http://kid.test/popup', '', 'width=400,height=300')">Popup</button>"""
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        body = (OPENS if host == "opens.test" else f"<!doctype html><title>{host}</title>").encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
tabs = lambda: call("browser-native.tabs")["tabs"]
front = lambda: next((t["url"] for t in tabs() if t["active"]), "")

# --- the tabs an agent's page opens
def post(path, body, token):
    r = urllib.request.Request(app.hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=130) as a: return json.load(a)
agent = post("/mcp/token", {"thread": "walk"}, app.hub["token"])["token"]
def script(source):
    told = post("/mcp", {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": source}}}, agent)
    return told["error"]["message"] if "error" in told else "".join(part.get("text", "") for part in told["result"]["content"])
call("browser.open", {"url": "http://mine.test/", "newTab": True})
until(10, lambda: front() == "http://mine.test/")
script("await open('http://opens.test/')")
def held(): return {tab for space in call("browser.space-list")["spaces"] for tab in space["tabs"]}
for kind in ("blank", "rel", "tab", "focus", "later", "popup"):
    script(f"await page.locator('#{kind}').click()")
    url = f"http://kid.test/{kind}"
    if kind == "popup":
        came = until(8, lambda: next((p for p in call("browser-native.tabs").get("popups", []) if p["url"] == url), None))
        say(bool(came) and bool(came.get("opener")), f"a popup says who opened it: {came}")
    else:
        came = until(8, lambda: next((t for t in tabs() if t["url"] == url), None))
        say(bool(came) and bool(came.get("opener")) and came["id"] in held(), f"a tab opened by {kind} is the agent's: opener {came and came.get('opener')}, {came and came['id']} in {sorted(held())}")
    time.sleep(1)
    say(front() == "http://mine.test/", f"after {kind} the person's tab is still in front: {front()}")
def rows(): return {t["name"] for t in json.loads(ask("see")[3:])["screen"]["els"] if t["part"] == "sidebar"}
say(not [r for r in rows() if "kid.test" in r or r == "opens"], f"none is in the person's list: {sorted(rows())}")

# --- Browser's program is killed
def program():
    for line in subprocess.run(["ps", "-axo", "pid=,command="], capture_output=True, text=True).stdout.splitlines():
        pid, command = line.split(None, 1)
        if app.run in command and "/browser/" in command and "Helper" not in command and "Chromium" not in command: return int(pid), command
before, was = held(), program()
if not was: say(False, "Browser's program is not found")
else:
    os.kill(was[0], signal.SIGKILL)
    until(15, lambda: (now := program()) and now[0] != was[0])
    after = until(15, lambda: (s := call("browser.space-list", soft=True)) and {tab for one in s["spaces"] for tab in one["tabs"]})
    say(after == before, f"the agent's tabs are its own after a restart: {before}, then {after}")
    time.sleep(1.5)
    say(not [r for r in rows() if "kid.test" in r or r == "opens"], f"and none came into the person's list: {sorted(rows())}")

part("played")
done()
