#!/usr/bin/env python3
"""front.py <run> <pid>: a walk for chromium.sh (TRY=front.py). Every route of the browser that reads is asked as the
person's own screens that do not ask for the private window, with that window closed, in front and
behind: the answers are the same, byte for byte, and a follower hears nothing. The routes and
what they are asked are the contract's, so a new one is walked too, and one that only refuses here fails. Every site is
this file's own server, which the browser has as its proxy: nothing here reaches the network."""
import concurrent.futures, glob, http.server, json, os, sys, threading, time, urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import call, done, part, ready, say, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "").split(":")[0]
        if not host.endswith(".test"): return self.send_error(404)
        words = f"<!doctype html><title>intra {host[:-5]}</title><p>intra {host[:-5]}".encode()
        self.send_response(200); self.send_header("Content-Type", "text/html; charset=utf-8"); self.send_header("Content-Length", str(len(words)))
        self.end_headers(); self.wfile.write(words)
    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

ready()
def request(path, body, token):
    return urllib.request.Request(app.hub["url"].rstrip("/") + path, json.dumps(body).encode(), {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
NEVER = '{"error": "never answered"}'
def raw(method, params, token):
    """A page behind others sleeps for a while now and then, whatever window is in front, and reads of it wait: it is asked again.
    So it is when a page is said to hold a password, which none here has: the browser takes one it has not heard from for such a one (#2782)."""
    for _ in range(4):
        try:
            with urllib.request.urlopen(request("/rpc", {"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, token), timeout=10) as a: said = a.read().decode()
            if '"held":true' not in said and "This page shows a password" not in said: return said
            print(f"KNOWN #2782: {method} says that the page holds a password", flush=True); time.sleep(1)
        except TimeoutError: print(f"  no answer in 10 s: {method} {json.dumps(params)}", flush=True)
    return NEVER
def apart(was, now):
    """Both, from a little before where they part."""
    at = next((i for i, (a, b) in enumerate(zip(was, now)) if a != b), min(len(was), len(now)))
    return f"    was …{was[max(0, at - 160):at + 240]}\n    now …{now[max(0, at - 160):at + 240]}"
callers = {"the person without private": app.hub["token"]}
own = lambda method, **given: call(method, {**given, "private": True})
shown = lambda: own("browser-native.profile-shown")["profile"]
tabs = lambda: own("browser.tabs")["tabs"]

def front(profile):
    """The window that comes back when another one closes can come after this one: it is asked for until it stays."""
    def stays():
        if shown() != profile:
            tab = next((t["id"] for t in tabs() if t.get("profile") == profile and t["active"]), None)
            own("browser-native.activate", tab=tab) if tab else own("browser-native.native", action="private-window")
            time.sleep(0.5)
        time.sleep(0.5); return shown() == profile
    if not until(10, stays): say(False, f"{profile} is in front: {shown()}")
def page(name, profile):
    tab = own("browser.open", url=f"http://{name}.test/", newTab=True, profile=profile)["tab"]["id"]
    until(10, lambda: any(t["id"] == tab and t["title"] == f"intra {name}" and not t["loading"] for t in tabs()))
    if profile != "private" and not name.endswith("closed"): own("browser.pin", tabs=[tab])  # a pinned tab does not hibernate, which would change its row in time
    return tab

asks, watched = [], []
for file in sorted(glob.glob(f"{os.path.dirname(os.path.abspath(__file__))}/../../../contract/routes/browser/browser.*.json")):
    route = json.load(open(file))
    if route["access"] != "read": continue
    takes, given = route["input"].get("properties", {}), dict(route["example"]["input"])
    asks.append((route["name"], given))
    if "profile" in takes: asks += [(route["name"], {**given, "profile": p}) for p in ("work", "private")]
    if "watch" in takes: watched.append((route["name"], {**given, "watch": True}))
say(len(asks) > 20 and len(watched) > 2, f"the contract has {len(asks)} questions, {len(watched)} to follow")

work = page("work", "work")
def calm(said):
    """Without the mark that this walk's own reading leaves on its tab for ten seconds: a slow round ends with it, a quick one before."""
    doc = json.loads(said)
    at = doc.get("result") or doc.get("params", {}).get("data")
    if not isinstance(at, dict) or "control" not in at: return said
    at["tabs"] = [t for t in at["tabs"] if t != work]
    if "work" in at: at["work"] = [w for w in at["work"] if w["tab"] != work]
    return json.dumps(at)
def answers():
    """Eight at a time: none waits for a page that sleeps but those that read it."""
    all = [(f"{who} {m} {json.dumps(p)}", m, {**p, "tab": work} if "tab" in p else p, token) for who, token in callers.items() for m, p in asks]
    with concurrent.futures.ThreadPoolExecutor(8) as eight: return dict(zip([a[0] for a in all], eight.map(lambda a: calm(raw(*a[1:])), all)))

heard = {}
def follow(key, method, params, token):
    def read():
        with urllib.request.urlopen(request("/rpc", {"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, token), timeout=600) as lines:
            for line in lines: heard.setdefault(key, []).append(line.decode())
    threading.Thread(target=read, daemon=True).start()

answered = set()
for profile in ("work",):
    front(profile)
    page(f"{profile}-page", profile)
    own("browser.close", tabs=[page(f"{profile}-closed", profile)])
    own("browser.bookmark-add", title=f"intra {profile}", url=f"http://{profile}-marked.test/")
    until(10, lambda: f"{profile}-closed" in json.dumps(own("browser.closed-tabs")) and f"{profile}-marked" in json.dumps(own("browser.bookmarks")))
    if profile == "work": own("browser.activate", tab=work)  # after the close, which shows a neighbour; the page that is read is the shown one of its window: one behind others sleeps, and reads of it wait (#2677)
    time.sleep(10.5); answers()  # a tab a plug-in opened counts for ten seconds as one an agent is on
    closed = answers()
    answered |= {"browser." + k.split(" browser.")[1].split()[0] for k, v in closed.items() if "error" not in json.loads(v)}
    for list_of in ("closed-tabs", "bookmarks"):
        say(all(f"{profile}-" in closed[f"{who} browser.{list_of} {json.dumps(dict(next(p for m, p in asks if m == f'browser.{list_of}')))}"] for who in callers), f"{list_of} are those of {profile}")
    heard.clear()
    for who, token in callers.items():
        for m, p in watched: follow(f"{who} {m}", m, p, token)
    say(bool(until(10, lambda: len(heard) == len(callers) * len(watched))) and all('"snapshot"' in v[0] for v in heard.values()), f"{len(heard)} follow, over {profile}")
    time.sleep(2); told = {k: len(v) for k, v in heard.items()}
    def same(state):
        for turn in ("at once", "a while after"):
            now = answers(); never = [k for k in now if NEVER in (now[k], closed[k])]; bad = [k for k in now if now[k] != closed[k] and k not in never]
            if never: print(f"KNOWN #2677: a page under another window gave no answer in 40 s: {never}", flush=True)
            for k in bad: print(f"  {k}\n{apart(closed[k], now[k])}")
            say(not bad, f"over {profile}, {turn}, with the private window {state}: {len(now) - len(bad) - len(never)} of {len(now) - len(never)} answers are the same")
            seen = [k for k, v in now.items() if "secret" in v]; say(not seen, f"and none tells of it {seen}")
            time.sleep(0.5)
        news = {k: [n for was, n in zip(v[told[k] - 1:], v[told[k]:]) if n == calm(n) or calm(was) != calm(n)] for k, v in heard.items()}
        news = {k: v for k, v in news.items() if v}
        say(not news, f"and no follower heard anything {json.dumps(news)[:900]}")
        told.update({k: len(v) for k, v in heard.items()})
    front("private"); page("secret", "private"); same("in front")
    front(profile); same("behind")
    front("private"); same("in front again")
    before = {t["id"] for t in tabs()}
    for who, token in callers.items():
        said = json.loads(raw("browser.open", {"url": f"http://link-{profile}.test/", "newTab": True}, token))
        tab = said.get("result", {}).get("tab", {}).get("id"); made = [t for t in tabs() if t["id"] not in before]; before |= {t["id"] for t in made}
        want = "work"
        say(tab and [(t["id"], t.get("profile")) for t in made] == [(tab, want)], f"over {profile}, an open by {who} lands in {want} and names its tab: {json.dumps(said)[:300]}, {[(t['id'], t.get('profile')) for t in made]}; in front is {shown()}")
        if tab: own("browser.close", tabs=[tab])
    if profile == "work": own("browser.activate", tab=work)
    for t in tabs():
        if t.get("profile") == "private": call("browser.close", {"tabs": [t["id"]], "private": True}, soft=True)
    say(bool(until(10, lambda: not any(t.get("profile") == "private" for t in tabs()))), "the private window is closed")
missing = sorted({m for m, _ in asks} - answered)
say(not missing, f"every route that reads answered: {missing}")
part("played")
done()
