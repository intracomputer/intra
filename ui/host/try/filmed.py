"""What the walks of films have at hand (films.py, large.py, left.py): a film with a silent sound, chats, and what the app plays now, as the
driver tells it (`sound`): it keeps every player muted and counts what the app asked for. It needs ffmpeg."""
import os, re, subprocess, sys, time
import app
from app import ask, at, call, els, pixels, press, ready, say, until

work = f"{app.run}/home/tides"; os.makedirs(work, exist_ok=True)
def film(name, *made):
    subprocess.run(["ffmpeg", "-loglevel", "error", "-y", *made, "-pix_fmt", "yuv420p", "-c:v", "h264_videotoolbox", "-b:v", "2M", "-c:a", "aac", "-movflags", "+faststart", f"{work}/{name}"], check=True)
silent = ("-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo")
film("tide.mp4", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=12", *silent, "-shortest")
ready()
def chat(title, text, **more): return call("threads.start", {"provider": "mock", "cwd": work, "title": title, "text": text, **more})["thread"]["id"]

def named(name): return any(e["name"] == name for e in els())
def sees(words): return any(words in (e["text"] or "") or words in (e["name"] or "") for e in els())
def sound(): return ask("sound")[3:]
def heard(want, what): got = until(5, lambda: sound() == want and want) or sound(); say(got == want, f"{what}: {got}")
def clock():
    """Where the first film says it is, in seconds, and how long it is; -1 while it says nothing."""
    said = next((w for e in els() for w in (e["text"], e["name"]) if re.fullmatch(r"[\d:]+ / [\d:]+", w or "")), None)
    if not said: return -1, -1
    secs = lambda t: sum(int(n) * 60 ** i for i, n in enumerate(reversed(t.split(":"))))
    now, whole = said.split(" / "); return secs(now), secs(whole)
def expect(cap, f, what): say(bool(until(cap, f)), what)
def ends_with(key): return next((e["at"] for e in els() if e["key"].endswith(key)), None)
def spot(key, along=0.5): x, y, w, h = until(8, lambda: ends_with(key)) or sys.exit(f"no {key}: {[e['key'] for e in els()]}"); return x + w * along, y + h / 2
def tap(key, along=0.5): x, y = spot(key, along); ask(f"move {x} {y}"); ask(f"press {x} {y}"); time.sleep(0.3)
def go(title, wait=0.8): press(title); time.sleep(wait)
def dots(name, place):
    ask(f"shot {app.out}/{name}.png"); time.sleep(0.15); ask(f"shot {app.out}/{name}.png")
    (w, raw), (x, y, wide, tall) = pixels(name), map(int, place)
    return [raw[(py * w + px) * 3:][:3] for py in range(y, y + tall, 3) for px in range(x, x + wide, 3)]
def apart(a, b): return sum(p != q for p, q in zip(a, b))
def key(chord, rest=0.5):
    took = ask(f"key {chord}")
    if not took.startswith("ok"): sys.exit(f"key {chord}: {took}")
    time.sleep(rest)

# ---- a film of a chat at full size (large.py, left.py) ----
def plays(loud): return f"1 playing, {int(loud)} with sound, 0 heard"
QUIET = "0 playing, 0 with sound, 0 heard"
word = lambda loud: "on" if loud else "off"
def last(end): return [e for e in els() if e["key"].endswith(end)][-1]
def tap_last(end, along=0.5): x, y, w, h = last(end)["at"]; ask(f"move {x + w * along} {y + h / 2}"); ask(f"press {x + w * along} {y + h / 2}"); time.sleep(0.3)
def start(loud=True):
    """The film plays in the chat, near its start, with its sound on or off."""
    if named("Pause The tide"): press("Pause The tide")
    tap("-seek", 0.02)
    if not named("Mute The tide" if loud else "Unmute The tide"): tap("-sound")
    press("Play The tide"); time.sleep(1.2)
def opens(): press("Open The tide"); expect(8, lambda: named("Close preview"), "it opens large")
def shuts(how="Escape"):
    if how == "Escape": key("- esc", 0.1)
    elif how == "its X": press("Close preview")
    else: ask("move 700 890"); ask("press 700 890")
    expect(4, lambda: not named("Close preview"), f"{how} closes it")
def bare(secs):
    """What the screen said within `secs` that a film says before it is there: no length."""
    end, got = time.time() + secs, set()
    while time.time() < end: got |= {w for e in els() for w in (e["text"], e["name"]) if (w or "").endswith(" / 0:00")}
    return got
def tide(): chat("Film the tide", f"/say The tide, filmed this morning:\n\n![The tide]({work}/tide.mp4)\n\nHigh water at six. [The same film]({work}/tide.mp4)")
def dark(): call("theme.set", {"theme": None, "mode": "dark"}); key("ctrl 2")
