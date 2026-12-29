"""What a walk of the real app (chromium.sh, TRY=…) has at hand: the driver's socket, the hub's calls, pictures and what
passed. Importing it takes the window off screen and waits for the hub."""
import atexit, base64, json, os, shutil, socket, struct, subprocess, sys, threading, time, urllib.request, zlib
run = sys.argv[1]
out = os.environ["TRY_OUT"]
bad = 0
def keep_logs():
    for d, _, fs in os.walk(run):
        for f in fs:
            if f.endswith(".log") and "/prof" not in d: shutil.copy(os.path.join(d, f), out)
atexit.register(keep_logs)

def say(ok, what):
    global bad
    bad += not ok
    print(("ok   " if ok else "FAIL ") + what, flush=True)

def part(name):
    """One of the walk's PARTS was played to its end. chromium.sh fails the walk when one is missing: on the signed app every second
    start was once skipped without a word (2026-12-24)."""
    with open(f"{out}/parts", "a") as f: f.write(name + "\n")

def done(): sys.exit(bool(bad))

def ask(command, wait=20):
    with socket.socket(socket.AF_UNIX) as s:
        s.settimeout(wait); s.connect(f"{run}/d.sock"); s.sendall(f"{time.time_ns()} {command}\n".encode())
        said = b"".join(iter(lambda: s.recv(1 << 16), b"")).decode().strip()
    if said.startswith("err unknown command"): sys.exit(f"the driver has no such command: {command}")  # else the walk goes on as if it had acted
    return said

def until(cap, f):
    end = time.time() + cap
    while True:
        try: got = f()
        except OSError: got = None
        if got or time.time() > end: return got
        time.sleep(0.1)

def els(): return json.loads(ask("see")[3:])["screen"]["els"]
def at(key):
    """Where a thing is, by its key or what it is called."""
    all = els()
    return next((e["at"] for e in all if e["key"] == key), None) or next((e["at"] for e in all if e["name"] == key and e["role"] != "text"), None)
def middle(key):
    r = until(10, lambda: at(key))
    if not r: sys.exit(f"{key} is not on screen: {[e['key'] for e in els()]}")
    return r[0] + r[2] / 2, r[1] + r[3] / 2
def press(key, mods="", how="press"):
    """Presses the thing with that key or name in the real window: the hub takes a person's yes from there alone."""
    x, y = middle(key); ask(f"move {x} {y}"); ask(f"{how} {x} {y} {mods}".strip()); time.sleep(0.3)

def rpc(method, params=None):
    return urllib.request.Request(f"{hub['url'].rstrip('/')}/rpc", json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params or {}}).encode(),
        {"Authorization": f"Bearer {hub['token']}", "Content-Type": "application/json"})

def outside(method, params=None):
    """As any program of the person's asks, with their token and no window."""
    with urllib.request.urlopen(rpc(method, params), timeout=60) as a: return json.load(a)

def attempt(method, params=None):
    """The private window and the browser's own half answer the app's window alone, so those are asked from the app's process."""
    if (params or {}).get("private") or method.startswith("browser-native."):
        asked = rpc(method, params); head = "".join(f"{k}: {v}\r\n" for k, v in {**asked.headers, "Host": asked.host, "Content-Length": len(asked.data)}.items())
        said = ask(f"rpc {asked.host.split(':')[1]} {base64.b64encode(f'POST /rpc HTTP/1.0{chr(13)}{chr(10)}{head}{chr(13)}{chr(10)}'.encode() + asked.data).decode()}", 60)
        if said.startswith("err"): raise OSError(said)
        return json.loads(said)
    return outside(method, params)

def follow(method, heard):
    """Follows a stream in the background: each event is given to `heard` as its name and what it says."""
    def read():
        with urllib.request.urlopen(rpc(method, {"watch": True}), timeout=600) as lines:
            for line in lines:
                said = json.loads(line).get("params", {})
                if "event" in said: heard(said["event"], said["data"])
    threading.Thread(target=read, daemon=True).start()

def call(method, params=None, soft=False):
    said = attempt(method, params)
    if "error" in said:
        if soft: return None
        raise SystemExit(f"{method}: {said['error']}")
    return said["result"]

def shot(name):
    time.sleep(1.2)  # macOS takes a frame late for a window nobody sees
    # and can hold the last one back until a picture is taken: the first is thrown away, as frame.m does.
    ask(f"shot {out}/{name}-first.png"); time.sleep(0.5)
    took = ask(f"shot {out}/{name}.png")
    if took.startswith("err"): say(False, f"a picture of {name}: {took}; windows: {ask('windows all')}; {ask('window-info')}")

