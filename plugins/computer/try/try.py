#!/usr/bin/env python3
"""try.py <Intra Try.app> [<intra>]: computer use, tried on the real Mac, on one app of our own and on no other.

It goes the way a chat's agent goes: `intra mcp`, for a chat the person opens for it, through the hub, its questions and its
limits. It reads no token and answers no question; the person does, in Intra. What a tool says is not believed: Intra Try
writes down what reached it, and that is what is checked. A call may name the window Intra Try told of and nothing else, so
this can only do less than an agent may. Exits 1 when something was not as it should be.

The person reads one line at a time: what to do now. It waits, and goes on by itself once it sees that done. What it checked
is in the folder it names at the end; only what failed is shown.

To be run by the person's word, with them at the Mac: it opens a window and macOS may ask."""
import base64, json, os, plistlib, queue, struct, subprocess, sys, tempfile, threading, time

INTRA = "/Applications/Intra.app/Contents/Resources/intra/intra"
SECRET = "made-up-secret-4711"
bad, checks = 0, None

def say(ok, what, got=""):
    global bad
    bad += not ok
    line = ("ok   " if ok else "FAIL ") + what + ("" if ok or got == "" else f"\n     {str(got)[:600]}")
    print(line, file=checks, flush=True)
    if not ok: print(line, flush=True)
    return ok
def person(what): print(f">>>  {what}", flush=True)
def until(cap, f):
    end = time.monotonic() + cap
    while True:
        got = f()
        if got or time.monotonic() > end: return got
        time.sleep(0.2)

