#!/usr/bin/env python3
"""prompts.py <run> <pid>: a walk for chromium.sh (TRY=prompts.py). A page that is not in front asks nothing: its question waits while a chat
is there, whether it asked before or after, and shows whole, with the name of the site that asked, once the person goes to that page
(the owner saw half of one over the sidebar, 2026-12-26). The sites are this file's own server; prompts.m answers for the Mac."""
import http.server, os, re, sys, threading, time, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, part, press, ready, say, shot, until
SIZE, KINDS = os.environ.get("TRY_SIZE") or "normal", (os.environ.get("TRY_KIND") or "location notifications password others").split()
SIZES = {"normal": "1440 900", "narrow": "760 640", "full": ""}
PARTS = ("asked and answered", "two that wait", "side by side")  # chromium.sh fails a walk of which one was never played

PAGE = """<!doctype html><title>%s</title><body style="font:20px system-ui;margin:40px"><h1>%s</h1>
<form action="/in" method=post><input name=user autocomplete=username style="width:300px;height:40px"><br><input name=word type=password autocomplete=current-password style="width:300px;height:40px"></form><script>
const tell = what => navigator.sendBeacon('/say?%s-' + what), on = new URLSearchParams(location.search)
const asks = {
  location: async () => {
    const now = await navigator.permissions.query({name: 'geolocation'}), told = {granted: 'yes', denied: 'no'}
    now.onchange = () => told[now.state] && tell(told[now.state])
    navigator.geolocation.getCurrentPosition(() => {}, () => {})
  },
  notifications: () => Notification.requestPermission().then(got => tell(got == 'granted' ? 'yes' : got == 'denied' ? 'no' : got)),
  password: () => document.forms[0].submit()
}
document.forms[0].word.oninput = e => tell('typed-' + e.target.value.length)
const go = async () => { const what = await (await fetch('/next')).text(); if (asks[what]) { tell('asked'); asks[what]() } ; go() }
requestAnimationFrame(() => requestAnimationFrame(() => { tell('drawn'); go() }))
</script>"""
heard, wanted, waits = [], {}, {}
class Pages(http.server.BaseHTTPRequestHandler):
    def gives(self, text):
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(text))); self.end_headers(); self.wfile.write(text.encode())
    def do_GET(self):
        name = self.headers.get("Host", "").split(".localhost")[0]
        if ".localhost" not in self.headers.get("Host", ""): return self.send_error(404)
        if self.path == "/next":  # held open: a page nobody sees has its timers a minute apart
            waits[name] = self; until(200, lambda: name in wanted or waits.get(name) != self)
            return self.gives(wanted.pop(name, "") if waits.get(name) == self else "")
        self.gives(PAGE % (name, name, name))
    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/in": return self.gives("<!doctype html><title>in</title><h1>You are in")
        heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
served = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pages); port = served.server_port
threading.Thread(target=served.serve_forever, daemon=True).start()
ready()

def key(chord, rest=0.8): ask(f"key {chord}"); time.sleep(rest)
def browser(): key("ctrl 1")
def code(): key("ctrl 2")
def frame(): return [float(n) for n in ask("frame")[3:].split()]
def prompts():
    """Where each question stands: x, y, wide, tall, in the screen's points from the bottom left. Chromium's low note on how to leave full
    screen is none."""
    return [tuple(map(float, w)) for w in re.findall(r"NativeWidgetMac\w*:\d:([-\d.]+),([-\d.]+),(\d+)x(\d+):", ask("windows all")) if float(w[2]) > 200 and float(w[3]) > 100]
def whole(p):
    x, y, w, h = frame(); return x <= p[0] and p[0] + p[2] <= x + w and y <= p[1] and p[1] + p[3] <= y + h
tabs = {}
def opens(name):
    tabs[name] = call("browser.open", {"url": f"http://{name}.localhost:{port}/", "newTab": True})["tab"]["id"]
    if not until(30, lambda: f"{name}-drawn" in heard and name in waits): sys.exit(f"{name} was never drawn: {heard}")
def to(name): press(f"tab-{tabs[name]}"); time.sleep(0.5)
def asks(name, what): wanted[name] = what
def signs(name):
    ask("key - tab"); ask("type anna"); ask("key - tab"); ask("type low-water-9")
    if not until(3, lambda: any(h.startswith(f"{name}-typed") for h in heard)): say(False, f"nothing can be written in {name}: {ask('has-keys')}, {heard[-4:]}")
def answered(name): return [h for h in heard if h in (f"{name}-yes", f"{name}-no", f"{name}-default")]
def up(cap=6): return until(cap, prompts) or []

