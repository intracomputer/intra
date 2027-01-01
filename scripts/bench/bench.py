#!/usr/bin/env python3 -I
"""ADEMark's app tests (https://ademark.dev, TESTS.md) on this checkout's own app, off screen: no window, no account, no token.

  scripts/bench/bench.py <folder of ademark's repository> [A2 A3 A4 A5 A6 A7 A8 A10 A11 ...]     all of them when none is named

It starts `./dev qa up --ships`, puts agent.py in Claude's place, and writes one line of JSON for each number to
~/Development/intra/ops/perf/ademark.jsonl. What differs from the official run, which needs a Mac user of its own (GUIDE.md):
- the agent is a stand-in, so agents' memory and start are not in the numbers (`app` in ADEMark's rows is what compares);
- the window is drawn by software (--disable-gpu) off every display, and read back one frame at a time, so times are a little long."""
import ctypes
import json
import os
import re
import statistics
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.realpath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
sys.path.insert(0, os.path.join(REPO, "scripts"))
import qa_app  # noqa: E402

app = qa_app.App()
WORK = os.path.join(app.all, "..", "work", "ademark")
ARENA, LOG = os.path.join(WORK, "arena"), os.path.join(WORK, "agent.log")
OUT = os.path.expanduser("~/Development/intra/ops/perf/ademark.jsonl")
SHA = subprocess.run(["git", "-C", REPO, "describe", "--always", "--dirty"], capture_output=True, text=True).stdout.strip()


# ---- the app ----

def hub(*words, of="providers"):
    env = {k: v for k, v in os.environ.items() if not k.startswith("INTRA_")}
    for _ in range(50):
        done = subprocess.run([f"{app.root}/plugins/current/intra", of, *words], env={**env, "INTRA_ROOT": app.root}, capture_output=True, text=True)
        if "no program serves it" not in done.stderr and "is not open" not in done.stderr:
            break
        time.sleep(0.2)  # the program, or the app, just started again
    if done.returncode:
        raise SystemExit(f"{of} {words[0]}: {done.stderr}")
    return json.loads(done.stdout or "{}")


def start(text, title):
    return hub("threads.start", "--provider", "claude-code", "--cwd", ARENA, "--text", text, "--title", title)["thread"]["id"]


def threads():
    return {t["id"]: t for t in hub("threads.list")["threads"]}


def rests(ids, secs=120):
    until = time.time() + secs
    while any(threads()[i]["status"] != "idle" for i in ids):
        if time.time() > until:
            raise SystemExit("a chat never rested")
        time.sleep(0.1)


def seen():
    return json.loads(app.ask("see"))


def rect(key, secs=5):
    """Where the piece of this key is, once it is on screen."""
    until = time.time() + secs
    while True:
        for one in seen()["screen"]["els"]:
            if one.get("key") == key:
                return one["at"]
        if time.time() > until:
            raise SystemExit(f"{key} is not on screen")
        time.sleep(0.02)


def middle(key):
    x, y, w, h = rect(key)
    return f"{x + w / 2:.0f} {y + h / 2:.0f}"


def clear():
    """Puts the box of a new chat away: it lies over everything."""
    while any(e.get("key") == "new-tab-kinds" for e in seen()["screen"]["els"]):
        app.ask("key - esc")
        app.ask("rest 120 300 2000")


def show(thread):
    clear()
    app.ask(f"hclick {middle(f'thread-{thread}')}")
    app.ask("rest 120 120 3000")


def composer():
    return rect("composer-input")


def ready(sessions):
    app.up(ships=True)
    with open(app.at("chat"), "w") as file:
        file.write(f"export BENCH_SESSIONS={sessions} BENCH_LOG={LOG}\nexec /usr/bin/python3 -I {HERE}/agent.py \"$@\"\n")


# ---- memory and CPU ----

class Usage(ctypes.Structure):  # struct rusage_info_v2
    _fields_ = [("uuid", ctypes.c_uint8 * 16), *[(n, ctypes.c_uint64) for n in
                ("user", "system", "idle_wakeups", "interrupt_wakeups", "pageins", "wired", "resident", "footprint", "start", "exit",
                 "child_user", "child_system", "child_idle", "child_interrupt", "child_pageins", "child_elapsed", "read", "written")]]


LIB = ctypes.CDLL("/usr/lib/libproc.dylib")
TICK = 125 / 3  # ns, on Apple silicon


