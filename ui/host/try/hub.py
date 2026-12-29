"""A made-up hub for the window's test: it answers what window.m looks for, and nothing else.

  hub.py <program> [args]   runs the program with INTRA_HUB_URL and INTRA_HUB_TOKEN, and ends with it
"""
import json, os, secrets, subprocess, sys, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = secrets.token_hex(16)
OPEN = threading.Event()  # set when the program ends: the follows hang up
ASKED = []  # every method asked, in order
LOOK = threading.Condition()  # told when the light or dark choice changes


def tab(n, title, url, window="1"):
    return {"id": f"t{window}-{n}", "window": window, "index": n, "url": url, "title": title, "active": n == 0,
            "pinned": False, "loading": False, "space": None, "agentSpace": None, "group": None}


TABS = [tab(n, t, f"https://{t.split()[0].lower()}.example/") for n, t in enumerate(
    ["Linear", "Easings", "Hacker News", "MDN Web Docs", "GitHub", "Weather", "Trains", "Recipes", "Atlas",
     "Night sky", "Tide tables", "Bird calls", "Type specimens", "Old maps", "River levels", "Bread hydration",
     "Bicycle gears", "Paper sizes", "Knots", "Colour names", "Star charts", "Keyboard layouts", "Tea times",
     "Trim the bundle"])] + [tab(0, "Hacker News", "https://hacker.example/", "2")]
FOLDER = {"id": "f1", "title": "Design refs", "itemCount": 1,
          "items": [{"id": "b1", "title": "Aside", "url": "https://aside.example/"}]}


def chat(id, title, provider, status="idle", day=1, **more):
    at = time.strftime("%Y-%m-%dT%H:%M:%S.000Z", time.gmtime(time.time() - (10 - day) * 3600))  # the sidebar has none that lay still for a week
    return {"id": id, "title": title, "provider": provider, "model": "m", "cwd": "/work/atlas", "status": status,
            "tasks": [], "latestRunId": "r", "createdAt": at, "updatedAt": at, "archived": False, "queue": [], **more}


CHATS = [
    chat("main", "Main", "claude", day=9),
    chat("w1", "Weigh the parts", "claude", "running", 9, parentId="main"),
    chat("w2", "Drop the old loader", "codex", "waiting", 8, parentId="main", pendingRequest="approval"),
    chat("t1", "Draw the tide chart", "claude", "running", 7),
    chat("t2", "Sort the bird calls", "codex", "failed", 6),
    *[chat(f"q{n}", title, "opencode" if n % 2 else "claude", day=5 - n) for n, title in enumerate(
        ["Name the colours", "Fold the paper", "Tie the knots", "Warm the tea", "Read the river"])],
    chat("old", "Pack the maps", "claude", archived=True),
]
# A chat that shows a page it made (run.sh).
PAGE = {"html": "<title>Tide page</title><h1>High water</h1><p>At the pier.</p>", "title": "Tide page", "height": 180, "heights": [[320, 190], [1144, 132]]}
CHATS.append(chat("p1", "Paint the tide page", "claude", day=6))


def row(id, n, kind, text, **more):
    at = "2026-12-01T10:00:00.000Z"
    return {"id": id, "threadId": "p1", "runId": "r", "ordinal": n, "kind": kind, "status": "completed", "title": None, "text": text,
            "streaming": False, "createdAt": at, "updatedAt": at, **more}


ROWS = {"p1": [
    row("p1-u", 0, "user_message", "Show me the tide page"),
    row("p1-t", 1, "tool", json.dumps({"htmlRender": PAGE, "message": "Shown inline"}), tool={"kind": "other", "name": "html_render", "detail": "Tide page"}),
    row("p1-a", 2, "assistant_message", "The page is above."),
]}
if sys.argv[-1] == "turns":  # nothing moves by itself, so nothing but the switch draws
    CHATS = [{**c, "status": "idle", "pendingRequest": None} for c in CHATS]

SAYS = {
    "browser-native.tabs": {"sequence": 1, "contract": "0.1.0", "tabs": TABS},
    "browser.bookmark-tree": {"folders": [FOLDER]},
    "data.list": {"sequence": 1, "entries": []},
    "theme.get": {"sequence": 1, "theme": None, "problem": None, "fields": [], "mode": "dark", "saved": None, "base": {}},
    "threads.list": {"sequence": 1, "threads": CHATS},
    "code.secret-pending": {"requests": [{
        "requestId": "sec_1", "threadId": "t2", "label": "The harbour", "reason": "The tide tables need it.", "destination": ".env",
        "fields": [{"name": "HARBOUR_KEY", "label": "Harbour key", "optional": False}],
        "status": "pending", "savedFields": [], "createdAt": "2026-12-01T10:00:00.000Z", "updatedAt": "2026-12-01T10:00:00.000Z"}]},
}


class Hub(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        ask = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.headers.get("Authorization") != f"Bearer {TOKEN}":
            return self.send_error(401)
        self.send_response(200)
        self.end_headers()
        said = SAYS.get(ask["method"])
        ASKED.append(ask["method"])
        if ask["method"] == "test.asked":
            said = {"n": ASKED.count(ask["params"]["route"])}
        if ask["method"] == "threads.follow" and ask["params"].get("threadId") in ROWS:
            id = ask["params"]["threadId"]
            said = {"sequence": 1, "thread": next(c for c in CHATS if c["id"] == id), "rows": ROWS[id]}
        if ask["method"] == "theme.set":
            with LOOK:
                SAYS["theme.get"] = said = {**SAYS["theme.get"], "mode": ask["params"]["mode"]}
                LOOK.notify_all()
        if said is None:
            return self.say({"id": 1, "error": {"code": -32601, "message": "Not here", "data": {"code": "unknown_route"}}})
        if not ask["params"].get("watch"):
            return self.say({"id": 1, "result": said})
        self.say({"method": "event", "params": {"event": "snapshot", "data": said}})
        while ask["method"] == "theme.get" and not OPEN.is_set():
            with LOOK:
                if LOOK.wait_for(lambda: SAYS["theme.get"] is not said, 0.5):
                    said = SAYS["theme.get"]
                    self.say({"method": "event", "params": {"event": "theme.changed", "data": said}})
        OPEN.wait()

    def say(self, line):
        self.wfile.write(json.dumps(line).encode() + b"\n")
        self.wfile.flush()


hub = ThreadingHTTPServer(("127.0.0.1", 0), Hub)
hub.daemon_threads = True
threading.Thread(target=hub.serve_forever, daemon=True).start()
env = dict(os.environ, INTRA_HUB_URL=f"http://127.0.0.1:{hub.server_port}", INTRA_HUB_TOKEN=TOKEN)
code = subprocess.call(sys.argv[1:], env=env)
OPEN.set()
sys.exit(code)
