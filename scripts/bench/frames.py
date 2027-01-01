#!/usr/bin/env python3
"""What a frame of the app costs, in milliseconds of its main thread: median, p95 and worst, in a chat of 50 items, in a
lead of 12,000, and in a lead of 5,000 with 200 threads and 60 tasks under it.
Off screen, with made-up chats and a stand-in agent: no window, no account, no token.

  scripts/bench/frames.py [--as-is] [--chats 50,12000,wide] [--sample FOLDER] [ROW ...]     switch scroll type move sidebar home stream start; all of them when none is named

It starts `./dev qa up --ships` with the window's names kept (INTRA_NAMES=1), makes the two chats once (they stay until `./dev qa down`), and
adds one line of JSON for each number to ~/Development/intra/ops/perf/frames.jsonl, with how busy the Mac's processor was beside it. A number is the processor
time the main thread took between one drawn frame and the next (drive.m, `beats`), so a busy Mac moves it little: under 8.3 it holds 120 Hz.
`clock` is how long the window's own step took on the clock. --as-is measures the app that runs, without
a look at whether the code changed since. --sample writes a `sample` of each row's frames there."""
import json
import os
import random
import statistics
import subprocess
import sys
import time

os.environ["INTRA_NAMES"] = "1"
HERE = os.path.dirname(os.path.realpath(__file__))
sys.path.insert(0, HERE)
import bench  # noqa: E402
from bench import app, hub, rests, show, start, threads  # noqa: E402

WORK = os.path.join(app.all, "..", "work", "frames")
SESSIONS, ARENA = os.path.join(WORK, "sessions"), os.path.join(WORK, "arena")
OUT = os.path.expanduser("~/Development/intra/ops/perf/frames.jsonl")
LONG, PARTS = 12000, 60
FRAMES = 240
SAMPLES = None

WORDS = ("the window keeps its rows by a key and lays out what is near so a list of any length costs the same when it moves "
         "we read the store once and tell what changed after it then the screen folds that in and draws the part again").split()


def prose(rng, n):
    out = [rng.choice(WORDS) for _ in range(n)]
    for i in range(6, n, 17):
        out[i] = f"**{out[i]}**"
    for i in range(11, n, 23):
        out[i] = f"`{out[i]}_{i}`"
    return " ".join(out).capitalize() + "."


def reply(rng, at):
    """What a lead says between its steps: mostly short, now and then long with a list, a table, code or a picture."""
    kind = at % 9
    if kind == 3:
        rows = "\n".join(f"| {rng.choice(WORDS)} {n} | {rng.randint(1, 900)} ms | {prose(rng, 5)} |" for n in range(8))
        return f"## What it costs\n\n{prose(rng, 40)}\n\n| Step | Before | Why |\n| --- | --- | --- |\n{rows}\n\n{prose(rng, 30)}"
    if kind == 5:
        code = "\n".join(f"    let row_{n} = list.at({n}) // {rng.choice(WORDS)}" for n in range(14))
        return f"{prose(rng, 60)}\n\n```rust\nfn draw(list: List) {{\n{code}\n}}\n```\n\n" + "\n".join(f"- {prose(rng, 14)}" for _ in range(6))
    if kind == 7:
        return f"{prose(rng, 20)}\n\n![The screen]({ARENA}/shot.png)\n\n{prose(rng, 90)}\n\n{prose(rng, 70)}"
    return prose(rng, 14 + kind * 6)