def usage():
    """{pid: (name, footprint in MB, CPU in s)} of the app, its helpers, its hub and the hub's programs; never the agents or the driver's."""
    listed = subprocess.run(["ps", "-axo", "pid=,ppid=,command="], capture_output=True, text=True).stdout.splitlines()
    rows = {int(p): (int(q), c) for p, q, c in (l.split(None, 2) for l in listed)}
    top = int(qa_app.read(os.path.join(app.run, "pid")).strip())
    out = {}
    for pid, (_, command) in rows.items():
        up = pid
        while up in rows and up != top and f"--root={app.root}" not in rows[up][1]:
            up = rows[up][0]
        if up not in rows or up <= 1 or "agent.py" in command or "chat-cli" in command:
            continue
        info = Usage()
        if LIB.proc_pid_rusage(pid, 2, ctypes.byref(info)) == 0:
            kind = re.search(r"--type=([\w-]+)", command)
            name = kind[1] if kind else "app" if pid == top else os.path.basename(command.split(" --")[0].split()[0])
            out[pid] = (name, info.footprint / 1048576, (info.user + info.system) * TICK / 1e9)
    return out


def window(secs, every=1.0):
    """What the app takes over `secs`: ([MB at each look], % of a core, {name: (MB, %)})."""
    began, first, sums, own = time.time(), usage(), [], float(app.ask("cost"))
    while time.time() - began < secs:
        time.sleep(every)
        last = usage()
        sums.append(sum(mb for _, mb, _ in last.values()))
    took = time.time() - began
    # The driver watches from inside the app that no window shows: that is not the app's work.
    own = 100 * (float(app.ask("cost")) - own) / took
    parts = {}
    for pid, (name, mb, cpu) in last.items():
        old = parts.get(name, (0, 0))
        parts[name] = (round(old[0] + mb), round(old[1] + 100 * (cpu - first.get(pid, (0, 0, 0))[2]) / took, 2))
    parts["app"] = (parts["app"][0], round(parts["app"][1] - own, 2))
    return sums, sum(p for _, p in parts.values()), parts


