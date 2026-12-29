#!/usr/bin/env python3
"""copy.py <run> <pid>: a walk for chromium.sh (TRY=copy.py). Copy, Cut, Paste, Select All, Undo and Redo, by their keys and by the Edit
menu, wherever a person selects or writes, with a page on screen beside it and without. What counts is what the pasteboard holds and
what the field says, never that a key was heard; the pasteboard is the driver's own (drive.m, `pb`)."""
import http.server, os, subprocess, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, part, press, ready, run, say, shot, until
PARTS = ("without a page", "the right panel", "beside a page", "Browser")  # chromium.sh fails a walk of which one was never played

PAGE = b"""<!doctype html><title>harbour</title><body style="font:20px system-ui;margin:0"><p id=words style="margin:20px">Boats ride the swell</p>
<input id=field style="margin:20px;font-size:20px;width:300px"><script>
const tell = what => navigator.sendBeacon('/say?' + encodeURIComponent(what))
field.oninput = () => tell('field=' + field.value); tell('drawn')
document.onselectionchange = () => tell('picked=' + getSelection())
</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/": return self.send_error(404)
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(PAGE))); self.end_headers(); self.wfile.write(PAGE)
    def do_POST(self):
        from urllib.parse import unquote
        heard.append(unquote(self.path.split("?", 1)[-1])); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
PORT = int(os.environ["TRY_PORT"])
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", PORT), Pages).serve_forever, daemon=True).start()
ready()

work = f"{run}/home/tides"; os.makedirs(work, exist_ok=True)
git = lambda *a: subprocess.run(["git", "-C", work, "-c", "user.name=W", "-c", "user.email=w@example.invalid", *a], check=True, capture_output=True)
open(f"{work}/tides.md", "w").write("Low water at six\nHigh water at noon\n"); git("init", "-q", "-b", "main"); git("add", "."); git("commit", "-qm", "one")
open(f"{work}/tides.md", "w").write("Low water at seven\nHigh water at noon\n")
SAY = "/say The pier stands over the mark\n\nThen the wind turned early\n\n```rust\nlet turn = harbour;\n```"
call("threads.start", {"provider": "mock", "cwd": work, "title": "Draw the chart", "text": SAY})
call("threads.start", {"provider": "mock", "cwd": work, "title": "Run the pumps", "text": "Start the pumps"})

def key(chord, rest=0.25):
    said = ask(f"key {chord}"); time.sleep(rest)
    if said.startswith("err"): sys.exit(f"{chord}: {said}")
board = lambda: ask("pb")[3:]
def item(name): return next((e for e in els() if name in (e["key"], e["name"])), None)
KEYS = {"Select All": "cmd a", "Copy": "cmd c", "Cut": "cmd x", "Paste": "cmd v", "Undo": "cmd z", "Redo": "shift+cmd z"}
def do(what, how):
    if how == "keys": return key(KEYS[what])
    said = ask(f"menu {what}"); time.sleep(0.25)
    if said.startswith("err"): print(f"     {said}")
def tell(ok, row, got): say(ok, f"{row}: {got}"); ok or shot("lost-" + "".join(c if c.isalnum() else "-" for c in row)[:60])

def field(row, enter, value):
    """A field: all of it is picked and copied, cut, put back, taken back and done again."""
    for how in ("keys", "menu"):
        enter(); key("cmd a", 0.1); key("- \x7f 51"); ask("type sea wall"); time.sleep(0.3); ask("pb nothing"); got = {}
        do("Select All", how); do("Copy", how); got["Copy"] = board() == "sea wall"
        ask("pb nothing"); do("Copy", how); got["what was copied stays selected"] = board() == "sea wall"
        ask("pb nothing"); do("Cut", how); got["Cut"] = board() == "sea wall" and not until(1, lambda: value() == "sea wall") and not value()
        ask("pb sea wall"); do("Paste", how); got["Paste"] = bool(until(2, lambda: value() == "sea wall"))
        do("Undo", how); got["Undo"] = bool(until(2, lambda: value() != "sea wall")); do("Redo", how); got["Redo"] = bool(until(2, lambda: value() == "sea wall"))
        lost = [k for k, ok in got.items() if not ok]
        tell(not lost, f"{row}, by {how}", f"all six" if not lost else f"NOT {', '.join(lost)}; it says {value()!r}, the pasteboard {board()!r}")
        key("cmd a", 0.1); key("- \x7f 51")
def words(row, pick, want, menu=True):
    """Text that is only read: picked with the pointer, then copied."""
    for how in ("keys", "menu") if menu else ("keys",):
        if not pick(): tell(False, f"{row}, by {how}", f"it is not on screen: {[e['text'] or e['name'] for e in els()][:60]}"); return
        time.sleep(0.3); got = {}
        ask("pb nothing"); do("Copy", how); first = board(); got["Copy"] = all(w in first for w in want)
        ask("pb nothing"); do("Copy", how); got["what was copied stays selected"] = board() == first != "nothing"
        lost = [k for k, ok in got.items() if not ok]
        tell(not lost, f"{row}, by {how}", f"copied {first!r}" if not lost else f"NOT {', '.join(lost)}; the pasteboard has {first!r}, who has the keys: {ask('has-keys')[3:]}, {ask('state')[3:90]}")
def holding(text, part=None): return next((e for e in reversed(els()) if text in ((e["text"] or "") + (e["name"] or "")) and (not part or e.get("part") == part) and e["at"][2] > 0), None)
def sweep(first, last=None, part=None):
    def go():
        a = until(6, lambda: holding(first, part)); b = a if not last else until(3, lambda: holding(last, part))
        if not a or not b: return False
        (x, y, w, h), (x2, y2, w2, h2) = a["at"], b["at"]
        line = min(h, 20) / 2
        ask(f"drag {x + 2} {y + line} {x2 + w2 - 3} {y2 + h2 - min(h2, 20) / 2} 8 15"); return True
    return go
def over(x, y, x2, y2):
    def go(): ask(f"drag {x} {y} {x2} {y2} 8 15"); return True
    return go
FILE_X, FILE_Y = 1127, 120
value_of = lambda name: lambda: ((e := item(name)) or {}).get("text") or ""

def find():
    # Its glass alone: what is typed after one press goes in it.
    if item("side-find-input-box"): press("side-find-input-box"); time.sleep(0.3)
    else: press("side-find-input")
def in_code(beside):
    key("ctrl 2", 0.6); press("Draw the chart"); time.sleep(0.6)
    field(f"the message box{beside}", lambda: press("composer-input"), value_of("composer-input"))
    field(f"the search of threads{beside}", find, value_of("side-find-input")); key("- esc"); key("- esc")
    press("Draw the chart"); time.sleep(0.6)
    words(f"a reply's text{beside}", sweep("The pier stands"), ["pier stands"])
    words(f"several paragraphs{beside}", sweep("The pier stands", "wind turned early"), ["pier stands", "wind turned"])
    words(f"a code block{beside}", sweep("let turn"), ["turn = "])
    copy_buttons(beside)
    press("Run the pumps"); time.sleep(0.8)
    # Folded to begin with: the turn, then its commands, then the one command.
    printed = lambda: next((e for e in els() if e["key"].endswith("-out-text") and (e["text"] or e["name"] or "").strip() == "mock" and e["at"][2] > 0), None)
    for words_of in ("Worked for", "Ran 1 command", "echo mock"):
        if printed(): break
        it = until(4, lambda: next((e for e in els() if words_of in (e["name"] or e["text"] or "") and e["role"] == "button" and e["at"][2] > 0), None))
        if it and not (words_of == "Worked for" and holding("Ran 1 command")): press(it["key"]); time.sleep(0.6)
    shot("command")
    def pick():
        out = printed()
        if not out: return False
        x, y, w, h = out["at"]; ask(f"drag {x + 2} {y + min(h, 20) / 2} {x + min(w, 120) - 3} {y + min(h, 20) / 2} 8 15"); return True
    words(f"a command's output{beside}", pick, ["mock"])
def copy_buttons(beside):
    """Each Copy button on screen, pressed with the mouse: what it copies are words of its own block."""
    said = until(4, lambda: holding("The pier stands")); x, y, w, h = said["at"]; ask(f"move {x + 5} {y + 5}"); time.sleep(0.4)
    marks = [e for e in els() if e["role"] == "button" and "copy" in (e["name"] + e["key"]).lower() and e["at"][2] > 0]
    if len(marks) < 2: tell(False, f"the Copy buttons{beside}", f"only {[(e['key'], e['name'], e['at']) for e in marks]}")
    for e in marks:
        x, y, w, h = e["at"]; ask("pb nothing"); ask(f"move {x + w / 2} {y + h / 2}"); time.sleep(0.2); ask(f"click {x + w / 2} {y + h / 2}"); time.sleep(0.4); got = board()
        tell("harbour" in got or "pier stands" in got, f"the Copy button {e['name'] or e['key']!r} at {round(y)}{beside}", f"copied {got!r}")

# ---- without a page beside it ----
in_code("")
part("without a page")
def panel(name):
    if not item("rp-tabs-add"): press("rp-toggle"); time.sleep(0.8)
    if not item(name): press("rp-tabs-add"); time.sleep(0.4)
    press(name); time.sleep(1.2)
panel("Diff"); words("a diff", over(1172, 114, 1330, 114), ["water at seven"])
panel("Files"); press("tides.md"); time.sleep(1.0); shot("file"); words("a file", over(FILE_X, FILE_Y, 1400, FILE_Y), ["water at noon"])
panel("Shell"); time.sleep(1.5); press("shell-grid" if item("shell-grid") else "Terminal")
for how in ("keys", "menu"):
    made = f"{work}/pasted-{how}"; ask(f"pb touch pasted-{how}"); do("Paste", how); time.sleep(0.4); key("- enter"); tell(bool(until(4, lambda: os.path.exists(made))), f"the Shell, by {how}", "Paste")
ask("type echo sea-wall"); key("- enter", 1.0); shot("shell")
g = (item("shell-grid") or item("Terminal") or {"at": [0, 0, 0, 0]})["at"]
def grid(): ask(f"drag {g[0] + 8} {g[1] + 14} {g[0] + g[2] - 20} {g[1] + 200} 8 15"); return g[2] > 0
words("the Shell's output", grid, ["sea-wall"])
# Control-C is the running program's, with words selected and without: the prompt answers again.
for held in (False, True):
    made = f"{work}/stopped-{held}"; ask("type sleep 100"); key("- enter", 1.0); held and grid(); key("ctrl c", 0.5); ask(f"type touch stopped-{held}"); key("- enter")
    say(bool(until(5, lambda: os.path.exists(made))), f"Control C ends a program in the Shell, {'with words selected' if held else 'with none selected'}")
part("the right panel")
# ---- with a page beside it: Preview in the right panel ----
panel("Preview"); press("Address"); key("cmd a", 0.1); ask(f"type http://127.0.0.1:{PORT}/"); key("- enter")
say(until(15, lambda: "drawn" in heard), "a page is on screen in Preview"); time.sleep(1); shot("beside")
in_code(", a page beside it")
part("beside a page")
# ---- Browser ----
heard.clear(); call("browser.open", {"url": f"http://127.0.0.1:{PORT}/", "newTab": True}); key("ctrl 1", 0.8); until(10, lambda: "drawn" in heard); time.sleep(1)
where = lambda: next((e["key"] for e in els() if e["role"].lower().replace(" ", "") in ("textfield", "combobox") and "side-find" not in e["key"]), "")
def address(): key("cmd l", 0.6)
field("the address, over a page", address, lambda: value_of(where())()); key("- esc"); key("- esc")
field("the search, beside a page in Browser", find, value_of("side-find-input")); key("- esc"); key("- esc")
LEFT = 230  # the page begins right of the sidebar
def in_page(): ask("move 420 95"); ask("click 420 95"); time.sleep(0.3)
def picked():
    in_page(); return True
def page_words():
    r = 0
    in_page(); time.sleep(0.3)  # a drag that starts on words already picked carries them away
    heard.clear(); ask(f"drag {LEFT + 12} 75 {LEFT + 260} 75 8 15"); return bool(until(2, lambda: any(h.startswith("picked=") and len(h) > 9 for h in heard)))
shot("page"); words("a page's text", page_words, ["ride the"])
last = lambda: next((h[6:] for h in reversed(heard) if h.startswith("field=")), "")
def page_field(): ask(f"move {LEFT + 120} 141"); ask(f"click {LEFT + 120} 141"); time.sleep(0.3)
field("a page's field", page_field, last)
part("Browser")
done()
