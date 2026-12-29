#!/usr/bin/env python3
"""back.py <run> <pid>: a walk for chromium.sh (TRY=back.py). What was closed comes back as it was left, and what shows after a close is
what the person saw before it: empty tabs, two pages of one address, a chat, a second window and a private one. The site is this file's own
server, which the browser has as its proxy."""
import http.server, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, gone, into, middle, part, press, ready, run, say, shot, until
PARTS = ("nothing to bring back", "the last page", "an empty tab", "again and again", "what was seen before", "a group", "the tab menu", "a second window", "the private window")  # chromium.sh fails a walk of which one was never played
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        page = f"<!doctype html><title>{host[:-5]}</title><h1>{host[:-5]}</h1><script>navigator.sendBeacon('/say?{host[:-5]}')</script>".encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_POST(self): heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()
def key(chord, rest=0.3): ask(f"key {chord}"); time.sleep(rest)
def rows(): return [e for e in els() if e["part"] == "sidebar" and e["role"].lower() == "button" and (e["key"].startswith("tab-") and e["key"][4:].isdigit() or e["key"].startswith("thread-") and "-act-" not in e["key"] and "menu" not in e["key"])]
def side():
    """The rows from the top, a star on the lit one."""
    return " ".join(("*" if "selected" in (e.get("state") or []) else "") + e["name"].replace("New tab", "empty") for e in rows())
def tabs(): return sorted(call("browser-native.tabs")["tabs"], key=lambda t: (t["window"], t["index"]))
def row(name): return next((e["key"] for e in rows() if e["name"] == name), "none")
def shows(want, what):
    """The sidebar comes to `want` and stays there."""
    it = until(15, lambda: side() == want); time.sleep(0.5); now = side(); right = bool(it) and now == want
    say(right, f"{what}: {now}" + ("" if right else f", and not {want}. The browser has {[(t['url'], t['active']) for t in tabs()]}")); right or shot("not-" + what.replace(" ", "-")[:40])
def go(name, chord="cmd t"):
    heard.clear(); key(chord, 0.8); ask(f"type http://{name}.test/"); key("- enter"); until(20, lambda: name in heard); time.sleep(0.6)
def clean():
    for t in tabs(): call("browser.close", {"tabs": [t["id"]]}, soft=True)
    until(10, lambda: side() in ("*empty", "empty")); time.sleep(0.5)
def beside(url): call("browser.open", {"url": url, "newTab": True}); time.sleep(1.2)
def open_empty(): beside("about:blank")
def new_window(how):
    """Its name, once the driver is in it."""
    before = {t["window"] for t in tabs()}; how(); name = until(10, lambda: next((t["window"] for t in tabs() if t["window"] not in before), None)); time.sleep(1.5)
    if not name: sys.exit("no new window came")
    into(name); return name
BACK = "cmd+shift t"

def ends(window):
    """Its own Close Window."""
    into(window); ask("menu Close Window"); say(bool(until(8, lambda: not [t for t in tabs() if t["window"] == window])), "a window is closed"); ask("key-window"); time.sleep(1)
key(BACK, 1.5); shows("*empty", "Shift-Command-T with nothing to bring back"); open_empty(); shows("empty *empty", "the next empty tab stays"); shot("nothing-back"); key("cmd w", 1.5); shows("*empty", "and is closed")
key(BACK, 0.05); go("early"); shows("*early", "a page opened right after such a press stays too, in the empty tab"); key("cmd w", 0.9); key(BACK, 0.05); go("later")
say(bool(until(8, lambda: sorted(side().replace("*", "").split()) == ["early", "later"])), f"a page that comes back and one opened at the same moment are both there: {side()}"); shot("both-at-once"); clean()
one = tabs()[0]["window"]; two = new_window(lambda: ask("menu New Window")); go("reef", "cmd l"); go("shoal"); ends(two); into(one); was = side(); key(BACK, 3)
print("     a window back:", [(t["window"], t["url"]) for t in tabs()], "was", was, flush=True); into(one); had = {t["id"] for t in tabs()}; open_empty(); time.sleep(1); new = [t for t in tabs() if t["id"] not in had]; say(len(new) == 1, f"after a press that brought a window back the next empty tab stays: {[(t['window'], t['url']) for t in new]}, the first window is {one}"); shot("window-back")
for w in {t["window"] for t in tabs()} - {one}: ends(w)
into(one); clean(); part("nothing to bring back")

