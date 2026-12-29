#!/usr/bin/env python3
"""failed.py <run> <pid>: a walk for chromium.sh (TRY=failed.py): a page that cannot load says why in Intra's words, over the browser's
own page, with a way on; and a page the browser keeps back for safety stays the browser's. The network is never turned off: "This Mac is
offline" is a test's alone (failed_tests.blood)."""
import http.server, json, os, ssl, subprocess, sys, threading, time
sys.path.insert(0, os.path.join(os.environ["ENGINE_DIR"], "ui/host/try"))
from app import ask, at, call, done, els, part, press, ready, run, say, shot, until
PARTS = ("why", "again", "beside", "history", "kept")  # chromium.sh fails a walk of which one was never played

def free():
    import socket
    s = socket.socket(); s.bind(("127.0.0.1", 0)); p = s.getsockname()[1]; s.close(); return p
class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = b"<!doctype html><title>good</title><p>good</p>"
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def log_message(self, *a): pass
def serve(port, tls=None):
    s = http.server.ThreadingHTTPServer(("127.0.0.1", port), Page)
    if tls: s.socket = tls.wrap_socket(s.socket, server_side=True)
    threading.Thread(target=s.serve_forever, daemon=True).start()
good, dead, later, bad = free(), free(), free(), free()
serve(good)
subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", f"{run}/k.pem", "-out", f"{run}/c.pem", "-days", "1", "-subj", "/CN=localhost"], check=True, capture_output=True)
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain(f"{run}/c.pem", f"{run}/k.pem"); serve(bad, ctx)
ready()

def key(chord, rest=0.6): ask(f"key {chord}"); time.sleep(rest)
def words(): return " | ".join(x for e in els() if e["part"] != "sidebar" for x in (e.get("name"), e.get("text")) if x)
def ours(): w = words(); return next((t for t in ("Couldn't find", "Couldn't reach", "This Mac is offline", "This page crashed", "This page didn't load") if t in w), "")
def tab(): return next(t for t in call("browser-native.tabs")["tabs"] if t["active"])
def open_tab(url): call("browser.open", {"url": url, "newTab": True}); time.sleep(1)
def travel(url): call("browser.navigate", {"tab": tab()["id"], "kind": "url", "url": url})
def says(part_of, what, name):
    ok = bool(until(10, lambda: part_of in words())); say(ok, f"{what}: {words()[:220]}"); shot(name); return ok

open_tab("http://nobody.invalid/"); says("Couldn't find nobody.invalid", "a name nobody has", "no-name"); say(bool(at("failed-search")), "with a search for it")
open_tab(f"http://127.0.0.1:{dead}/"); says("Couldn't reach 127.0.0.1", "a port with no server", "no-server"); say("Is its server running?" in words(), "asked whether it runs")
open_tab(f"file://{run}/no-such-file.txt"); says("Couldn't find no-such-file.txt", "a file that is gone", "no-file")
open_tab(f"http://127.0.0.1:{good}/"); travel("chrome://crash"); says("This page crashed", "a crashed tab", "crashed")
open_tab(f"http://127.0.0.1:{good}/"); key("cmd f"); travel("chrome://crash"); says("This page crashed", "a crash while Find is open", "crashed-find"); say(not [e for e in els() if e["key"].startswith("find-") and e["key"] != "find-button"], f"and no Find stands over it: {[e['key'] for e in els() if e['key'].startswith('find')]}")
part("why")

open_tab(f"http://127.0.0.1:{later}/"); says("Couldn't reach", "a server not yet there", "later"); serve(later); key("enter", 2)
say(bool(until(10, lambda: not ours())) and "good" in tab()["title"], f"Enter tries again, and the page is there: {tab()['title']!r}, {ours()!r}"); shot("there")
open_tab(f"http://127.0.0.1:{dead}/"); says("Couldn't reach", "and one more", "dead"); press("Reload"); time.sleep(2); say(bool(ours()), f"Reload on a dead one says it again: {ours()!r}")
open_tab(f"http://127.0.0.1:{dead}/x"); key("space", 2); say(bool(ours()), f"Space reloads, and no game: {words()[:160]}")
part("again")

open_tab(f"http://127.0.0.1:{good}/"); ask("menu split view"); time.sleep(1.5); travel(f"http://127.0.0.1:{dead}/split"); time.sleep(3)
say(not ours(), f"in a split the browser's own page stays: {words()[:160]!r}"); shot("split"); ask("menu split view"); time.sleep(1.5)
part("beside")

open_tab(f"http://127.0.0.1:{good}/"); travel("http://nobody.invalid/back"); says("Couldn't find nobody.invalid", "a page after a good one", "gone")
key("cmd [", 2); say(not ours() and "good" in tab()["title"], f"Back leaves it: {ours()!r} {tab()['url']}")
key("cmd ]", 3); says("Couldn't find nobody.invalid", "and Forward says it again", "forward")
rows = lambda: [e for e in els() if e["part"] == "sidebar" and e["key"].startswith("tab-")]
named = lambda n: next(e["key"] for e in rows() if e["name"] == n)
press(named("127.0.0.1")); time.sleep(1); first = ours(); press(named("nobody.invalid")); time.sleep(1)
say(first == "Couldn't reach" and ours() == "Couldn't find", f"two failed tabs one after the other: {first!r}, {ours()!r}")
part("history")

open_tab(f"https://127.0.0.1:{bad}/"); time.sleep(4); say(not ours(), f"a bad certificate keeps the browser's own page: {words()[:160]!r}"); shot("certificate")
part("kept")
done()