# A made-up site's icon has two colours, one over the other: the letter of a row without an icon stands on a tile of one.
PURE = {"R": (255, 0, 0), "G": (0, 255, 0), "B": (0, 0, 255)}
def icon(two, size=32):
    """The PNG of an icon, by its colours from the top: "RB"."""
    rows = b"".join((b"\0" + bytes(PURE[c]) * size) * (size // 2) for c in two)
    part = lambda k, d: struct.pack(">I", len(d)) + k + d + struct.pack(">I", zlib.crc32(k + d))
    return b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)) + part(b"IDAT", zlib.compress(rows)) + part(b"IEND", b"")
def pixels(name):
    """A picture of the window that was taken: how wide it is, and its pixels, one for each point. It needs ffmpeg."""
    ran = lambda *words: subprocess.run(words, capture_output=True, check=True).stdout
    w = int(ran("ffprobe", "-v", "error", "-show_entries", "stream=width", "-of", "csv=p=0", f"{out}/{name}.png").split(b",")[0])
    return w, ran("ffmpeg", "-loglevel", "error", "-i", f"{out}/{name}.png", "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
def seen(name):
    """The window's picture, taken now and kept as `name`, as `pixels` gives it."""
    shot(name); return pixels(name)
def ringed(picture, place):
    """Whether what stands there has the light of a drop round it: a line along its upper edge, lighter than what is over and under it."""
    (w, raw), (x, y, wide, _) = picture, map(int, place)
    bright = lambda px, py: sum(raw[(py * w + px) * 3:][:3])
    across = range(x + 12, x + wide - 12)
    return sum(max(bright(px, py) for py in range(y - 1, y + 3)) - max(bright(px, y - 4), bright(px, y + 5)) > 100 for px in across) > 0.8 * len(across)
def icon_in(picture, place):
    """The two colours of the icon at the left of a row, None for a letter or nothing."""
    (w, raw), (x, y, _, tall) = picture, map(int, place); lines = ""
    for py in range(max(y, 0), y + tall):
        dots = [raw[(py * w + px) * 3:][:3] for px in range(x, x + 48)]
        # The screen changes a colour a little; which of the three is strongest it does not.
        strong = ["RGB"[d.index(max(d))] for d in dots if len(d) == 3 and max(d) - min(d) > 120]
        c = max("RGB", key=strong.count)
        lines += c if strong.count(c) >= 8 else ""
    two = "".join(c for i, c in enumerate(lines) if lines[max(0, i - 3):i + 1] == c * 4 and lines[max(0, i - 4):i + 1] != c * 5)
    return two if len(two) == 2 else None

def gone():
    """Whether the app ended."""
    try: os.kill(int(sys.argv[2]), 0)
    except ProcessLookupError: return True

def listed():
    """The tabs whose rows the driver's window lists."""
    return {e["key"][4:] for e in els() if e["part"] == "sidebar" and e["role"].lower() == "button" and e["key"].startswith("tab-") and e["key"][4:].isdigit()}
def of_window(window): return {t["id"] for t in call("browser-native.tabs")["tabs"] if t["window"] == window and not t["pinned"]}
def private_windows(): return {t["window"] for t in call("browser-native.tabs")["tabs"] if t.get("profile") == "private"}
def into(window, some=False):
    """The driver goes to the window of that name, a private one too, which is a window of its own: the one that lists its pages, all of
    them, or with `some` no page of another."""
    for _ in range(8):
        here, there = listed(), of_window(window)
        if here == there or some and here and here <= there: break
        ask("other-window"); time.sleep(0.5)
    else: say(False, f"the driver finds the window {window}: its pages are {of_window(window)}, the driver sees {listed()}")
    ask("key-window"); time.sleep(0.3)
def into_private(how):
    """`how` opens a private window: the app brings it to the front by itself, and the driver goes into it to type there. Its name."""
    before = private_windows(); how()
    new = until(10, lambda: private_windows() - before)
    if not new: sys.exit(f"no private window came: {call('browser-native.tabs')['tabs']}")
    time.sleep(1.2); window = min(new)
    front = until(5, lambda: call("browser-native.profile-shown")["profile"] == "private")
    say(bool(front), "the app brings the private window to the front")
    into(window); here = listed()
    say(bool(here) and here <= of_window(window), f"the driver types in the private window {window}, which lists {here}")
    return window

def ready():
    global hub
    for command in ("ping", "offscreen", "key-window"):
        if not until(20, lambda: (s := ask(command)).startswith("ok") and "refused" not in s): sys.exit(f"{command} did not answer")
    until(20, lambda: os.path.exists(f"{run}/root/hub"))
    hub = json.load(open(f"{run}/root/hub"))
    until(20, lambda: call("browser.tabs", {}, soft=True))
    quiet = {"suggestEnabled": False}  # no search engine is asked
    if not until(20, lambda: call("browser.settings-set", quiet, soft=True)): sys.exit(f"Browser's program did not start: {attempt('browser.settings-set', quiet)}")