def p95(values):
    return sorted(values)[max(0, -(-len(values) * 95 // 100) - 1)]


def tell(test, name, value, unit, **more):
    row = {"at": time.strftime("%FT%T"), "sha": SHA, "test": test, "name": name, "value": round(value, 2), "unit": unit, **more}
    print(f"{test:4} {name:34} {value:9.1f} {unit:4} {json.dumps(more) if more else ''}", flush=True)
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, "a") as file:
        file.write(json.dumps(row) + "\n")


def timed(area, still, most, command):
    first, settled, looks = app.ask(f"timed {' '.join(str(round(n)) for n in area)} {still} {most} {command}", most / 1000 + 5).split()[:3]
    return float(first), float(settled), int(looks)


# ---- the tests ----

def seeded(count=5):
    have = [i for i, t in threads().items() if t["title"].startswith("Seed ")]
    new = [start("replay:seed", f"Seed {n + 1}") for n in range(len(have), count)]
    rests(new)
    return (have + new)[:count]


def new_thread():
    clear()
    app.ask(f"hclick {middle('tasks-new')}")
    app.ask("rest 120 300 3000")


def A2():
    """Start to typing: from the app's start until the chat that was open is there again and its box shows a letter."""
    times, drawn = [], []
    for _ in range(6):
        show(seeded(1)[0])
        time.sleep(1)
        before = qa_app.read(os.path.join(app.run, "pid"))
        app.restart()
        while qa_app.read(os.path.join(app.run, "pid")) in (before, ""):
            time.sleep(0.002)
        began, first = time.time(), None
        while True:
            try:
                on = app.ask("see", 5)
                if not first and '"part":"sidebar"' in on:
                    first = (time.time() - began) * 1000
                if '"key":"composer-input"' in on:
                    app.ask("type qz")
                    if "qz" in app.ask("see"):
                        break
            except qa_app.Refused:
                pass
            time.sleep(0.005)
        times.append((time.time() - began) * 1000), drawn.append(first)
        app.ready(json.loads(qa_app.read(app.at("applied.json"))))
        app.ask("erase 2")
    tell("A2", "relaunch, first picture", statistics.median(drawn), "ms", runs=[round(t) for t in drawn])
    tell("A2", "relaunch, typing", statistics.median(times), "ms", runs=[round(t) for t in times])


def A3():
    """The new thread: from the press until its field has shown a letter and stands still."""
    old = seeded()[0]
    first, still = [], []
    for _ in range(8):
        show(old)
        app.ask(f"move {middle('tasks-new')}")
        a, b, _ = timed([260, 50, 1180, 840], 200, 5000, f"click {middle('tasks-new')}")
        first.append(a), still.append(b)
    tell("A3", "new thread, first change", statistics.median(first), "ms")
    tell("A3", "new thread, still", statistics.median(still), "ms", runs=still)


def A4():
    """Enter to the first word, without a model, a network or the agent's own start."""
    total, before = [], []
    for _ in range(8):
        new_thread()
        app.ask("type replay:hi")
        app.ask("rest 120 120 3000")
        size = os.path.getsize(LOG)
        began = time.clock_gettime_ns(time.CLOCK_UPTIME_RAW)
        app.ask("key - enter", wait=False)
        while "LEDGERMARK" not in app.ask("see"):
            time.sleep(0.002)
        total.append((time.clock_gettime_ns(time.CLOCK_UPTIME_RAW) - began) / 1e6)
        with open(LOG) as file:
            file.seek(size)
            before.append((next(e["t"] for e in map(json.loads, file) if e["what"] == "heard") - began) / 1e6)
        rests([i for i, t in threads().items() if t["status"] != "idle"])
    tell("A4", "first word", statistics.median(total), "ms", runs=[round(t) for t in total])
    tell("A4", "first word, until the agent heard", statistics.median(before), "ms", runs=[round(t) for t in before])


def A5():
    seeded()
    time.sleep(20)
    sums, cpu, parts = window(30)
    tell("A5", "memory at rest, app", statistics.median(sums), "MB", parts=parts)
    tell("A6", "CPU at rest, app", cpu, "%")
    return statistics.median(sums)


def streams():
    ids = [start(f"replay:stream-{n}", f"Stream {n}") for n in range(1, 6)]
    show(ids[0])
    time.sleep(3)
    return ids


def stop(ids):
    for i in ids:
        hub("threads.stop", "--threadId", i)
    rests(ids)


def lag(test, name, count):
    area = composer()
    app.ask(f"hclick {area[0] + 60} {area[1] + 14}")
    got = app.ask(f"typing {' '.join(str(round(n)) for n in area)} 250 {('ademarkqz' * 9)[:count]}", 60)
    times, looks = got.split(" | ")
    times = [float(t) for t in times.split()]
    good = [t for t in times if t >= 0]
    tell(test, f"{name}, p95", p95(good), "ms", p50=statistics.median(good), max=max(good), missed=len(times) - len(good), looks=int(looks))
    app.ask(f"erase {count}")


def A7():
    seeded()
    ids = streams()
    sums, cpu, parts = window(45)
    tell("A7", "memory with 5 streams, app p95", p95(sums), "MB", parts=parts)
    tell("A7", "CPU with 5 streams, app", cpu, "%")
    lag("A8", "typing with 5 streams", 60)
    stop(ids)


def A8():
    show(seeded()[0])
    lag("A8", "typing at rest", 40)


def A10():
    rest = A5()
    for i in seeded(20):
        if any(e.get("key") == f"thread-{i}" for e in seen()["screen"]["els"]):
            show(i)
    time.sleep(20)
    sums, _, parts = window(30)
    tell("A10", "each thread more, app", (statistics.median(sums) - rest) / 15, "MB", rest20=round(statistics.median(sums)), parts=parts)


def A11():
    clear()
    short = seeded()[0]
    long = next((i for i, t in threads().items() if t["title"] == "Long"), None)
    if not long:
        began = time.time()
        long = start("replay:long-2000", "Long")
        rests([long], 300)
        tell("A11", "2,000 items written", (time.time() - began) * 1000, "ms")
    first, still, back = [], [], []
    for _ in range(6):
        for to, into in ((long, still), (short, back)):
            at = middle(f"thread-{to}")
            app.ask(f"move {at}")
            a, b, _ = timed([260, 50, 1180, 740], 300, 8000, f"click {at}")
            into.append(b)
            if to == long:
                first.append(a)
                if "LONGTHREAD-END" not in app.ask("see"):
                    print("A11: the end of the long thread is not on screen")
    tell("A11", "long thread, first open", still[0], "ms", first=first[0])
    tell("A11", "long thread, still", statistics.median(still), "ms", first=statistics.median(first), runs=still)
    tell("A11", "back to a short one, still", statistics.median(back), "ms")


def main():
    if len(sys.argv) < 2:
        raise SystemExit(__doc__)
    if not os.path.isdir(os.path.join(sys.argv[1], "bench/replay/sessions")):
        raise SystemExit(f"{sys.argv[1]} is not ademark's repository")
    if not os.path.isdir(ARENA):
        subprocess.run(["cp", "-R", os.path.join(sys.argv[1], "arena"), ARENA], check=True)
        for words in (["init", "-q"], ["add", "-A"], ["-c", "user.name=a", "-c", "user.email=a@a", "commit", "-qm", "arena"]):
            subprocess.run(["git", "-C", ARENA, *words], check=True)
    ready(os.path.join(os.path.realpath(sys.argv[1]), "bench/replay/sessions"))
    for name in sys.argv[2:] or ["A3", "A4", "A8", "A11", "A7", "A10", "A2"]:
        globals()[name]()


if __name__ == "__main__":
    main()
