#!/usr/bin/env python3
"""hub-run.py <name> <test program> <folder for what they say> <at once> <test>...: the hub's tests, each a process of its own under
the limits of scripts/lib/limit.py, so that one that is stuck costs its own limit and takes no other with it. Run by hub-tests.sh.

A red one says its name, its own time, and when a limit ended it the lines of the test it stood at. Then the counts, the five
slowest, and those over the SLOW of limit.py; of a run with a red one also the file that keeps all they said."""
import os
import re
import signal
import subprocess
import sys
import tempfile
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "lib"))
import limit

name, program, folder, slots, *tests = sys.argv[1:]
STAND_IN = "/plugins/agents/test/"
began, watch, running, over = time.monotonic(), limit.Watch(), [], []


def stands(text):
    """Where the lines of a test stand, its own first, from what Go says of each goroutine as it is asked to quit."""
    found = []
    for part in sorted((part for part in re.split(r"\n\n(?=goroutine )", text)[1:] if "testing.(*M).Run" not in part), key=lambda part: "testing.tRunner" not in part):
        state = re.search(r"goroutine \d+.*?\[(.*?)\]", part)
        if calls := re.findall(r"^(\S+)\(.*\)\n\t(\S+_test\.go:\d+)", part, re.M):
            found.append(f"{state[1]}, in " + ", from ".join(f"{call.split('.')[-1]} ({os.path.basename(at)})" for call, at in calls))
    return "\n    and at: ".join(found[:5]) or "no line of the test"


def commands(pids):
    said = subprocess.run(["/bin/ps", "-wwo", "command=", "-p", ",".join(map(str, pids))], capture_output=True, text=True).stdout if pids else ""
    return [one.strip() for one in said.splitlines()]


def stand_ins(one):
    """Those of a provider that a test left. They get a moment to go by themselves; one that does not is a fault."""
    return [] if one.why else [command for command in commands(one.left()) if STAND_IN in command]


def end(one, test):
    with open(one.said, errors="replace") as file:
        text = file.read()
    stayed = stand_ins(one)
    if not one.why:
        one.kill()
    kind = "FAIL" if one.why or one.rc or stayed else "SKIP" if f"--- SKIP: {test} " in text else "PASS"
    if kind == "PASS" and f"--- PASS: {test} " not in text:
        kind = "FAIL"
    over.append((one.own, test, kind, text))
    if kind != "FAIL":
        return
    print(f"--- FAIL: {test} ({one.own:.0f} s of its own, {one.wall:.0f} s in all)" + (f": {one.why}" if one.why else ""))
    if one.why:
        text, _, goroutines = text.partition("SIGQUIT: quit\n")
        print(f"    it stood at: {stands(goroutines)}")
    for command in stayed:
        print(f"    a stand-in of a provider outlived it: {command}")
    print("\n".join(line for line in text.splitlines() if not re.match(r"=== |--- PASS|PASS|--- FAIL: " + test + " ", line)), flush=True)


def stop(sig, _):
    for one, _ in running:
        one.kill()
    sys.exit(128 + sig)


for sig in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
    signal.signal(sig, stop)
waiting = tests[::-1]
while waiting or running:
    while waiting and len(running) < int(slots):
        test = waiting.pop()
        running.append((limit.Test(watch, [program, "-test.v", "-test.timeout=0", f"-test.run=^{test}$"], limit.HUB, f"{folder}/{test}.txt", signal.SIGQUIT), test))
    time.sleep(limit.TICK)
    watch.look()
    for one, test in [pair for pair in running if pair[0].rc is not None]:
        if not stand_ins(one) or time.monotonic() - one.at > 10:
            running.remove((one, test))
            end(one, test)

count = {kind: sum(one[2] == kind for one in over) for kind in ("PASS", "SKIP", "FAIL")}
print(f"{name}: {count['PASS']} passed, {count['SKIP']} skipped, {count['FAIL']} failed, of {len(tests)} ({time.monotonic() - began:.0f}s)")
for _, test, kind, text in sorted(over, key=lambda one: one[1]):
    if kind == "SKIP":
        print(f"  {test}")
    # What only this run could not prove: ./dev check says it, and doesn't keep the pass.
    for why in re.findall(r"^\s*\S+_test\.go:\d+: not proven here: (.*)", text, re.M):
        print(f"not proven here: {test}: {why}")
over.sort(reverse=True)
if times := os.environ.get("INTRA_TESTS_TIMES"):
    with open(times, "a") as file:
        file.write("".join(f"{own * 1000:.0f}\t{name} {test}\n" for own, test, *_ in over))
if len(over) > 5:
    print("slowest: " + ", ".join(f"{test} {own:.1f}s" for own, test, *_ in over[:5]))
if flaws := [f"{test} {own:.0f}s" for own, test, *_ in over if own > limit.SLOW]:
    print(f"over {limit.SLOW} s of its own, a flaw: " + ", ".join(flaws))
if count["FAIL"]:
    # All that every test said, the red ones first: a failure that does not come back can be read later (#2872).
    keep = "/Volumes/IntraWork/runs/keep" if os.path.isdir("/Volumes/IntraWork/runs/keep") else tempfile.gettempdir()
    path = os.path.join(keep, f"hub-tests-{time.strftime('%Y%m%d-%H%M%S')}-{os.getpid()}.txt")
    with open(path, "w") as file:
        for own, test, kind, text in sorted(over, key=lambda one: (one[2] != "FAIL", one[1])):
            file.write(f"===== {kind} {test} ({own:.1f} s of its own)\n{text}\n")
    print(f"all that the tests said: {path}")
sys.exit(bool(count["FAIL"]))
