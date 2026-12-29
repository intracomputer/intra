#!/usr/bin/env python3
"""seen.py <run> <pid>: a walk for chromium.sh (TRY=seen.py) beside the app. An agent's script in the real
browser reads what a made-up page asked the network for and takes a movie of itself working there; then every guard of both
is tried, at the agent's door and at the browser's own (#2543). Every site is this file's own server, which the browser has
as its proxy: nothing here reaches the network. Exits 1 when something failed; the movies and some of their pictures stay in
TRY_OUT."""
import http.server, json, os, re, shutil, subprocess, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, attempt, part, press, ready, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played
run, pid = sys.argv[1], int(sys.argv[2])
out = os.environ["TRY_OUT"]
bad = 0
def say(ok, what, got=""):
    global bad
    bad += not ok
    print(("ok   " if ok else "FAIL ") + what + ("" if ok else f"\n     {str(got)[:900]}"), flush=True)

# What no answer may ever hold.
SECRETS = {"a cookie": "cookie5ecret77", "a header": "header5ecret77", "an address's token": "addr5ecret77", "a body's token": "body5ecret77", "what a form sent": "form5ecret77", "a password": "pass5ecret77"}
SHOP = f"""<!doctype html><title>Tide shop</title><style>body{{margin:0;font:40px sans-serif;background:#fff}}button{{font-size:40px}}#n{{height:200px;background:#3050e0}}</style>
<div id=n></div><h1>Orders</h1><button id=save>Save</button><button id=secret>Unlock</button><p id=said>Not saved</p><input id=pw type=password hidden>
<script>
fetch('/api/order?page=2&access_token={SECRETS["an address's token"]}', {{headers: {{'X-Api-Key': '{SECRETS["a header"]}', Authorization: 'Bearer {SECRETS["a header"]}'}}}});
save.onclick = () => {{ said.textContent = 'Saved'; n.style.background = '#20a050'; fetch('/api/save', {{method: 'POST', body: 'note={SECRETS["what a form sent"]}'}}) }};
secret.onclick = () => {{ pw.value = '{SECRETS["a password"]}'; fetch('/api/unlock', {{method: 'POST', body: pw.value}}); setTimeout(() => {{ document.body.style.background = n.style.background = '#f00'; said.textContent = pw.value }}, 700) }};
</script>"""
LOGIN = f"""<!doctype html><title>Tide login</title><form method=post action=/in><input name=user value=ann><input id=pw name=pw type=password><button>Go</button></form>
<script>document.querySelector('form').onsubmit = () => {{ pw.value = '{SECRETS["a password"]}' }}</script>"""

# Sends the password by a script, then clears the field: nothing is filled any more when the request is over.
CLEARS = f"""<!doctype html><title>Tide quick login</title><input id=pw type=password><button id=go>Go</button><p id=said>Out</p>
<script>go.onclick = () => {{ pw.value = '{SECRETS["a password"]}'; fetch('/api/quick', {{method: 'POST', body: pw.value}}).then(() => said.textContent = 'In'); pw.value = '' }}</script>"""
HELD = f"""<!doctype html><title>Tide held</title><body style='background:#f00'><input type=password value='{SECRETS["a password"]}'><h1>{SECRETS["a password"]}</h1>"""

