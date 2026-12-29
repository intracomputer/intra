#!/usr/bin/env python3
"""closes.py <run> <pid>: a walk for chromium.sh (TRY=closes.py). Command W held down closes one thing, wherever the keyboard is, and the
keyboard is right after it: on a page, in a field of ours, in a window of the browser's own, on a page that crashed. The window's test
(window.sh) presses the same with stand-ins; here they are Chromium's. The site is this file's own server, which the browser has as its
proxy."""
import http.server, os, re, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, into_private, part, press, ready, say, shot, until
PARTS = ("one page", "over the page", "windows of their own", "leave this page", "a page that crashed", "the private window")  # chromium.sh fails a walk of which one was never played

PAGE = """<!doctype html><title>%s</title><style>body{margin:0;height:900px}</style><script>
const tell = what => navigator.sendBeacon('/say?' + what)
addEventListener('keydown', e => tell('key-' + document.title + '-' + (e.key == ' ' ? 'space' : e.key)))
const does = {
  pop: () => open('http://popup.test/', 'pop', 'popup,width=420,height=320'),
  asks: () => { alert('Low water at six'); tell('answered') },
  floats: async () => {
    const paint = document.createElement('canvas'), video = document.createElement('video'), ink = paint.getContext('2d')
    setInterval(() => { ink.fillStyle = `hsl(${Date.now() / 9 %% 360} 60%% 50%%)`; ink.fillRect(0, 0, 300, 150) }, 40)
    video.muted = true; video.srcObject = paint.captureStream(25); document.body.append(video); await video.play()
    video.onleavepictureinpicture = () => tell('float-gone')
    video.requestPictureInPicture().then(() => tell('floats'), e => tell('no-float-' + e.name))
  }
}[document.title]
if (does) addEventListener('click', does)
if (document.title == 'leaves') onload = () => {
  const words = document.body.appendChild(document.createElement('textarea'))
  words.style = 'position:fixed;inset:0;font-size:40px'; words.oninput = () => tell('words-' + words.value)
  addEventListener('beforeunload', e => e.preventDefault())
}
requestAnimationFrame(() => requestAnimationFrame(() => tell('drawn-' + document.title)))
</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        page = (PAGE % host[:-5]).encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_POST(self): heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def listed(**how): return {t["id"]: t["url"] for t in call("browser.tabs", how or None)["tabs"]}
def tabs(**how): return list(listed(**how))
def left(was, now):
    """What was closed. A page Chromium put to sleep behind comes back in its place under another id: that one is still there."""
    new = [now[i] for i in now if i not in was]; out = []
    for i in was:
        if i in now: continue
        if was[i] in new: new.remove(was[i]); print(f"     asleep: {was[i]} has another id")
        else: out.append(i)
    return out, new
def key(chord, rest=0.3): ask(f"key {chord}"); time.sleep(rest)
def windows():
    """The windows beside ours, each as its class."""
    return re.findall(r"(NativeWidgetMac\w*|NSPanel|\w*Alert\w*):\d:", ask("windows all"))
def who(): return f"{ask('responder')[3:]}, {ask('state').split('keys=')[-1].split(' ')[0]}"
def opens(name, **how):
    heard.clear(); id = call("browser.open", {"url": f"http://{name}.test/", "newTab": True, **how})["tab"]["id"]
    if not until(30, lambda: f"drawn-{name}" in heard): sys.exit(f"{name} was never drawn: {heard}")
    time.sleep(0.6); return id
def held():
    """Command W, held down for six keys: a person lets go of it late."""
    ask("hold cmd w 6"); time.sleep(1.6)
def writes(name, what):
    """The page has the keyboard: Space and k, once each."""
    heard.clear(); key("- space"); key("- k"); until(2, lambda: f"key-{name}-k" in heard); time.sleep(0.3)
    keys = [h for h in heard if h.startswith("key-")]
    if not say_same(keys, [f"key-{name}-space", f"key-{name}-k"], f"{what}: the page hears Space and k, once each"): shot("lost-" + what.replace(" ", "-")[:40])
def say_same(got, want, what): say(got == want, f"{what}: {got}. {who()}"); return got == want
def closes(what, tabs_gone, **how):
    before = listed(**how); held(); now = listed(**how); gone, new = left(before, now)
    say(len(gone) == tabs_gone and not new, f"{what}, Command W held closes {tabs_gone} pages: {len(before)} before, {len(now)} after. {who()}")
    if len(gone) != tabs_gone: shot("closed-" + what.replace(" ", "-")[:40])
    return gone

many = [opens(n) for n in ("one", "two", "three", "four", "five", "six")]
ask("move 800 400"); ask("click 800 400"); time.sleep(0.4); writes("six", "a page after a press")
say(closes("a page", 1) == [many[5]], "and it is the one in front")
press(f"tab-{many[1]}"); time.sleep(0.6); writes("two", "a page by its row"); say(closes("a page by its row", 1) == [many[1]], "and it is that one")
part("one page")

# One thing at a time, the innermost first: what lies over the page closes, and the page has the keyboard again.
for what, there in (("the address", lambda: key("cmd l", 0.6)), ("the find bar", lambda: key("cmd f", 0.8)), ("a menu", lambda: (press("More"), time.sleep(0.4)))):
    opens("under"); ask("move 800 400"); ask("click 800 400"); there(); closes(what, 0); writes("under", f"the page after {what}")
for what, chord in (("the palette", "cmd k"), ("Settings", "cmd ,")):
    opens("under"); key(chord, 1.0); closes(what, 0); key("- esc", 0.8)
opens("under"); key("cmd t", 0.8); closes("the New tab box", 0); say(not at("new-tab-box"), "and the box is shut")
work = f"{sys.argv[1]}/home/tides"; os.makedirs(work, exist_ok=True)
call("threads.start", {"provider": "mock", "cwd": work, "title": "Read the gauge", "text": "/say low water at six"})
key("ctrl 2", 0.8); press("Read the gauge"); time.sleep(0.6); press("composer-input"); closes("the message box", 0); key("ctrl 1", 0.8)
id = opens("after"); writes("after", "a page after all of these")
part("over the page")

def own(name, what, ready_word=None):
    """A page opens a window of its own at a press; Command W held closes that one and no page, and the page has the keyboard as before."""
    id = opens(name); was = windows(); heard.clear(); ask("move 800 400"); ask("hclick 800 400")
    if not until(8, lambda: len(windows()) > len(was) and (not ready_word or ready_word in heard)):
        say(False, f"{what} opens: {windows()}, {heard}"); shot("no-" + name); return
    time.sleep(0.8); top = ask("float-key-window"); say(True, f"{what} is up: {top[3:]}, {len(windows()) - len(was)} more windows")
    if name == "pop": heard.clear(); ask("floatkey - k"); say(bool(until(2, lambda: "key-popup-k" in heard)) and "key-pop-k" not in heard, f"a key in {what} is its own and not the page's: {heard}"); ask("float-key-window")
    closes(what, 0); stays = name == "floats"  # Chromium's own window for a video has no Command W: the video floats on
    if stays: say("float-gone" not in heard, "and the video floats on, as in Chromium")
    else: say(bool(until(4, lambda: len(windows()) <= len(was))), f"and {what} is closed: {windows()}")
    ask("key-window"); time.sleep(0.4); writes(name, f"the page after {what}")
    call("browser.close", {"tabs": [id]}, soft=True); time.sleep(0.4)
own("pop", "a page's popup window", "drawn-popup"); own("floats", "Picture in Picture", "floats"); own("asks", "a page's question")
id = opens("wears"); was = windows(); press("uBlock Origin"); up = until(8, lambda: len(windows()) > len(was)); say(bool(up), f"an extension's popup is up: {ask('float-key-window')[3:]}"); time.sleep(0.8)
closes("an extension's popup", 0); say(bool(until(4, lambda: len(windows()) <= len(was))), f"and it is closed: {windows()}"); ask("key-window"); time.sleep(0.4)
writes("wears", "the page after an extension's popup")
id = opens("tools"); ask("click 800 400"); key("alt+cmd i", 3.0); shot("devtools"); ask("click 500 400"); time.sleep(0.4)
writes("tools", "the page beside DevTools, after a press"); ask("move 1090 610"); ask("click 1090 610"); time.sleep(0.4); heard.clear()
for c in ("k", "space", "k"): key(f"- {c}", 0.15)
shot("devtools-written"); say(not heard, f"what is written in DevTools is not the page's: {heard}. {who()}")
ask("click 500 400"); time.sleep(0.3); key("alt+cmd i", 1.5); writes("tools", "the page after DevTools closed")
key("alt+cmd i", 3.0); ask("click 1090 610"); time.sleep(0.4); say(closes("DevTools beside a page", 1) == [id], "and it is that page")
part("windows of their own")

# "Leave this page?": words were written, so the browser asks before they are lost, in a window that hangs on none (front.h).
# How it closes after a Cancel, by each way: leaves.py.
for answer, chord in (("Leave", "- enter"), ("Cancel", "- esc")):
    heard.clear(); id = opens("leaves"); ask("move 800 400"); ask("click 800 400"); time.sleep(0.4); ask("type low")
    say(bool(until(4, lambda: "words-low" in heard)), f"the page holds words: {heard}")
    was = windows(); key("cmd w", 0); up = until(8, lambda: len(windows()) > len(was)); time.sleep(0.6)
    say(bool(up) and id in tabs(), f"it asks before it closes: {windows()}, {ask('front')[3:]}"); shot("leave-" + answer.lower())
    if not up: break
    ask("float-key-window"); ask(f"floatkey {chord}"); say(bool(until(4, lambda: len(windows()) <= len(was))), f"{answer} answers it: {windows()}"); ask("key-window"); time.sleep(0.4)
    if answer == "Leave": say(bool(until(4, lambda: id not in tabs())), f"{answer} closes it: {who()}"); continue
    ask("type er"); say(id in tabs() and bool(until(4, lambda: "words-lower" in heard)), f"{answer} keeps the page and its words, and one writes on: {heard[-1:]}. {who()}")
part("leave this page")

def crashes(): key("cmd l", 0.5); ask("type chrome://crash"); key("- enter", 3.0)
for how, again in (("our Reload", lambda: press("Reload")), ("the Reload on the page", lambda: [ask(f"click 1088 {y}") for y in (452, 505) if not until(1.5, lambda: "drawn-sinks" in heard)])):
    id = opens("sinks"); ask("click 800 400"); crashes(); shot("crashed"); say(id in tabs(), f"a page that crashed keeps its tab: {who()}")
    heard.clear(); again(); say(bool(until(10, lambda: "drawn-sinks" in heard)), f"{how} brings the page back: {heard}"); time.sleep(0.8)
    writes("sinks", f"the page that comes back by {how}, not touched")
crashes(); say(closes("a page that crashed", 1) == [id], "and it is that one")
part("a page that crashed")

heard.clear(); outside = listed(); into_private(lambda: ask("key cmd+shift n")); key("cmd l", 0.5)
for c in ("k", "space", "k"): key(f"- {c}", 0.15)
got = next((e["text"] for e in els() if e["key"] == "address-bar"), None) or next((e["text"] for e in els() if e["role"].lower().replace(" ", "") == "textfield" and e["text"]), None)
say(got == "k k", f"a field in the private window: Space is typed, {got!r}. {who()}"); key("- esc", 0.4); key("- esc", 0.4)
for name in ("dark", "deep"):
    key("cmd t", 0.8); heard.clear(); ask(f"type http://{name}.test/"); key("- enter"); until(10, lambda: f"drawn-{name}" in heard); time.sleep(0.8)
writes("deep", "a page in the private window"); closes("a page in the private window", 1, private=True)
say(left(outside, listed()) == ([], []), f"and the first window's pages are as they were: {len(outside)}, {len(tabs())}")
part("the private window")
done()
