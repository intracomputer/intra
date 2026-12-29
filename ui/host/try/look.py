#!/usr/bin/env python3
"""look.py <run> <pid>: how the window looks, for chromium.sh (TRY=look.py), run by walk.sh beside the app. It fills this run's own
profile and hub with made-up data and takes the same pictures in dark and in light: the sidebar with a hovered and a current tab, the
address field at rest, hovered and focused, a menu, the palette, New Tab, a chat, its box's menu, Settings, a sheet. Every site is this
file's own server, which the browser has as its proxy. Exits 1 when a picture could not be taken."""
import http.server, json, os, struct, sys, threading, time, zlib
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, part, ready, until
PARTS = ("pictures",)  # chromium.sh fails a walk of which one was never played
run, out = sys.argv[1], os.environ["TRY_OUT"]
bad = []

SITES = {"linear": ("Linear", (94, 106, 210)), "easings": ("Easings", (240, 130, 60)), "harbour": ("Harbour times", (40, 140, 200)), "maps": ("Old maps", (150, 110, 60)),
         "knots": ("Knots, a field guide", (60, 150, 90)), "birds": ("Bird calls", (200, 60, 90)), "bread": ("Bread hydration", (210, 170, 90)), "stars": ("Night sky", (60, 60, 120))}

def png(rgb, size=32):
    row = b"\0" + bytes(rgb) * size
    part = lambda k, d: struct.pack(">I", len(d)) + k + d + struct.pack(">I", zlib.crc32(k + d))
    return b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)) + part(b"IDAT", zlib.compress(row * size)) + part(b"IEND", b"")

class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = "/" + self.path.split("/", 3)[3] if self.path.startswith("http://") else self.path  # as a proxy is asked
        title, rgb = SITES.get(self.headers.get("Host", "").split(".")[0], ("", None))
        if path != "/": return self.give(200 if rgb and path == "/icon.png" else 404, "image/png", png(rgb) if rgb and path == "/icon.png" else b"")
        self.give(200, "text/html; charset=utf-8", f'<!doctype html><title>{title}</title><link rel="icon" type="image/png" href="/icon.png"><style>:root{{color-scheme:light dark}}body{{font:16px system-ui;margin:48px;max-width:640px}}</style><h1>{title}</h1><p>Low water at 06:12, high water at noon. The table below holds for the whole of the week, by harbour.</p>'.encode())
    def give(self, code, kind, body):
        self.send_response(code); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_CONNECT(self): self.send_error(502)  # no https: the browser asks again with http
    def log_message(self, *a): pass

threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()

# ---- the made-up data ----
ready()
site = lambda host: f"http://{host}.test/"
for host in SITES: call("browser.open", {"url": site(host), "newTab": True})
tabs = until(20, lambda: (t := call("browser.tabs", {"private": True})["tabs"]) and sum(bool(x.get("favicon")) for x in t) >= len(SITES) and t) or call("browser.tabs", {"private": True})["tabs"]
of = {x["url"]: x["id"] for x in tabs}
for x in tabs:
    if x["url"] not in map(site, SITES): call("browser.close", {"tabs": [x["id"]], "private": True}, soft=True)
for host in ("linear", "easings"): call("browser.pin", {"tabs": [of[site(host)]], "private": True})
folder = call("browser.folder-add", {"title": "Reading"})
for host in ("maps", "stars"): call("browser.bookmark-add", {"title": SITES[host][0], "url": site(host), **({"folderId": "Reading"} if host == "stars" else {})})
work = f"{run}/home/tides"
os.makedirs(work, exist_ok=True)
SAY = """/say ## Tide tables

The water at the **pier** stood 12 centimetres over the mark, and `height_12` gives the same. See [the chart](https://example.com/12).

- The low tide came first
- Then the wind turned, and the boats with it

```rust
pub fn height(range: f32) -> f32 {
    let turn = 6.0 / 12.42; // one tide
    range * (1.0 - turn.cos()) / 2.0
}
```

| Hour | Height |
| ---- | ------ |
| 06   | 0.4 m  |
| 12   | 2.4 m  |"""
for title, text in (("Name the colours", "/say Done."), ("Fold the paper", "/say Done."), ("Weigh the parts", "/ask rm loader.js"), ("Draw the tide chart", SAY)):
    call("threads.start", {"provider": "mock", "cwd": work, "title": title, "text": text}); time.sleep(0.3)

# ---- the pictures ----
def things():
    said = ask("see")
    return json.loads(said[3:])["screen"]["els"] if said.startswith("ok ") else []
def find(name, part=None, last=False):
    all = [t for t in things() if name in (t["name"], t["text"]) and (not part or t["part"] == part)]
    return (all[-1] if last else all[0])["at"] if all else None
def middle(at): return at[0] + at[2] // 2, at[1] + at[3] // 2
def go(verb, name, part=None, last=False, soft=False):
    at = until(5, lambda: find(name, part, last))
    if at: ask("{} {} {}".format(verb, *middle(at))); time.sleep(0.4)
    elif not soft: bad.append(name); print(f"FAIL nothing here is called {name}: {sorted({t['name'] or t['text'] for t in things()})}", flush=True)
    return at
def key(chord): ask(f"key {chord}"); time.sleep(0.7)
def shot(name):
    # macOS takes a frame late for a window nobody sees, and holds the last one back: the first picture is thrown away.
    time.sleep(0.6); ask(f"shot {run}/first.png"); time.sleep(0.4)
    if ask(f"shot {out}/{name}.png 2x").startswith("err"): bad.append(name); print(f"FAIL no picture of {name}", flush=True)

for mode in ("dark", "light"):
    call("theme.set", {"theme": None, "mode": mode}); time.sleep(1)
    key("ctrl 1")
    call("browser-native.activate", {"tab": of[site("harbour")], "private": True}); time.sleep(1)
    go("move", "Bird calls", "sidebar"); shot(f"browser-{mode}")
    address = next((t["at"] for t in things() if t["key"] == "address-display"), None)
    if address: ask("move {} {}".format(*middle(address))); shot(f"address-hovered-{mode}")
    else: bad.append("address"); print("FAIL the address is not here", flush=True)
    key("cmd l"); shot(f"address-focused-{mode}"); key("- esc")
    at = until(3, lambda: find("Bird calls", "sidebar"))
    if at:
        ask("rclick {} {}".format(*middle(at))); time.sleep(0.6)
        ask("move {} {}".format(at[0] + at[2] // 2 + 60, middle(at)[1] + 50)); shot(f"menu-{mode}"); key("- esc")
    else: bad.append("Bird calls"); print("FAIL Bird calls is not in the sidebar", flush=True)
    ask("move 900 700"); key("cmd k"); shot(f"palette-{mode}"); ask("type ti"); shot(f"palette-found-{mode}"); key("- esc"); key("- esc")
    key("cmd t"); shot(f"new-tab-{mode}"); key("- esc")
    key("ctrl 2"); go("click", "Draw the tide chart", "sidebar"); go("move", "Fold the paper", "sidebar"); shot(f"chat-{mode}")
    go("click", "Weigh the parts", "sidebar"); shot(f"chat-asks-{mode}")
    key("cmd t"); go("click", "Ask"); shot(f"new-chat-{mode}")
    key("cmd , 43"); shot(f"settings-{mode}"); go("click", "Appearance"); shot(f"appearance-{mode}"); key("- esc")
part("pictures")
print("FAIL" if bad else "done", flush=True)
sys.exit(bool(bad))