class Pages(http.server.BaseHTTPRequestHandler):
    def answer(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        path = "/" + self.path.split("/", 3)[3] if self.path.startswith("http://") else self.path
        bare = path.split("?")[0]
        html = "text/html; charset=utf-8"
        if bare == "/api/order":
            return self.give(404, "application/json", json.dumps({"error": "no such order", "access_token": SECRETS["a body's token"]}), [("Set-Cookie", f"sid={SECRETS['a cookie']}")])
        if bare in ("/api/save", "/api/unlock", "/api/quick"): return self.give(201, "application/json", '{"saved":true}')
        if bare == "/in": return self.give(302, html, "", [("Location", "/home")])
        if bare == "/home": return self.give(200, html, "<!doctype html><title>Tide home</title><h1>Welcome</h1><script>fetch('/api/save')</script>")
        if bare == "/quick": return self.give(200, html, CLEARS)
        if bare == "/held": return self.give(200, html, HELD)
        if bare == "/login": return self.give(200, html, LOGIN)
        if bare == "/moves": return self.give(200, html, "<!doctype html><title>Tide moves</title><body style='margin:0'><div id=b style='width:200px;height:200px;background:#3050e0'></div><script>let i = 0; const go = () => { b.style.transform = 'translateX(' + (i++ % 100) * 10 + 'px)'; requestAnimationFrame(go) }; go()</script>")
        if bare == "/plain": return self.give(200, html, "<!doctype html><title>Tide plain</title><body style='background:#20a050'><h1>Plain</h1>")
        if bare == "/": return self.give(200, html, SHOP)
        return self.give(404, "text/plain", "")
    do_GET = do_POST = answer
    def give(self, code, kind, body, more=()):
        body = body.encode()
        self.send_response(code); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body)))
        for k, v in more: self.send_header(k, v)
        self.end_headers(); self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass

threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

ready()
from app import hub
def post(path, body, token):
    r = urllib.request.Request(hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=130) as a: return json.load(a)
def native(verb, **params):
    said = attempt("browser-native." + verb, params)
    return said["result"] if "result" in said else {"error": said["error"]["message"]}
if not until(20, lambda: "result" in attempt("browser-native.tabs", {})): sys.exit(f"the browser is not in the hub: {attempt('browser-native.tabs', {})}")
if not until(20, lambda: "result" in attempt("browser.settings-set", {"suggestEnabled": False})): sys.exit("Browser's program did not start")
# An agent without a chat: its tab is taken over and handed back from the mark in the header.
agent = post("/mcp/token", {"browser": True}, hub["token"])["token"]
def script(source):
    told = post("/mcp", {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "browser_run", "arguments": {"script": source}}}, agent)
    if "error" in told: return told["error"]["message"]
    return "".join(p.get("text", "") for p in told["result"]["content"])
def value(source):
    said = script(source)
    for line in said.splitlines():
        try: return json.loads(line)
        except ValueError: pass
    say(False, "a script answers: " + source[:90], said); return {}
def clean(what, *told):
    for name, secret in SECRETS.items():
        if secret in json.dumps(told): say(False, f"{what} holds {name}", told); return
    say(True, f"{what} holds no secret")
of = lambda them, end: next((r for r in them if (r.get("url") or "").split("?")[0].endswith(end)), {})

# --- the network
asked = value("await open('http://shop.test/'); await page.getByText('Not saved').waitFor(); await sleep(300); JSON.stringify(await page.requests())")
order, page = of(asked, "/api/order"), of(asked, "shop.test/")
late = not page and asked and asked[0].get("withheld")  # #2782: the browser took the new page for one with a password, as it had not heard from it yet
if late: print("KNOWN #2782: the page's own document is only told to be there")
else: say(page.get("status") == 200 and page.get("type") == "document", "the page's own document is in the list, though the tab was new", asked)
say(order.get("status") == 404 and order.get("url") == "http://shop.test/api/order?page=2&access_token=[hidden]", "the failed request is there, its token blanked", asked)
body = value(f"JSON.stringify(await page.response({json.dumps(order.get('id', ''))}))")
say("no such order" in (body.get("body") or "") and body.get("requestHeaders", {}).get("authorization") == "[hidden]" and body.get("headers", {}).get("set-cookie") == "[hidden]", "its text and headers are read", body)
saved = value("const came = page.waitForResponse('**/api/save'); await page.getByRole('button', {name: 'Save'}).click(); JSON.stringify(await came)")
say(saved.get("status") == 201 and saved.get("sentBody") is True, "page.waitForResponse gives the one a click brings", saved)
clean("what the agent was told", asked, body, saved)
tab = value("JSON.stringify(page)")["tab"]
native("devtools", tab=tab, method="Network.enable", params={"maxPostDataSize": 65536})
script("await page.reload(); await page.getByRole('button', {name: 'Save'}).click(); await sleep(300)")
raw = native("devtools", tab=tab, requests=True)
say(any("/api/save" in json.dumps(e) for e in raw.get("events", [])), "the browser's own door tells them too", raw)
clean("the browser's own door", raw)
for method in ("Network.getCookies", "Network.getRequestPostData", "Network.setExtraHTTPHeaders", "Runtime.evaluate"):
    say("not a method" in str(native("devtools", tab=tab, method=method, params={}).get("error")) or "invalid" in str(native("devtools", tab=tab, method=method, params={}).get("error")).lower(), f"{method} is refused at the browser's own door", native("devtools", tab=tab, method=method, params={}))