class Hub:
    """One `intra mcp`, as a client starts it."""
    def __init__(self, intra, chat=""):
        env = {k: v for k, v in os.environ.items() if not k.startswith("INTRA_")}
        if chat: env["INTRA_MCP_THREAD"] = chat
        self.to = subprocess.Popen([intra, "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env, text=True)
        self.lines, self.last, self.told = queue.Queue(), 0, False
        threading.Thread(target=self.read, daemon=True).start()
        self.ask("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "Intra Try", "version": "1"}})
        self.send({"method": "notifications/initialized"})
    def read(self):
        for line in self.to.stdout: self.lines.put(line)
        self.lines.put("")
    def send(self, message):
        self.to.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n"); self.to.stdin.flush()
    def ask(self, method, params, cap=330, slow=""):
        """`slow` is what the person is told when no answer came for a while: then a question waits for them."""
        self.last += 1; end = time.monotonic() + cap
        self.send({"id": self.last, "method": method, "params": params})
        while True:
            try: line = self.lines.get(timeout=6 if slow else max(0.1, end - time.monotonic()))
            except queue.Empty:
                if not slow: sys.exit(f"{method}: no answer in {cap} s")
                person(slow); slow = ""
                continue
            if not line: sys.exit("intra mcp ended")
            said = json.loads(line)
            if said.get("id") == self.last: return said
    def tool(self, name, given, slow=""):
        """What it says, its picture, and whether it refused. While Intra asks whether this program may, it asks again."""
        for _ in range(100):
            said = self.ask("tools/call", {"name": name, "arguments": given}, slow=slow)
            if "error" in said: text, picture, refused = said["error"]["message"], None, True
            else:
                parts = said["result"].get("content", [])
                text = "".join(p.get("text", "") for p in parts)
                picture = next((p["data"] for p in parts if p.get("type") == "image"), None)
                refused = bool(said["result"].get("isError"))
            if "asking the person whether this program may" not in text: return text, picture, refused
            if not self.told: person("In Intra: it asks whether this program may use it. Press Allow.")
            self.told = True
            time.sleep(2)
        sys.exit("nobody answered whether this program may use Intra")
    def end(self):
        self.to.stdin.close()
        try: self.to.wait(5)
        except subprocess.TimeoutExpired: self.to.kill()

def threads(hub):
    text, _, refused = hub.tool("threads_list", {})
    if refused: sys.exit(f"the chats are not told: {text}")
    return [t["id"] for t in json.loads(text)["threads"]]

def allowed(hub):
    """Waits until computer use is on and macOS lets it act. It names no window on purpose: a name that fits none would be
    taken for the nearest one, and that could be the person's."""
    told, end = "", time.monotonic() + 600
    while time.monotonic() < end:
        text, _, _ = hub.tool("computer_view", {})
        if "Say which window" in text: return
        step = ("In Intra's Settings, under General: turn on \"Let agents use other apps\"." if "Computer use is off" in text else
            "Just below, at Accessibility: press Open System Settings, and turn on Intra Computer Use there." if "use other apps yet" in text else "")
        if step and step != told: person(step); told = step
        time.sleep(2)
    sys.exit(f"computer use did not come on: {text}")

def size_of(picture):
    """Width and height of a PNG or JPEG."""
    raw = base64.b64decode(picture)
    if raw[:8] == b"\x89PNG\r\n\x1a\n": return struct.unpack(">II", raw[16:24])
    at = 2
    while at + 9 < len(raw):
        kind, length = raw[at + 1], struct.unpack(">H", raw[at + 2:at + 4])[0]
        if 0xC0 <= kind <= 0xCF and kind not in (0xC4, 0xC8, 0xCC): return struct.unpack(">HH", raw[at + 5:at + 9])[::-1]
        at += 2 + length
    return 0, 0

def main():
    global checks
    if len(sys.argv) not in (2, 3): sys.exit(__doc__.splitlines()[0])
    app, intra = os.path.realpath(sys.argv[1]), (sys.argv[2:] or [INTRA])[0]
    with open(f"{app}/Contents/Info.plist", "rb") as file:
        if plistlib.load(file)["CFBundleIdentifier"] != "test.intra.try": sys.exit(f"{app} is not Intra Try")
    # macOS asks about a program with the mark of a download: that question is not to come.
    if "com.apple.quarantine" in subprocess.run(["/usr/bin/xattr", "-r", app], capture_output=True, text=True).stdout: sys.exit(f"{app} carries the mark of a download: build it again from a plain terminal")
    if not os.access(intra, os.X_OK): sys.exit(f"{intra} is not there")
    folder = tempfile.mkdtemp(prefix="intra-try-"); log = f"{folder}/log"
    checks = open(f"{folder}/checks", "w")

    # The chat it speaks for: one the person opens now, so that no chat of theirs is used.
    first = Hub(intra)
    before = set(threads(first))
    person("In Intra: open a new chat and send \"hello\".")
    new = until(300, lambda: [t for t in threads(first) if t not in before] or time.sleep(2))
    first.end()
    if not new: sys.exit("no new chat came")
    hub = Hub(intra, new[0])
    allowed(hub)

    subprocess.run(["open", "-g", "-n", app, "--args", log], check=True)
    def told(what=None, since=0):
        try: lines = [json.loads(l) for l in open(log).read().split("\n")[:-1]]
        except FileNotFoundError: return []
        return [l for l in lines[since:] if what in (None, l["what"])]
    ready = until(20, lambda: told("ready"))
    if not ready: sys.exit("Intra Try did not open")
    window = "w" + ready[0]["value"]
    def use(tool, slow="", **given): return hub.tool("computer_" + tool, {"window": window, **given}, slow)
    def act(*steps): return use("act", steps=list(steps))
    def came(what, where, value=None, since=0): return until(5, lambda: [l for l in told(what, since) if l["where"] == where and value in (None, l["value"])])

    try:
        person("Back in that chat: Intra asks about Intra Try. Press Decline.")
        text, _, refused = act({"do": "click", "name": "Count"})
        say(refused and not told("press"), "a no leaves the app alone", text)
        person("It asks once more: press the three dots, then Allow in this chat.")
        text, _, refused = use("view")
        if not say(not refused and "Count" in text, "what is in the window is read", text): return
        say(SECRET not in text, "the password in it is not")
        text, _, refused = act({"do": "click", "name": "Count"})
        say(came("press", "Count", "1") and len(told("press")) == 1, "a button is pressed, once", text)
        text, _, _ = act({"do": "type", "name": "Words", "text": "Good tide"})
        say(came("text", "Words", "Good tide"), "words are typed", text)
        text, _, _ = act({"do": "menu", "path": "Things > Mark"})
        say(came("menu", "Mark"), "a menu is used", text)
        text, _, _ = act({"do": "scroll", "name": "Rows", "direction": "down", "amount": 1})
        say(came("scroll", "Rows"), "a list is scrolled", text)
        text, picture, refused = use("look")
        if "take pictures" in text:
            person("In Intra's Settings, under General, at Screen recording: press Open System Settings, and turn on Intra Computer Use there.")
            # macOS may start the program again for this, and then it knows of no yes.
            def pictured():
                got = use("look", "Back in that chat: Intra asks about Intra Try again. Press the three dots, then Allow in this chat.")
                return got if got[1] else time.sleep(2)
            text, picture, refused = until(300, pictured) or (text, None, True)
        width, height = size_of(picture) if picture else (0, 0)
        if say(width > 0, "the window is pictured", text):
            with open(f"{folder}/window.png", "wb") as file: file.write(base64.b64decode(picture))
            # Where Ground is in it: the window is 520 wide, and its content 420 high under the title.
            k = width / 520
            at = lambda x, y: [round(x * k), round(height - (420 - y) * k)]
            text, _, _ = act({"do": "drag", "at": at(370, 230), "to": {"at": at(470, 360)}})
            say(came("down", "Ground") and came("up", "Ground") and told("drag"), "something is dragged", text)
        say(not [l for l in told("front") if l["value"] == "yes"], "all of it behind what the person does: it never came to the front", told("front"))
        person("Intra asks about a script: press Allow, and allow it too if macOS asks about Intra Try.")
        text, _, refused = hub.tool("computer_script", {"code": 'tell application id "test.intra.try" to get name'})
        say(not refused and "Intra Try" in text, "a script is asked about, and runs", text)
        person("Last: press Stop in the sign Intra put in the menu bar, at the top of the screen.")
        since = len(told())
        def stopped():
            text, _, refused = use("view")
            return text if refused else time.sleep(1)
        text = until(120, stopped)
        say(bool(text), "Stop ends it", text)
        act({"do": "click", "name": "Count"})
        say(not told("press", since), "and nothing reaches the app after it")
    finally:
        hub.end()
        # Only the copy started here, by the log it was given.
        subprocess.run(["pkill", "-f", f"intra-try {log}"], check=False)
        print(("Done: all as it should be." if not bad and sys.exc_info()[0] is None else f"Done: {bad} not as it should be.") + f" Kept in {folder}", flush=True)

main()
sys.exit(1 if bad else 0)
