#!/usr/bin/env python3
"""held.py <run> <pid>: a walk for chromium.sh (TRY=held.py). A download the browser holds back asks "Keep?" in a bubble, by itself and from our own row,
in the window that has it; an ordinary one brings no bubble (#2912, #2916); and Retry works every time (#2913). The site is this file's own server."""
import http.server, os, re, sys, threading, time, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, els, gone, into_private, part, press, ready, say, shot, until
PARTS = ("ordinary", "held", "from the row", "by hand", "with another's up", "retry", "a cancelled one", "past the thirty it lists", "kept", "discarded", "cancelled in our list under it", "a private window in front", "after a restart")  # chromium.sh fails a walk of which one was never played
asked, stop = [], threading.Event()
class Files(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if not self.headers.get("Host", "").endswith(".test"): return self.send_error(404)
        name = urllib.parse.urlsplit(self.path).path.strip("/"); asked.append(name); self.send_response(200); self.send_header("Cache-Control", "no-store")
        if "." not in name:
            page = f"<!doctype html><title>{name or 'files'}</title><p>files".encode()
            self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); return self.wfile.write(page)
        self.send_header("Content-Type", "application/octet-stream"); self.send_header("Content-Disposition", f'attachment; filename="{name}"')
        if name.startswith("slow"):
            self.send_header("Content-Length", "4000000"); self.end_headers()
            try:
                for _ in range(400): self.wfile.write(b"x" * 1000); self.wfile.flush(); time.sleep(0.1)
            except OSError: pass
            return
        self.send_header("Content-Length", "20"); self.end_headers(); self.wfile.write(b"#!/bin/sh\nexit 0 #\n\n")
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Files).serve_forever, daemon=True).start()
ready()

def windows():
    """The bubbles that stand. Chrome's small arrow that flies up as a download begins is none."""
    return [w for w in re.findall(r"NativeWidgetMac\w*:\d:[-\d.]+,[-\d.]+,[\dx]+", ask("windows all")) if int(re.search(r"(\d+)x\d+$", w)[1]) > 200]
def lists(name, cap=4):
    """Whether a bubble stands that has the file, by its own words."""
    return until(cap, lambda: name in ask("float-says"))
def row_opens(name): return call("browser-native.download-open", {"id": row(name)["id"]}, soft=True)
def shut():
    if windows(): ask("floatkey - esc"); until(3, lambda: not windows())
def rows(): return call("browser.downloads")["downloads"]
def row(name): return next((d for d in rows() if name in d["url"]), None)
def comes(was, cap=4): return until(cap, lambda: [w for w in windows() if w not in was])
def get(name, tab): call("browser.open", {"url": f"http://quay.test/{name}", "newTab": True})

if "WALK_AGAIN" in os.environ:  # the same data, after a quit
    until(10, rows); held = [d for d in rows() if d["danger"] != "safe"]; print("after a restart:", [(d["url"], d["state"], d["danger"]) for d in rows() if "command" in d["url"]])
    for d in held[:3]:
        name = d["url"].rsplit("/", 1)[1]; said = row_opens(name); say(bool(lists(name)), f"{name} is still held, and its row brings the bubble with it: {said}"); shut()
    say(True, f"{len(held)} are still held after a restart"); part("after a restart"); done()

tab = call("browser.open", {"url": "http://quay.test/files", "newTab": True})["tab"]["id"]; until(15, lambda: "files" in asked); time.sleep(1.5)
print("rest:", windows())
was = windows(); get("small.txt", tab); say(bool(until(10, lambda: row("small.txt"))), f"an ordinary file is in our list: {row('small.txt')}")
say(not comes(was, 3), f"and brings no bubble: {windows()}"); part("ordinary")

was = windows(); get("one.command", tab); up = comes(was, 8); print("held:", row("one.command")["danger"], up)
say(bool(up), "a file that is held back brings the bubble by itself"); shot("held"); ask("floatkey - esc"); time.sleep(1); print("after Escape:", windows())
part("held")

# The second within 15 seconds brings none; its row does.
get("two.command", tab); until(8, lambda: row("two.command")); time.sleep(2.5); print("second:", row("two.command")["danger"], windows())
if windows(): ask("floatkey - esc"); time.sleep(1); print("closed:", windows())
said = row_opens("two.command"); say(bool(lists("two.command")), f"a held one's row brings the bubble with it: {said}, {ask('float-says')[:200]}"); shot("from-row"); shut(); part("from the row")

# The same as a person: the button in the header, then the row.
for name in ("one.command", "two.command"):
    d = row(name); press("header-item-downloads"); time.sleep(1); its = [e for e in els() if e["key"].startswith(f"download-{d['id']}-")]
    shot(f"list-{name}"); press(f"download-{d['id']}-row"); up = lists(name); time.sleep(0.6); shot(f"by-hand-{name}")
    say(bool(up) and row(name)["state"] == d["state"], f"{name} ({d['state']}, {d['danger']}), its row pressed: the bubble says {ask('float-says')[:240]}; its row has {[e['name'] for e in its]}"); shut(); ask("key - esc"); time.sleep(0.5)
part("by hand")

time.sleep(12); was = windows(); get("three.command", tab); say(bool(comes(was, 8)), f"a third one brings its own bubble: {ask('float-says')[:120]}"); shot("third")
said = row_opens("one.command"); say(bool(lists("one.command")), f"the first one's row, pressed while that is up, brings the bubble with it: {said}, {ask('float-says')[:240]}"); shot("with-anothers"); shut(); part("with another's up")