script("await page.getByRole('button', {name: 'Unlock'}).click(); await sleep(300)")
held = script("JSON.stringify(await page.requests())")
say("holds a password" in held, "a page that holds a password tells no request", held)
raw = [native("devtools", tab=tab, requests=True), native("devtools", tab=tab, method="Network.getResponseBody", params={"requestId": order.get("id")})]
say(all("holds a password" in str(r.get("error")) for r in raw), "nor at the browser's own door", raw)
after = value("await page.goto('http://shop.test/plain'); JSON.stringify(await page.requests())")
say(any(r.get("withheld") for r in after) and not of(after, "/api/unlock"), "what it sent meanwhile is only told to be there", after)
clean("the page after it", after)
login = value("await page.goto('http://shop.test/login'); await page.getByRole('button', {name: 'Go'}).click(); await page.waitForURL('**/home'); await sleep(300); JSON.stringify(await page.requests())")
say(not of(login, "/in") and not of(login, "/home") and of(login, "/api/save"), "a sign-in is not told, nor where it led; what the next page asks is", login)
clean("the page after a sign-in", login)

quick = value("await page.goto('http://shop.test/quick'); await page.getByRole('button', {name: 'Go'}).click(); await page.getByText('In').waitFor(); await sleep(300); let told; try { told = await page.requests() } catch (e) { told = e.message } JSON.stringify({told})")["told"]
say("api/quick" not in json.dumps(quick), "a login by a script that clears the field is not told", quick)
clean("the page after it cleared the field", quick)
def person(what):
    if not until(1, lambda: at("agents-tab-" + tab)): press("agent-pill")
    press(f"agents-tab-{tab}-{what}")
value("await page.goto('http://shop.test/?mine=1'); await page.getByText('Not saved').waitFor(); await sleep(300); JSON.stringify(await page.requests())")
person("take")
said = script("JSON.stringify(await page.requests())")
say("the person has this tab" in said, "no request is told while the person has the tab", said)
time.sleep(0.5)
native("navigate", tab=tab, kind="url", url="http://shop.test/plain?theirs=1"); time.sleep(1.5)
raw = native("devtools", tab=tab, requests=True)
say(raw.get("events") == [], "the browser itself stopped listening", raw)
person("back")
back = value("const first = await page.requests(); await page.goto('http://shop.test/?back=1'); await sleep(300); JSON.stringify([first, await page.requests()])")
say(back and "theirs" not in json.dumps(back) and "mine=" not in json.dumps(back) and "back=" in json.dumps(back[1]), "handed back, only what came since is told", back)

# --- the movie
def pictures(path, name):
    subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-i", path, "-fps_mode", "passthrough", f"{out}/{name}-%03d.png"], check=True)
    return sorted(f for f in os.listdir(out) if re.fullmatch(name + r"-\d+\.png", f))
