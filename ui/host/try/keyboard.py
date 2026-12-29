"""What the walks of the keyboard have at hand (keys.py, picked.py, players.py, words.py, menus.py): pages that tell every key they hear, served by this file to a
browser that has it as its proxy, a chat, and who has the keys now."""
import http.server, os, sys, threading, time
from app import ask, at, call, els, press, ready, say, shot, until

# A page that tells every key it hears, as a player does.
PLAYER = """<!doctype html><title>%s</title><style>body{margin:0}#film{width:100%%;height:500px;background:#246}</style><div id=film tabindex=-1></div><script>
const tell = what => navigator.sendBeacon('/say?' + what)
for (const kind of ['keydown', 'keypress', 'keyup']) addEventListener(kind, e => tell(kind + '-' + (e.key == ' ' ? 'space' : e.key)))
addEventListener('mousedown', () => tell('pressed'))
if (document.title == 'film') {
  const paint = document.createElement('canvas'), video = document.createElement('video'), ink = paint.getContext('2d')
  setInterval(() => { ink.fillStyle = `hsl(${Date.now() / 9 %% 360} 60%% 50%%)`; ink.fillRect(0, 0, 300, 150) }, 40)
  video.muted = true; video.srcObject = paint.captureStream(25); video.style = 'width:100%%;height:100%%'; film.append(video)
  video.onplaying = () => tell('plays'); video.onpause = () => tell('stops'); video.play()
  const turn = () => video.paused ? video.play() : video.pause()
  film.onclick = () => film.focus()
  addEventListener('keydown', e => { if (e.key == ' ' || e.key == 'k') { e.preventDefault(); turn() } if (e.key == 'f') document.fullscreenElement ? document.exitFullscreen() : film.requestFullscreen() })
  document.addEventListener('fullscreenchange', () => tell(document.fullscreenElement ? 'in' : 'out'))
}
requestAnimationFrame(() => requestAnimationFrame(() => tell('drawn-' + document.title)))
</script>"""
heard = []
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        host = self.headers.get("Host", "")
        if not host.endswith(".test"): return self.send_error(404)
        page = (PLAYER % host[:-5]).encode()
        self.send_response(200); self.send_header("Content-Type", "text/html"); self.send_header("Content-Length", str(len(page))); self.end_headers(); self.wfile.write(page)
    def do_POST(self): heard.append(self.path.split("?")[-1]); self.send_response(204); self.end_headers()
    def do_CONNECT(self): self.send_error(502)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["TRY_PORT"])), Pages).serve_forever, daemon=True).start()
ready()

def who():
    state = ask("state"); slot = state.split("keys=")[-1].split(" ")[0]  # live.blood `keys`
    return f"{ask('has-keys')[3:]}, shell_keys {'ours' if slot == '0' else 'page' if slot == '1' else 'the page in slot ' + slot}, {state.split(' keys=')[0][3:]}"
def key(chord, rest=0.0):
    said = ask(f"key {chord}"); time.sleep(rest)
    if said.startswith("err"): sys.exit(f"{chord}: {said}")
def browser(): key("ctrl 1", 0.8)
def code(): key("ctrl 2", 0.8)
def text(name): return next((e["text"] for e in els() if e["key"] == name), None)

def field(row, name, empty):
    """A field of ours has the cursor: what is typed is in it."""
    if not until(8, lambda: at(name)): return say(False, f"{row}: {name} is not on screen: {[e['key'] for e in els()]}")
    before = who(); empty()
    for c in ("k", "space", "k"): key(f"- {c}", 0.15)
    got = until(2, lambda: (t := text(name)) == "k k" and t) or text(name)
    say(got == "k k", f"{row}: Space is typed, {got!r}. {before}")
    empty()
def page(row, kinds=("keydown", "keypress", "keyup")):
    """The page has the keys: it hears each one go down, be typed and go up."""
    before, seen = who(), {}
    for one in ("space", "k"):
        heard.clear(); key(f"- {one}")
        want = [f"{kind}-{one}" for kind in kinds]
        until(2, lambda: all(w in heard for w in want)); seen[one] = [w.split("-")[0] for w in want if w in heard]
        time.sleep(0.2)
    ok = all(len(s) == len(kinds) for s in seen.values())
    if not ok: shot("lost-" + row.split(",")[0])
    say(ok, f"{row}: the page hears Space {seen['space'] or 'not at all'} and k {seen['k'] or 'not at all'}. Before: {before}. After: {who()}")
def pressed():
    ask("move 800 400"); ask("click 800 400"); time.sleep(0.4)
def wipe(): key("cmd a", 0.1); key("- \x7f 51", 0.2)

class Opened(dict):
    """The pages opened, by their titles: each tab's id as it is now. One left alone for 45 seconds sleeps, and has another id from then on."""
    def __getitem__(self, name):
        there = call("browser.tabs")["tabs"]
        if not any(t["id"] == self.get(name) for t in there): self[name] = next((t["id"] for t in there if t["url"] == f"http://{name}.test/"), self.get(name))
        return self.get(name)
tabs = Opened()
def row(name): press(f"tab-{tabs[name]}"); time.sleep(0.5)
def opens(*names):
    for name in names:
        tabs[name] = call("browser.open", {"url": f"http://{name}.test/", "newTab": True})["tab"]["id"]
        if not until(30, lambda: f"drawn-{name}" in heard): sys.exit(f"the page was never drawn: {heard}")
    time.sleep(1)
def chat():
    """A chat in a folder with a file, on screen."""
    work = f"{sys.argv[1]}/home/tides"; os.makedirs(work, exist_ok=True)
    open(f"{work}/gauge.md", "w").write("low water\n")
    call("threads.start", {"provider": "mock", "cwd": work, "title": "Read the gauge", "text": "/say low water at six"}); code(); press("Read the gauge"); time.sleep(1)
    return work