WORDS = {"location": ("Never allow", "Allow while visiting the site"), "notifications": ("Block", "Allow"), "password": ("Never", "Save")}
def cell(what, when, size, yes):
    """A page asks before or after a chat is opened over it; then the person goes back, and answers."""
    name = f"{what}-{when}-{size}-{'yes' if yes else 'no'}"; row = f"{size}, {what}, asked {when} the chat"
    opens(name); time.sleep(0.4)
    if what == "password":
        signs(name)
    if when == "before":
        asks(name, what); first = up()
        say(len(first) == 1 and whole(first[0]), f"{row}: with its page in front it shows whole: {first}, window {frame()}")
        code()
    else:
        code(); asks(name, what); say(bool(until(40, lambda: f"{name}-asked" in heard)), f"{row}: it asks")
    seen = until(3.0, prompts); said = answered(name)
    say(not seen and not said, f"{row}: with a chat in front nothing shows and nothing is answered: {seen or 'none'}, window {frame()}, the page heard {said}")
    if seen or (what, when, size) in (("location", "after", "normal"), ("location", "after", "narrow")): shot(f"{name}-chat")
    (to if yes else lambda _: browser())(name)
    if (what, when) == ("password", "before"):
        # Chromium mostly shuts this one itself once its page is hidden, as it does with a tab at the back, and has no way back to it.
        # That is no answer: the next sign-in there offers it again.
        time.sleep(1); say(all(map(whole, prompts())), f"{row}: the offer that was up is whole or gone: {prompts()}")
    if (what, when) == ("password", "before") and not prompts():
        heard.clear(); waits.pop(name); call("browser.open", {"url": f"http://{name}.localhost:{port}/", "tab": tabs[name]}, soft=True); until(20, lambda: name in waits); time.sleep(0.4)
        signs(name); asks(name, what)
    back = up(); words = ask("float-says"); site = "localhost" if what == "password" else name
    say(len(back) == 1 and whole(back[0]), f"{row}: back at the page it shows whole: {back}, window {frame()}")
    say((name in words) or what == "password", f"{row}: and names who asked: {words[:400]}")
    shot(f"{name}-back"); time.sleep(0.6)
    button = WORDS[what][yes]; did = ask(f"float-press {button}")
    gone = until(5, lambda: not prompts()); got = until(5, lambda: answered(name)) if what != "password" else None
    say(bool(gone) and did == "ok pressed" and (what == "password" or got == [f"{name}-{'yes' if yes else 'no'}"]), f"{row}: {button} is taken ({did}): the page hears {got}, still up {prompts()}")
    if not gone: ask("floatkey - esc"); time.sleep(0.5)
    call("browser.close", {"tabs": [tabs[name]]}, soft=True)

def others():
    """Two pages that wait, two pages side by side, and a window made smaller under a question."""
    for name in ("one", "two"): opens(name)
    code(); asks("two", "location"); say(bool(until(40, lambda: "two-asked" in heard)), "two asks behind a chat"); time.sleep(1)
    say(not prompts(), f"it waits: {prompts()}")
    to("one"); time.sleep(1); say(not prompts(), f"another page in front asks nothing for it: {prompts()}")
    code(); time.sleep(0.5); to("two"); back = up(); words = ask("float-says"); say(len(back) == 1 and whole(back[0]) and "two.localhost" in words, f"in its own page it is there: {back}, {words[:80]}")
    asks("one", "notifications"); time.sleep(3); code(); say(not until(2, prompts), f"a chat over two pages that ask shows neither: {prompts()}"); say(not answered("one") + answered("two"), "and answers neither")
    to("one"); back = up(12); words = ask("float-says"); say(len(back) == 1 and whole(back[0]) and "one.localhost" in words, f"the one gone to shows its own: {back}, {words[:80]}"); shot("one-of-two")
    time.sleep(0.6); ask("float-press Block"); say(until(5, lambda: answered("one")) == ["one-no"] and not answered("two"), f"its answer is its own: {answered('one')}, {answered('two')}")
    to("two"); back = up(); say(len(back) == 1 and whole(back[0]) and "two.localhost" in ask("float-says"), f"the other's waits on for its page: {back}")
    for size in ("760 640", "1440 900"):
        ask(f"resize {size}"); time.sleep(1.2); back = prompts(); say(len(back) == 1 and whole(back[0]), f"the window at {size} under it: {back}, window {frame()}"); shot("resized-" + size[:3])
    time.sleep(0.6); ask("float-press Allow while visiting the site"); say(until(5, lambda: answered("two")) == ["two-yes"], f"and is answered: {answered('two')}")
    part("two that wait")
    for name in ("left", "right"): opens(name)
    call("browser-native.split", {"tabs": [tabs["left"], tabs["right"]], "private": True}); time.sleep(1.5); asks("left", "location"); was = up(12)
    say(len(was) == 1 and whole(was[0]), f"the half of two that the person is in asks: {was}"); shot("half")
    code(); say(not until(2, prompts), f"a chat over both: {prompts()}"); browser(); back = up(); say(back == was, f"back, it hangs from its own half as before: {back}"); shot("half-back"); part("side by side")

work = f"{sys.argv[1]}/home/tides"; os.makedirs(work, exist_ok=True)
call("threads.start", {"provider": "mock", "cwd": work, "title": "Read the gauge", "text": "/say low water at six"}); code(); press("Read the gauge"); time.sleep(1); browser()
size = SIZE
if size == "full": ask("menu Enter Full Screen"); time.sleep(2)
else: ask(f"resize {SIZES[size]}"); time.sleep(1)
print("window:", ask("size"), frame())
for what in KINDS:
    if what == "others": continue
    for when in ("before", "after"):
        for yes in (True, False): cell(what, when, size, yes)
part("asked and answered")
if "others" in KINDS and size == "normal": others()
else:
    for one in PARTS[1:]: part(one)  # not asked for by this run's TRY_SIZE and TRY_KIND
done()