def colors(path):
    raw = subprocess.run(["ffmpeg", "-loglevel", "error", "-i", path, "-vf", "scale=8:8", "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "rgb24", "-"], capture_output=True, check=True).stdout
    return [tuple(raw[i + 24:i + 27]) for i in range(0, len(raw), 192)]
movie = value("await open('http://shop.test/?run=1', {newTab: true}); await page.record(); page.mark('start'); await sleep(700); await page.getByRole('button', {name: 'Save'}).click(); page.mark('saved'); await sleep(900); JSON.stringify(await page.stopRecording())")
path = movie.get("path", "")
say(os.path.exists(path) and path.startswith(f"{run}/root") and oct(os.stat(path).st_mode)[-3:] == "600" and oct(os.stat(os.path.dirname(path)).st_mode)[-3:] == "700", "a movie of the run is in the plug-in's data, for the person alone", movie)
if os.path.exists(path):
    shutil.copy(path, f"{out}/run.mp4")
    probe = json.loads(subprocess.run(["ffprobe", "-loglevel", "error", "-show_streams", "-show_format", "-of", "json", path], capture_output=True).stdout)
    v = probe["streams"][0]
    say(v["codec_name"] == "h264" and v["width"] == movie["width"] and abs(float(probe["format"]["duration"]) * 1000 - movie["ms"]) < 60, "it is H.264, as long and as large as it says", (probe, movie))
    marks = {m["label"]: m["ms"] for m in movie["marks"]}
    say(0 <= marks["start"] < marks["saved"] < movie["ms"], "its marks are inside it", movie)
    seen = colors(path); pictures(path, "run")
    say(seen[0][2] > 180 and seen[-1][1] > 120 and seen[-1][2] < 120, "it begins before the press and ends after it", seen)
    print(f"     {len(seen)} pictures, {os.path.getsize(path)} bytes, {movie['ms']} ms, marks {marks}")

moves = value("await open('http://shop.test/moves', {newTab: true}); await page.record(); await sleep(3000); JSON.stringify(await page.stopRecording())")
if moves.get("path"):
    shutil.copy(moves["path"], f"{out}/moves.mp4")
    times = [float(t) for t in subprocess.run(["ffprobe", "-loglevel", "error", "-show_entries", "frame=pts_time", "-of", "csv=p=0", moves["path"]], capture_output=True, text=True, check=True).stdout.replace(",", " ").split()]
    rate = (len(times) - 1) / (times[-1] - times[0]) if len(times) > 1 else 0
    print(f"note  a page that moves all the time: {len(times)} pictures, {rate:.1f} a second", flush=True)
    say(len(times) > 5 and rate <= 31, "a page that moves is recorded moving, at 30 a second at most", (len(times), rate))
else: say(False, "a page that moves is recorded", moves)
paused = value("await open('http://shop.test/?run=2', {newTab: true}); await page.record(); await sleep(400); await page.getByRole('button', {name: 'Unlock'}).click(); await sleep(1800); await page.goto('http://shop.test/plain'); await sleep(700); JSON.stringify(await page.stopRecording())")
if os.path.exists(paused.get("path", "")):
    shutil.copy(paused["path"], f"{out}/paused.mp4"); seen = colors(paused["path"]); pictures(paused["path"], "paused")
    say(not any(r > 180 and g < 90 and b < 90 for r, g, b in seen) and seen[-1][1] > 120 and paused.get("pausedMs", 0) > 900, "a page that holds a password is not in it, and it goes on after", (paused, seen))
else: say(False, "a recording that pauses", paused)
refused = value("await open('http://shop.test/?run=3', {newTab: true}); await page.getByRole('button', {name: 'Unlock'}).click(); await sleep(200); let no; try { await page.record() } catch (e) { no = e.message } JSON.stringify({no, tab: page})")
say("holds a password" in str(refused.get("no")), "nor does one start there", refused)

crossed = value("await open('http://shop.test/plain?run=6', {newTab: true}); await page.record(); await sleep(400); await page.goto('http://shop.test/held'); await sleep(1500); await page.goto('http://shop.test/plain?again=1'); await sleep(800); JSON.stringify([await page.stopRecording(), page])")
if crossed and os.path.exists(crossed[0].get("path", "")):
    shutil.copy(crossed[0]["path"], f"{out}/crossed.mp4"); seen = colors(crossed[0]["path"]); pictures(crossed[0]["path"], "crossed")
    say(not any(r > 180 and g < 90 and b < 90 for r, g, b in seen) and seen[-1][1] > 120 and crossed[0].get("pausedMs", 0) > 900, "a recording that crosses to a page with a password shows nothing of it", (crossed, seen))
else: say(False, "a recording that crosses to a page with a password", crossed)
inside = value("await open('http://shop.test/plain?run=7', {newTab: true}); await page.record(); await sleep(400); JSON.stringify(page)")["tab"]
native("navigate", tab=inside, kind="url", url="chrome://settings/"); time.sleep(2.5)
shown = [t for t in native("tabs").get("tabs", []) if t["id"] == inside]
native("navigate", tab=inside, kind="url", url="http://shop.test/plain?after=1"); time.sleep(1.5)
settings = value("JSON.stringify(await page.stopRecording())")
if os.path.exists(settings.get("path", "")):
    shutil.copy(settings["path"], f"{out}/settings.mp4"); seen = colors(settings["path"]); pictures(settings["path"], "settings")
    say(shown and "settings" in shown[0]["url"] and all(g > 100 and r < 90 for r, g, b in seen) and settings.get("pausedMs", 0) > 1500, "Settings opened in the recorded tab is not in the movie", (shown, settings, seen))
else: say(False, "a recording with Settings in it", (shown, settings))
script("await open('http://shop.test/plain?run=8', {newTab: true}); await page.record()")
attempt("browser.agent-lock-add", {"host": "other.test"}); time.sleep(1)
locked = value("JSON.stringify(await page.stopRecording())")
say("locked a site" in locked.get("ended", ""), "a new lock ends what is recorded", locked)

fresh = value("await open('http://shop.test/?run=4', {newTab: true}); JSON.stringify(page)")["tab"]
mine = f"{run}/root/try.mp4"
no = native("record-page", tab=fresh, action="start", path=mine, locked=["test"])
say("locked" in str(no.get("error")) and not os.path.exists(mine), "the browser itself records no locked site", no)
native("record-page", tab=fresh, action="stop")
# In the agent's tab: out of one of the person's, Intra turns away from such an address.
own = fresh; native("navigate", tab=own, kind="url", url="chrome://version/"); time.sleep(1)
no = [native("record-page", tab=own, action="start", path=mine), native("devtools", tab=own, requests=True)]
say(all("cannot be driven" in str(n.get("error")) for n in no), "nor its own pages, nor their requests", no)
private = attempt("browser-native.open", {"url": "http://shop.test/?p=1", "newTab": True, "profile": "private", "private": True}).get("result", {}).get("tab", {}).get("id")
time.sleep(1)
no = [native("record-page", tab=private, action="start", path=mine), native("devtools", tab=private, requests=True), native("devtools", tab=private, method="Network.enable")]
say(private and all("No such tab" in str(n.get("error")) for n in no), "nor the private window", (private, no))
native("close", tabs=[private], private=True)
closed = value("await open('http://shop.test/?run=5', {newTab: true}); await page.record(); await sleep(300); const it = JSON.parse(JSON.stringify(page)).tab; await page.close(); await sleep(500); JSON.stringify(JSON.parse(__step('stop-recording', JSON.stringify({tab: it}))))")
say(os.path.exists(closed.get("path", "")) and "closed" in closed.get("ended", ""), "it ends with its tab, and the file is there", closed)
print(f"{'FAIL' if bad else 'PASS'}: {bad} of the walk failed", flush=True)
part("played")
sys.exit(bool(bad))
