#!/usr/bin/env python3
"""travels.py <run> <pid>: a walk for chromium.sh (TRY=travels.py). A page that loads is stopped by Escape, by the button that Reload is meanwhile and
from the menu bar (#2897), and Command Left and Right go back and forward (#2896); a page or a field that uses one of these keys keeps it.
The sites are this file's own server, which the browser has as its proxy."""
import http.server, json, os, sys, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, middle, part, press, ready, say, shot, until
PARTS = ("stopped", "back and forward")  # chromium.sh fails a walk of which one was never played

SAYS = "<script>const tell = what => navigator.sendBeacon('/say?' + what); requestAnimationFrame(() => requestAnimationFrame(() => tell('drawn-' + document.title)))</script>"
KEEPS = "<script>addEventListener('keydown', e => { if (['Escape', 'ArrowLeft', 'ArrowRight'].includes(e.key)) { e.preventDefault(); tell('kept-' + e.key) } })</script>"
FIELD = "<textarea id=words style='position:absolute;left:100px;top:100px;width:500px;height:200px'>low water at six</textarea><script>words.onkeyup = () => tell('at-' + words.selectionStart)</script>"
PAGES = {"plain": "", "other": "", "keeps": KEEPS, "field": FIELD, "slow": "", "slowkeeps": KEEPS, "never": ""}
heard, asked = [], []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        name = self.headers.get("Host", "").removesuffix(".test")
        path = "/" + self.path.split("/", 3)[3] if self.path.startswith("http://") else self.path  # as a proxy is asked
        if name not in PAGES or path != "/": return self.send_error(404)
        asked.append(name)
        if name == "never": return time.sleep(25)  # not a word comes
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.end_headers()
        self.wfile.write(f"<!doctype html><title>{name}</title><h1>{name}</h1>{SAYS}{PAGES[name]}".encode()); self.wfile.flush()
        if name.startswith("slow"): time.sleep(25)  # the rest of it is long in coming
    def do_POST(self): heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def key(chord, rest=0.3):
    said = ask(f"key {chord}"); time.sleep(rest)
    if said.startswith("err"): sys.exit(f"{chord}: {said}")
def shown(): return next(t for t in call("browser.tabs")["tabs"] if t["active"])
def where(): return shown()["url"].removeprefix("http://").split(".test")[0]
def goes(name, drawn=True):
    """The person types the address."""
    asked.clear(); heard.clear(); key("cmd l", 0.1)
    if not until(10, lambda: "Search or enter address" in json.loads(ask("see")[3:])["screen"]["focus"]): sys.exit(f"Command L opens no field for {name}")
    ask(f"type http://{name}.test/"); key("- enter", 0.5)
    if not until(20, lambda: f"drawn-{name}" in heard if drawn else name in asked): sys.exit(f"{name} never came: {heard}, {asked}")
    time.sleep(0.4)
def in_page(): ask("move 900 500"); ask("click 900 500"); time.sleep(0.3)
def button(): return "Stop" if at("Stop") else "Reload" if at("Reload") else None

call("browser.open", {"url": "http://plain.test/", "newTab": True}); time.sleep(0.6)
if not until(30, lambda: "drawn-plain" in heard): sys.exit(f"the first page never came: {asked}")
say(bool(until(5, lambda: button() == "Reload")), f"a page that is there has Reload: {button()}")
goes("slow"); say(shown()["loading"] and bool(until(2, lambda: button() == "Stop")), f"while one loads the button is Stop: {button()}"); shot("stop")
in_page(); key("- esc"); say(bool(until(3, lambda: not shown()["loading"])), "Escape, pressed in it, stops it"); say(bool(until(2, lambda: button() == "Reload")), f"and the button is Reload: {button()}"); say(where() == "slow", "what came of it stays"); shot("stopped")
goes("slow"); until(2, lambda: at("Stop")); press("Stop"); say(bool(until(3, lambda: not shown()["loading"])), "the button stops it too"); say(bool(until(1, lambda: button() == "Reload")), "and is Reload at once")
n = asked.count("slow"); press("Reload"); say(bool(until(4, lambda: asked.count("slow") > n)), "pressed again it loads the page once more"); key("cmd .", 0.5); say(bool(until(3, lambda: not shown()["loading"])), "Command . stops it")
goes("plain"); goes("never", drawn=False); say(shown()["loading"], "a site that says nothing yet"); key("- esc"); say(bool(until(3, lambda: not shown()["loading"])), "is given up by Escape at once after its address was entered"); shot("given-up")
goes("slowkeeps"); in_page(); heard.clear(); key("- esc", 0.8); say("kept-Escape" in heard and shown()["loading"], f"a page that uses Escape keeps it, and goes on loading: {heard}"); press("Stop"); until(3, lambda: not shown()["loading"])
goes("slow"); key("cmd l"); key("- esc", 0.4); say(shown()["loading"], "in the address Escape closes the field, and the page goes on"); key("- esc", 0.4); say(bool(until(3, lambda: not shown()["loading"])), "a second one stops it")
part("stopped")

goes("plain"); goes("other"); in_page()
key("cmd left", 0.8); say(bool(until(3, lambda: where() == "plain")), f"Command Left goes back: {where()}")
key("cmd right", 0.8); say(bool(until(3, lambda: where() == "other")), f"Command Right goes forward: {where()}")
key("cmd right", 0.8); say(where() == "other", "and nowhere from the last page")
goes("keeps"); in_page(); heard.clear(); key("cmd left", 0.8); say("kept-ArrowLeft" in heard and where() == "keeps", f"a page that uses it keeps it: {heard}, {where()}")
goes("field"); ask("move 600 260"); ask("click 600 260"); time.sleep(0.3); heard.clear(); key("cmd left", 0.8); say("at-0" in heard and where() == "field", f"in a page's field it moves the cursor: {heard}, {where()}")
key("cmd right", 0.8); say("at-16" in heard and where() == "field", f"both ways: {heard}")
key("cmd l"); key("cmd left", 0.4); ask("type www."); time.sleep(0.3); say(where() == "field" and any((e["text"] or "").startswith("www.field.test") or (e["text"] or "").startswith("www.http") for e in els()), f"in our address field too: {[e['text'] for e in els() if 'www.' in (e['text'] or '')]}"); key("- esc", 0.4); key("- esc", 0.4)
part("back and forward")
done()