go("one", "cmd l"); shows("*one", "one page"); key("cmd w"); shows("*empty", "it is closed"); key(BACK); shows("*one", "the last page is back, and no empty tab beside it")
go("two"); key("cmd w"); shows("*one", "the second is closed"); key("cmd w"); shows("*empty", "and the first"); key("cmd w", 1.2); shows("*empty", "and the empty one")
key(BACK); shows("*one", "the page is back, though an empty tab was closed after it"); key(BACK); shows("one *two", "and the one before it"); shot("both-back")
part("the last page")

press(row("one")); time.sleep(0.5); open_empty(); shows("one two *empty", "an empty tab"); key("cmd w", 1.5); key(BACK, 1.5); say("empty" not in side() and side().replace("*", "").startswith("one two"), f"closed alone it does not come back, but a page closed before it may: {side()}")
clean(); go("one", "cmd l"); open_empty(); beside("http://two.test/"); shows("one empty *two", "an empty tab among pages"); press("tabs-clear"); until(5, lambda: at("seam-closed-undo")); shows("*two", "Clear"); press("seam-closed-undo"); shows("one empty *two", "Undo puts it back among them")
clean(); go("one", "cmd l"); open_empty(); ask("type http://two.test/"); key("- enter", 1.5); key("cmd [", 1.5); shows("one *empty", "an empty tab with a page behind it"); key("cmd w", 1.2); key(BACK); shows("one *empty", "it is back"); key("cmd ]", 1.5); shows("one *two", "with its page")
part("an empty tab")

clean(); go("one", "cmd l"); go("two"); go("three"); press(row("two")); time.sleep(0.6)
for n in range(10): key("cmd w", 0.6); key(BACK, 0.9)
shows("one *two three", "closed and brought back ten times")
clean(); go("one", "cmd l"); go("same"); go("same"); shows("one same *same", "two pages of one address"); key("cmd w", 0.9); key("cmd w", 0.9); shows("*one", "both closed"); key(BACK, 0.1); key(BACK); until(15, lambda: side().count("same") == 2); say(side().replace("*", "") == "one same same", f"both are back: {side()}")
part("again and again")

work = f"{sys.argv[1]}/home/tides"; os.makedirs(work, exist_ok=True); call("threads.start", {"provider": "mock", "cwd": work, "title": "Read the gauge", "text": "/say low water at six"})
def lit(): return next((e["name"] for e in rows() if "selected" in (e.get("state") or [])), None)
key("ctrl 2", 0.8); press("Read the gauge"); time.sleep(0.8); press(row("one")); time.sleep(0.8); key("cmd w", 1.2); say(until(8, lambda: lit() == "Read the gauge"), f"after the page the chat shows, which was seen before it: {side()}"); shot("the-chat")
key(BACK, 1.5); say(until(8, lambda: lit() == "one"), f"and the page comes back in front: {side()}")
part("what was seen before")

key("ctrl 1", 0.6); clean(); go("fog", "cmd l"); go("canal"); go("delta")
x, y = middle(row("canal")); to = middle(row("delta")); to = x + 8, to[1] + (4 if to[1] < y else -4); ask(f"move {x} {y}"); ask(f"down {x} {y}")
for i in range(1, 31): k = i / 30; ask(f"move {x + (to[0] - x) * k} {y + (to[1] - y) * k}"); time.sleep(0.016)
time.sleep(1); shot("over-a-row"); ask(f"up {to[0]} {to[1]}"); time.sleep(1); ask("type Waters"); key("- enter"); say(bool(until(5, lambda: any(e["name"] == "Waters" for e in els()))), "two of three in a group"); press(row("delta")); time.sleep(1); was = side(); print("     grouped:", was, flush=True)
for _ in range(3): key("cmd w", 1.0)
print("     all closed:", side(), flush=True)
for _ in range(3): key(BACK, 1.8)
say(side().replace("*", "").split()[-3:] == was.replace("*", "").split()[-3:] and "empty" not in side(), f"three closed one by one are back in their places: {side()}, before {was}"); shot("one-by-one")
part("a group")