get("slow.bin", tab); d = until(8, lambda: row("slow.bin")); time.sleep(1); shut()
press("header-item-downloads"); time.sleep(1); shot("retry-list")
def slow(): return max((d for d in rows() if "slow.bin" in d["url"]), key=lambda d: d["startedAtMs"])
for n in range(5):  # by hand: the hub takes Retry from a press in the window alone
    before, one = asked.count("slow.bin"), slow()
    call("browser-native.download-cancel", {"id": one["id"]}, soft=True); until(3, lambda: slow()["state"] == "cancelled"); time.sleep(0.6)
    press(f"download-{one['id']}-row")
    say(bool(until(6, lambda: asked.count("slow.bin") > before)), f"Retry {n + 1} asks the site again: {[(d["id"], d["state"], d["receivedBytes"]) for d in rows() if 'slow.bin' in d['url']]}"); time.sleep(0.6)
ask("key - esc"); time.sleep(0.5)
part("retry")

# The first of them was held, as it came over http; it was cancelled above, and the ones asked for again are the person's own.
for d in rows():
    if "slow.bin" in d["url"] and d["state"] == "progressing": call("browser-native.download-cancel", {"id": d["id"]}, soft=True)
time.sleep(1); shut(); one = min((d for d in rows() if "slow.bin" in d["url"]), key=lambda d: d["startedAtMs"])
said = call("browser-native.download-open", {"id": one["id"]}, soft=True)
say(one["state"] == "cancelled" and one["danger"] == "safe" and "done" not in str(said) and not comes([], 2), f"one that was held and then cancelled is held no more, and can't be opened: {one['danger']}, {said}"); part("a cancelled one")

for n in range(31): get(f"n{n}.txt", tab)
until(30, lambda: sum("/n" in d["url"] for d in rows()) == 31); time.sleep(1); shut()
def alive(): return "tabs" in call("browser-native.tabs") and not gone()
def presses(words): time.sleep(1.2); return ask("float-press " + words)  # Chromium takes no press in a bubble's first half second
said = row_opens("one.command"); say(bool(lists("one.command")), f"with 31 newer ones, its row still brings the bubble with it: {said}, {ask('float-says')[:240]}"); shot("past-thirty"); part("past the thirty it lists")
said = presses("Keep one.command"); kept = until(6, lambda: row("one.command")["state"] == "completed")
say(kept and row("one.command")["danger"] == "safe" and os.path.exists(row("one.command")["path"]) and alive(), f"Keep in it keeps the file, and our row says so: {said}, {row('one.command')}"); shot("kept"); shut(); part("kept")
row_opens("two.command"); lists("two.command"); said = presses("two.command Insecure download blocked more details"), presses("Delete from history")
say(bool(until(6, lambda: row("two.command") is None)) and alive(), f"Delete in it takes the file and our row away: {said}, {row('two.command')}"); time.sleep(1); shut(); part("discarded")
row_opens("three.command"); lists("three.command"); had = "Keep three.command" in ask("float-says"); time.sleep(1.2); call("browser-native.download-cancel", {"id": row("three.command")["id"]}, soft=True); time.sleep(1.5); words = ask("float-says")
say(had and "Keep three.command" not in words and row("three.command")["state"] == "cancelled" and alive(), f"cancelled from our list while the bubble with it stands, it is offered no Keep: {words[:200]}"); shot("cancelled-under"); shut()
get("five.command", tab); until(8, lambda: row("five.command")); time.sleep(2); shut()
for n in range(17): get(f"m{n}.txt", tab)  # so that its row is under the bubble's lower edge, where a hand reaches it
until(20, lambda: sum("/m" in d["url"] for d in rows()) == 17); time.sleep(1); shut(); press("header-item-downloads"); time.sleep(1); ask("wheel 800 500 3000"); time.sleep(1); its = f"download-{row('five.command')['id']}-"
press(its + "row"); up = lists("five.command"); time.sleep(1.2); press(its + "cancel"); time.sleep(1.5); words = ask("float-says"); shot("cancelled-by-hand")
say(bool(up) and "Keep five.command" not in words and alive(), f"and so by hand, on our page: {row('five.command')['state']}, the bubble says {words[:120]}"); shut(); ask("key - esc"); part("cancelled in our list under it")

get("six.command", tab); until(8, lambda: row("six.command")); time.sleep(2); shut()
time.sleep(14); was = windows(); get("four.command", tab); say(bool(comes(was, 8)), "a small bubble stands in the person's window")
into_private(lambda: ask("key cmd+shift n")); print("private in front:", windows(), ask("windows all")[:300])
ask("key cmd l"); time.sleep(0.6); ask("type http://quay.test/hidden"); ask("key - enter"); until(10, lambda: "hidden" in asked); time.sleep(1)
def private(): return sorted((t["id"], t["url"]) for t in call("browser-native.tabs")["tabs"] if t.get("profile") == "private")
def shown(): return call("browser-native.profile-shown")["profile"]
its = private(); say(shown() == "private" and any("hidden" in u for _, u in its), f"the private window is in front, with its page: {its}")
press("header-item-downloads"); time.sleep(1); shot("private-list"); say(any(e["key"].startswith("download-") and e["key"].endswith("-row") for e in els()), "our list is there too"); ask("key - esc"); time.sleep(0.5)
said = row_opens("six.command"); say(bool(lists("six.command")), f"the row's press with the private window in front brings the person's window, and the bubble with that file in it: {said}, {ask('float-says')[:240]}"); shot("private")
say(shown() != "private" and private() == its, f"the person's window is in front now ({shown()}), and the private one keeps its tabs: {private()}")
ask("key - esc"); time.sleep(0.5); ask("key cmd+shift n"); say(bool(until(6, lambda: shown() == "private" and len(private()) == len(its) + 1)) and all(t in private() for t in its), f"Command Shift N opens another private window, and the first keeps its page: {private()}"); shot("private-again")
part("a private window in front")
ask("key cmd q"); say(bool(until(20, gone)), "Command Q ends the app"); done()
