#!/usr/bin/env python3
"""uploads.py <run> <pid>: a walk for chromium.sh (TRY=uploads.py). A page asks for files, by a press, by Space and by its script, and gets
one, several, a folder or none, as often as it asks (#2933), from the panel ⌘O opens too. What counts is what the page can read of them. The site is this file's own server, which
the browser has as its proxy."""
import http.server, json, os, re, sys, threading, time, unicodedata, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, part, ready, run, say, shot, until
PARTS = ("one", "several", "a folder")  # chromium.sh fails a walk of which one was never played

PAGE = b"""<!doctype html><title>files</title><style>body{margin:0}input,button{position:absolute;left:100px;width:400px;height:40px}</style>
<input type=file id=one style="top:100px"><button id=script style="top:200px">By script</button><input type=file multiple id=several style="top:300px"><input type=file webkitdirectory id=folder style="top:400px"><script>
const tell = what => navigator.sendBeacon('/say?' + encodeURIComponent(JSON.stringify(what)))
for (const field of document.querySelectorAll('input')) {
  field.oncancel = () => tell([field.id, 'cancel'])
  field.onchange = async () => tell([field.id, await Promise.all([...field.files].map(async f => f.name + ': ' + await f.text()))])
}
script.onclick = () => one.showPicker()
requestAnimationFrame(() => requestAnimationFrame(() => tell('drawn')))
</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.headers.get("Host") != "files.test": return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(PAGE))); self.end_headers(); self.wfile.write(PAGE)
    # Chromium on a Mac gives a name's accents apart from their letters, whatever the disk has: they are put together here.
    def do_POST(self): heard.append(json.loads(unicodedata.normalize("NFC", urllib.parse.unquote(self.path.split("?", 1)[-1])))); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
work = f"{run}/home/tides"; os.makedirs(f"{work}/deep")
for name in ("low", "high", "maré é"): open(f"{work}/{name}.txt", "w").write(f"{name} water")
call("browser.open", {"url": "http://files.test/", "newTab": True})
if not until(30, lambda: "drawn" in heard): sys.exit(f"the page was never drawn: {heard}")
time.sleep(0.6)

ROWS = {"one": 100, "script": 200, "several": 300, "folder": 400}
def press(what): ask(f"move 350 {60 + ROWS[what]}"); ask(f"click 350 {60 + ROWS[what]}")
def space(what): ask("key - space")  # the field that was pressed last has the focus
def panel(words=""): return ask(f"panel {words}".strip())
def asks(how, what, wants):
    heard.clear(); how(what); got = until(3, lambda: (p := panel()) != "ok none" and p)
    say(got == f"ok {wants}", f"{what}, by {how.__name__}: the panel says {got}"); return got
def gives(what, words, want):
    """What was chosen, and what the page then has."""
    said = panel(words); until(5, lambda: heard)
    say(said.startswith("ok") and [[f, sorted(has) if isinstance(has, list) else has] for f, has in heard] == [want], f"{what}, {words.replace(work + '/', '')}: {said}, and the page has {heard}")
    say(panel() == "ok none", "and no panel is up any longer")
def refused(what, words):
    said = panel(words); time.sleep(0.3)
    say(said.startswith("err") and not heard and panel() != "ok none", f"{what}, {words.replace(work + '/', '')}: {said}, and the panel waits on")

ONE, SEVERAL, FOLDER = "open, files, one", "open, files, several", "open, folders, one"
asks(press, "one", ONE); gives("one", f"choose {work}/low.txt", ["one", ["low.txt: low water"]]); shot("one")
asks(press, "one", ONE); gives("one", "cancel", ["one", "cancel"])
asks(space, "one", ONE); gives("one", f"choose {work}/maré é.txt", ["one", ["maré é.txt: maré é water"]])
asks(press, "script", ONE); gives("one", f"choose {work}/high.txt", ["one", ["high.txt: high water"]])
asks(press, "one", ONE); refused("one", f"choose {work}/low.txt|{work}/high.txt"); refused("one", f"choose {work}/none.txt"); refused("one", f"choose {work}/deep"); gives("one", "cancel", ["one", "cancel"])
part("one")
asks(press, "several", SEVERAL); gives("several", f"choose {work}/low.txt|{work}/high.txt", ["several", ["high.txt: high water", "low.txt: low water"]])
asks(press, "several", SEVERAL); gives("several", f"choose {work}/low.txt", ["several", ["low.txt: low water"]]); shot("several")
asks(press, "several", SEVERAL); gives("several", "cancel", ["several", "cancel"])
part("several")
asks(press, "folder", FOLDER); refused("folder", f"choose {work}/low.txt"); gives("folder", "cancel", ["folder", "cancel"])
def question(): return re.search(r"NativeWidgetMacNSWindow:\d:(-?\d+),(-?\d+),\d+x(\d+):[^:]*:Upload 3 files to this site[?]", ask("windows all"))
for answer, right, want in (("Cancel", 304, []), ("Upload", 389, ["high.txt: high water", "low.txt: low water", "maré é.txt: maré é water"])):
    asks(press, "folder", FOLDER); said = panel(f"choose {work}")  # then the browser asks whether the site may have them all
    up = until(8, question); say(up and not heard, f"folder: {said}, the browser asks, and the page has nothing yet: {heard}")
    if not up: break
    x, y, _, h = [float(n) for n in ask("frame")[3:].split()]; left, low, high = map(int, up.groups()); at = f"{left + right - x:.0f} {y + h - low - high + 126:.0f}"
    time.sleep(1.2); shot(f"folder-{answer}"); ask(f"move {at}"); time.sleep(0.8); ask(f"click {at}")  # for half a second it takes no press, so that nobody says yes by chance
    until(5, lambda: heard); say([[f, sorted(has)] for f, has in heard] == [["folder", want]], f"folder, {answer}: the page has {heard}")
    say(panel() == "ok none" and until(3, lambda: not question()), "and neither the panel nor the question is up any longer")
part("a folder")
done()