def picks(name, item): press(row(name), how="rclick"); until(5, lambda: at(item)); press(item); time.sleep(1.2)
clean(); go("one", "cmd l"); go("two"); go("three"); press(row("two")); time.sleep(0.5); key(BACK, 0.05); picks("one", "New tab below"); time.sleep(1)
print("     below one:", side(), flush=True); say("one *empty" in side().replace("Read the gauge ", ""), f"New tab below, right after Shift-Command-T, stays: {side()}"); key("cmd w", 1.2)
clean(); go("one", "cmd l"); go("two"); go("three"); open_empty(); beside("http://four.test/"); press(row("two")); time.sleep(0.6); was = side(); chat = "Read the gauge "
picks("two", "Close other tabs"); until(5, lambda: at("seam-closed-undo")); shows(chat + "*two", "Close others"); shot("close-others"); press("seam-closed-undo"); shows(was, "Undo puts all of them back in their places, the empty one too")
picks("two", "Close tabs below"); until(5, lambda: at("seam-closed-undo")); shows(chat + "one *two", "Close tabs below"); press("seam-closed-undo"); shows(was, "and Undo after it")
one = tabs()[0]["window"]; print("     to a window from:", side(), flush=True); picks("three", "Move to new window"); time.sleep(1.5); out = next((t["window"] for t in tabs() if "three" in t["url"]), "")
say(out not in ("", one), "Move to new window"); into(out); shows(chat + "*three", "the page is alone in the new window"); key("cmd w", 2); into(one); had = side(); say("three" not in had, f"it is closed there: {had}"); key(BACK, 2.5)
# Not the empty tab that "New tab below" opened and Command W closed alone. As in Chrome a page comes back to the window it was closed in.
say(side() == had and [t["window"] for t in tabs() if "three" in t["url"]] == [out], f"Shift-Command-T in the first window brings that page back where it was closed: {[(t['window'], t['url']) for t in tabs()]}"); shot("after-moving")
for w in {t["window"] for t in tabs()} - {one}: ends(w)
into(one); part("the tab menu")

one = tabs()[0]["window"]; two = new_window(lambda: ask("menu New Window")); go("reef", "cmd l"); go("shoal"); pages = lambda: " ".join(r for r in side().split() if r.strip("*") in ("reef", "shoal"))
say(pages() == "reef *shoal", f"two pages in a second window: {side()}"); key("cmd w", 1.2); say(pages() == "*reef", f"one is closed: {side()}")
into(one); was = side(); into(two); key(BACK, 1.8); say(pages() == "reef *shoal", f"and back in it: {side()}"); shot("second-window"); into(one); say(side() == was, f"the first window is as it was: {side()}, before {was}")
part("a second window")

dark = new_window(lambda: ask("key cmd+shift n")); go("cove", "cmd l"); go("dark"); pages = lambda: " ".join(r for r in side().split() if r.strip("*") in ("cove", "dark"))
say(pages() == "cove *dark", f"two private pages: {side()}"); key("cmd w", 1.2); say(pages() == "*cove", f"one is closed: {side()}"); key(BACK, 2.0); say(pages() == "*cove", f"and stays closed, as nothing is kept of it: {side()}"); shot("private"); go("dark")
said = lambda: " ".join((e["name"] or "") + " " + (e["text"] or "") for e in els()); hides = lambda: "cove" not in said() and "dark" not in said()
into(two); say("reef" in side() and hides(), f"back in the ordinary window, no private page's name: {side()}"); key("cmd w", 1.2); say(hides(), f"nor after a close in it: {side()}"); shot("beside-private"); key(BACK, 1.8); say("shoal" in side() and hides(), f"Shift-Command-T there brings back its own page: {side()}")
into(dark); say(pages() == "cove *dark", f"and the private one has its two: {side()}"); key("cmd w", 1.2); key("cmd w", 2.5); into(one); say(hides(), f"the private window is gone, and the first is there: {side()}"); had = side()
for _ in range(3): key(BACK, 1.8)
say(hides(), f"Shift-Command-T there brings back none of its pages: {side()}, before {had}"); shot("after-private")
part("the private window")
key("cmd q"); until(20, gone); time.sleep(1)
def holds(path):
    try: got = open(path, "rb").read()
    except OSError: return False
    return any(w.encode() in got or w.encode("utf-16-le") in got for w in ("cove.test", "dark.test"))
names = [os.path.join(d, f) for d, _, fs in os.walk(sys.argv[1]) for f in fs if f not in ("out", "sock.in")]  # these two are the driver's own
say(len(names) > 20 and not [n for n in names if holds(n)], f"nothing private is on the disk, of {len(names)} files: {[n for n in names if holds(n)][:5]}")
done()