def session(name, items, seed):
    """A file agent.py plays: one turn is words and up to three steps, so `items` rows in all."""
    rng, made, turns = random.Random(seed), 0, []
    while made < items:
        blocks = [{"type": "text", "text": reply(rng, len(turns) + seed)}]
        for n in range(min(3, items - made - 1)):
            tool = ({"name": "Bash", "input": {"command": f"scripts/check.sh {rng.choice(WORDS)} --part {n}", "description": prose(rng, 5)}} if n else
                    {"name": "Read", "input": {"file_path": f"{ARENA}/notes-{rng.randint(1, 9)}.md"}})
            blocks.append({"type": "tool_use", "id": f"toolu_{seed}_{made}_{n}", **tool})
        made += len(blocks)
        turns.append({"blocks": blocks, "stop_reason": "tool_use" if len(blocks) > 1 else "end_turn"})
    turns[-1]["blocks"] = turns[-1]["blocks"][:1]
    turns[-1]["stop_reason"] = "end_turn"
    write(name, {"pacing": "none"}, turns)


def write(name, head, turns):
    with open(f"{SESSIONS}/{name}.jsonl", "w") as file:
        file.write("\n".join(json.dumps(one) for one in (head, *turns)) + "\n")


def made():
    os.makedirs(SESSIONS, exist_ok=True)
    os.makedirs(ARENA, exist_ok=True)
    for n in range(1, 10):
        with open(f"{ARENA}/notes-{n}.md", "w") as file:
            file.write("\n".join(prose(random.Random(n * 100 + i), 12) for i in range(40)))
    shot = f"{ARENA}/shot.png"
    if not os.path.exists(shot):
        subprocess.run(["/usr/bin/sips", "-s", "format", "png", "-Z", "1200", f"{bench.REPO}/ui/assets/{picture()}", "--out", shot], stdout=subprocess.DEVNULL, check=True)
    session("short", 50, 1)
    for n in range(PARTS):
        session(f"part-{n}", LONG // PARTS, n + 2)
    write("stream", {"pacing": "paced"}, [{"blocks": [{"type": "text", "text": "\n\n".join(reply(random.Random(n), n) for n in range(60))}], "stop_reason": "end_turn"}])


def picture():
    found = [os.path.relpath(os.path.join(at, f), f"{bench.REPO}/ui/assets") for at, _, files in os.walk(f"{bench.REPO}/ui/assets") for f in files if f.endswith((".png", ".jpg", ".jpeg", ".webp"))]
    return max(found, key=lambda f: os.path.getsize(f"{bench.REPO}/ui/assets/{f}"))


def lead(have, name, parts):
    """A chat of this many parts of 200 items, made once."""
    if name in have:
        return
    began = time.time()
    have[name] = begin("replay:part-0", name)
    for n in range(1, parts):
        rests([have[name]], 120)
        hub("threads.send", "--threadId", have[name], "--text", f"replay:part-{n}")
    rests([have[name]], 120)
    print(f"{name}, of {parts * LONG // PARTS} items, was made in {time.time() - began:.0f} s", flush=True)


def begin(text, title):
    return hub("threads.start", "--provider", "claude-code", "--cwd", ARENA, "--text", text, "--title", title)["thread"]["id"]


def short():
    have = {t["title"]: i for i, t in threads().items()}
    return have.get("Short chat") or begin("replay:short", "Short chat")


def long():
    have = {t["title"]: i for i, t in threads().items()}
    for n in range(20):
        if f"Thread {n}" not in have:
            have[f"Thread {n}"] = begin("replay:short" if n < 3 else "hello", f"Thread {n}")
    if "Long lead" not in have:
        lead(have, "Long lead", PARTS)
        for n in range(20):
            hub("threads.lead", "--threadId", have[f"Thread {n}"], "--leadId", have["Long lead"])
    rests(list(have.values()), 120)
    return have["Long lead"]


def wide():
    """A lead of 5,000 items over 200 threads and 60 tasks, most of them at work, each task with threads of its own: what is asked anywhere
    under it is looked for at every frame of its box."""
    have = {t["title"]: i for i, t in threads().items()}
    lead(have, "Wide lead", 25)
    top = have["Wide lead"]
    under = [have.get(f"Under {n}") or begin("hello", f"Under {n}") for n in range(200)]
    if "Under 199" in have:
        return top
    rests(under, 120)
    hub("lead", "--thread", top, "--on", of="tasks")
    for one in under:
        hub("threads.lead", "--threadId", one, "--leadId", top)
    for n in range(60):
        made = hub("add", "--title", f"Task {n}", "--lead", top, "--thread", under[n * 3], of="tasks")["task"]["id"]
        for more in (1, 2):
            hub("change", "--task", made, "--thread", under[n * 3 + more], of="tasks")
        if n % 4:
            hub("change", "--task", made, "--state", "working", of="tasks")
    return top


def beats(row, chat, kind, x=0, y=0, by=0, frames=FRAMES):
    watch = None
    if SAMPLES:
        pid = bench.qa_app.read(os.path.join(app.run, "pid")).strip()
        watch = subprocess.Popen(["/usr/bin/sample", pid, "2", "1", "-mayDie", "-file", f"{SAMPLES}/{row}-{chat}.txt"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        time.sleep(0.6)
    costs, steps = app.ask(f"beats {frames} {kind} {x:.0f} {y:.0f} {by:.0f}", 60).split("|")
    if watch:
        watch.wait()
    tell(row, chat, [float(c) / 1000 for c in costs.split()], [float(c) / 1000 for c in steps.split()], frames)


def busy():
    """How much of all the Mac's cores is in use, in %: noted beside a number, never waited for."""
    said = subprocess.run(["ps", "-A", "-o", "%cpu="], capture_output=True, text=True).stdout.split()
    return round(sum(float(one) for one in said) / os.cpu_count())


def tell(row, chat, costs, steps, frames):
    if not costs:
        print(f"{row:8} {chat:6} drew nothing", flush=True)
        return
    line = {"at": time.strftime("%FT%T"), "sha": bench.SHA, "row": row, "chat": chat, "median": round(statistics.median(costs), 2), "p95": round(bench.p95(costs), 2),
            "worst": round(max(costs), 2), "clock_p95": round(bench.p95(steps), 2), "drawn": len(costs), "of": frames, "over": sum(c > 8.33 for c in costs), "mac": busy()}
    print(f"{row:8} {chat:6} median {line['median']:6.2f}  p95 {line['p95']:6.2f}  worst {line['worst']:7.2f}  clock p95 {line['clock_p95']:7.2f}  over 8.3: {line['over']:3} of {line['drawn']:3}  Mac {line['mac']}%", flush=True)
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, "a") as file:
        file.write(json.dumps(line) + "\n")


# ---- the rows ----

def scroll(chat, name):
    beats("scroll", name, "wheel", 800, 400, 40)


def typed(chat, name):
    x, y, _, _ = bench.composer()
    app.ask(f"hclick {x + 60} {y + 14}")
    beats("type", name, "type")
    app.ask("key cmd a")
    app.ask("key - \x7f 51")


def stream(chat, name):
    hub("threads.send", "--threadId", chat, "--text", "replay:stream")
    time.sleep(2)
    beats("stream", name, "none", frames=480)
    hub("threads.stop", "--threadId", chat)
    rests([chat])


def move(chat, name):
    beats("move", name, "move", 500, 200, 500)


def sidebar(chat, name):
    beats("sidebar", name, "move", 20, 150, 180)


def home(chat, name):
    """The side panel's Home, with the pointer going over it."""
    def panel():
        return next((p["at"] for p in bench.seen()["screen"].get("parts", []) if p.get("part") == "right panel"), None)
    if not panel():
        app.ask("key cmd d")
        app.ask("rest 120 300 3000")
    at = panel()
    if not at:
        raise SystemExit("the side panel did not open")
    x, y, w, _ = at
    beats("home", name, "move", x + 20, y + 120, w - 40)
    beats("home-roll", name, "wheel", x + w / 2, y + 300, 40)
    app.ask("key cmd d")
    app.ask("rest 120 300 3000")


def opened(first):
    """The app starts again on a store with several long leads, three of them at work: how long until it draws, until it types, and what its first
    seconds cost."""
    have = {t["title"]: i for i, t in threads().items()}
    for name, parts in (("Lead two", 13), ("Lead three", 25), ("Lead four", 40)):
        lead(have, name, parts)
    at_work = [first, have["Lead two"], have["Lead three"]]
    for one in at_work:
        hub("threads.send", "--threadId", one, "--text", "replay:stream")
    bench.show(first)
    time.sleep(2)
    before = bench.qa_app.read(os.path.join(app.run, "pid"))
    app.restart()
    while bench.qa_app.read(os.path.join(app.run, "pid")) in (before, ""):
        time.sleep(0.002)
    began, drawn, typed_at = time.time(), None, None
    while typed_at is None:
        if time.time() - began > 90:
            raise SystemExit("the app never took a letter")
        try:
            at = app.ask("see", 5)
            if drawn is None and '"part":"sidebar"' in at:
                drawn = time.time() - began
                app.ask("offscreen")
                app.ask("key-window")
            if drawn is not None and "composer-input" in at:
                x, y, _, _ = bench.composer()
                app.ask(f"hclick {x + 60} {y + 14}")
                app.ask("type qz")
                if "qz" in app.ask("see"):
                    typed_at = time.time() - began
        except bench.qa_app.Refused:
            pass
        time.sleep(0.01)
    app.ready(json.loads(bench.qa_app.read(app.at("applied.json"))))
    beats("start", "stores", "none", frames=2400)
    parts = {}
    for name, mb, cpu in bench.usage().values():
        was = parts.get(name, (0, 0))
        parts[name] = (round(was[0] + mb), round(was[1] + cpu, 1))
    line = {"at": time.strftime("%FT%T"), "sha": bench.SHA, "row": "start", "first_frame_s": round(drawn, 2), "types_s": round(typed_at, 2), "parts": parts, "mac": busy()}
    print(f"start: first frame {drawn:.2f} s, types {typed_at:.2f} s; MB and s of processor after {time.time() - began:.0f} s: {parts}", flush=True)
    with open(OUT, "a") as file:
        file.write(json.dumps(line) + "\n")
    for one in at_work:
        hub("threads.stop", "--threadId", one)


def main():
    global SAMPLES
    words = sys.argv[1:]
    if "--sample" in words:
        at = words.index("--sample")
        SAMPLES = os.path.abspath(words[at + 1])
        os.makedirs(SAMPLES, exist_ok=True)
        del words[at:at + 2]
    named = ["50", str(LONG), "wide"]
    if "--chats" in words:
        at = words.index("--chats")
        named = words[at + 1].split(",")
        del words[at:at + 2]
    if "--as-is" in words:
        words.remove("--as-is")
    else:
        app.up(ships=True)
    made()
    with open(app.at("chat"), "w") as file:
        file.write(f"export BENCH_SESSIONS={SESSIONS} BENCH_LOG={WORK}/agent.log\nexec /usr/bin/python3 -I {HERE}/agent.py \"$@\"\n")
    makes = {"50": short, str(LONG): long, "wide": wide}
    made_ones = {name: make() for name, make in makes.items() if name in named}
    rows = {"scroll": scroll, "type": typed, "move": move, "sidebar": sidebar, "home": home, "stream": stream}
    for name, chat in made_ones.items():
        for row in words or ("switch", *rows):
            if row == "switch":
                show(next(one for one in made_ones.values() if one != chat))
                x, y = bench.middle(f"thread-{chat}").split()
                app.ask(f"move {x} {y}")
                time.sleep(0.5)
                beats("switch", name, "click", float(x), float(y), frames=120)
            elif row in rows:
                show(chat)
                rows[row](chat, name)
    if "start" in words or not words:
        opened(made_ones.get(str(LONG)) or long())


if __name__ == "__main__":
    main()
