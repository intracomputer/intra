#!/usr/bin/env python3
"""unsent.py <run> <pid>: a walk for chromium.sh (TRY=unsent.py). Words typed in a chat's box and not sent are there after the hub was killed,
after the window was closed alone and after Command Q right behind the last letter; what was sent does not come back.
UNSENT=kill: the app is killed instead, while words are typed without a pause; all but the last second of them is there."""
import json, os, signal, subprocess, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, icon, done, els, gone, part, press, ready, run, say, shot, until
PARTS = ("other chats", "a side chat", "archived", "the hub killed", "the window alone", "Command Q", "started again")  # chromium.sh fails a walk of which one was never played
KILL = os.environ.get("UNSENT") == "kill"
ready()

def key(chord, rest=0.4): ask(f"key {chord}"); time.sleep(rest)
def box(): return next((e["text"] or "" for e in els() if e["key"] == "composer-input"), None)
def side_box(): return next((e["text"] or "" for e in els() if e["key"] == "lane-composer-input"), None)
def beside():
    """The side chat of the lamp's chat, in the panel."""
    go("Hang the lamp")
    if side_box() is None: press("details-toggle"); time.sleep(0.6); press("lanes-lane-" + open(f"{run}/side").read()); time.sleep(1)
def is_open(title): return any(e["name"] == title and e["part"] != "sidebar" for e in els())
def go(title): press(title); time.sleep(0.8)
def write(text): press("composer-input"); ask(f"type {text}")
def saved(): return {e["key"]: e["value"] for e in call("data.list", {"plugin": "code", "prefix": "drafts/"})["entries"]}
def holds(title, words, when):
    go(title); got = until(6, lambda: words in (box() or "") if words else box() == ""); say(bool(got), f"{when}: {title} has {box()!r}")

if "WALK_AGAIN" in os.environ:  # the same data, after a real Command Q
    key("ctrl 2", 1.0); time.sleep(1)
    holds("Draw the chart", "wait for the tide", "after Command Q"); shot("again-chart")
    if KILL:
        typed = int(open(f"{run}/typed").read()); go("Run the pumps"); until(6, box); has = (box() or "").split()
        say(len(has) and typed - int(has[-1]) <= 12 and has == [str(n) for n in range(1, len(has) + 1)], f"typed without a pause to {typed}, a tenth of a second each, and there to {has[-1:]}")
    else: holds("Run the pumps", "typed right before the end", "after Command Q")
    shot("again-pumps")
    go("Hang the lamp"); say(bool(until(6, lambda: any("lamp" in v.get("text", "") and v.get("attachments") for v in saved().values()))) and "lamp" in (box() or ""), f"a pasted picture is kept: {box()!r}"); shot("again-picture")
    beside(); say(bool(until(6, lambda: side_box() == "only beside the lamp")) and "beside" not in (box() or ""), f"the side chat has its words and its chat its own: {side_box()!r}, {box()!r}"); shot("again-side")
    holds("Read the gauge", "", "sent before it")
    part("started again"); done()

work = f"{run}/home/tides"; os.makedirs(work, exist_ok=True)
git = lambda *a: subprocess.run(["git", "-C", work, "-c", "user.name=W", "-c", "user.email=w@example.invalid", *a], check=True, capture_output=True)
open(f"{work}/tides.md", "w").write("Low water at six\n"); git("init", "-q", "-b", "main"); git("add", "."); git("commit", "-qm", "one")
ids = {t: call("threads.start", {"provider": "mock", "cwd": work, "title": t, "text": "/say Done."})["thread"]["id"] for t in ("Draw the chart", "Run the pumps", "Read the gauge", "Hang the lamp")}
key("ctrl 2", 1.5)

go("Draw the chart"); write("wait for the tide in @tid"); time.sleep(1.5); shot("mention"); key("- enter", 0.6)
print("     the box with a mention:", repr(box()))
say("tides.md" in (box() or ""), "a file is mentioned and nothing was sent")
go("Read the gauge"); write("/say thanks"); time.sleep(0.6)
holds("Draw the chart", "wait for the tide", "another chat between"); holds("Read the gauge", "/say thanks", "and back")
press("composer-input"); key("- enter", 1.0); say(bool(until(5, lambda: box() == "")), f"sent, the box is empty: {box()!r}")
say(bool(until(5, lambda: not any(ids["Read the gauge"] in k for k in saved()))), f"and nothing of it is kept: {list(saved())}")
open(f"{run}/lamp.png", "wb").write(icon("RB", 64)); go("Hang the lamp"); write("the lamp"); print("    ", ask(f"pb-picture {run}/lamp.png")); key("cmd v", 1.5)
say(bool(until(5, lambda: any(v.get("text", "") == "the lamp" and v.get("attachments") and v.get("attachments")[0]["data"] for v in saved().values()))), "a pasted picture is saved with its words"); shot("picture")
part("other chats")

side = call("threads.fork", {"threadId": ids["Hang the lamp"], "title": "Beside the lamp"})["thread"]["id"]; open(f"{run}/side", "w").write(side); time.sleep(1); beside()
press("lane-composer-input"); ask("type /say sent beside"); key("- enter", 1.0); say(bool(until(5, lambda: side_box() == "")), f"sent to the side chat, its box is empty: {side_box()!r}")
press("lane-composer-input"); ask("type only beside the lamp"); time.sleep(1.5); shot("side")
say(saved().get("drafts/" + side, {}).get("text") == "only beside the lamp" and "beside" not in (box() or ""), f"a side chat keeps its own words, and its chat shows {box()!r}")
go("Run the pumps"); say(box() == "", f"another chat has none of them: {box()!r}"); beside(); say(side_box() == "only beside the lamp", f"back beside the lamp: {side_box()!r}")
part("a side chat")

call("threads.archive", {"threadId": ids["Draw the chart"], "archived": True}); time.sleep(1.5)
say(any(ids["Draw the chart"] in k for k in saved()), "an archived chat keeps its words")
call("threads.archive", {"threadId": ids["Draw the chart"], "archived": False}); time.sleep(1.0)
holds("Draw the chart", "wait for the tide", "archived and brought back"); part("archived")

hub = int("".join(c for c in open(f"{run}/root/hub.launched").read() if c.isdigit()))
command = subprocess.run(["ps", "-o", "command=", "-p", str(hub)], capture_output=True, text=True).stdout
if f"--root={run}/root" not in command: sys.exit(f"{hub} is not this run's hub: {command}")
go("Run the pumps"); write("before the crash"); time.sleep(0.6); os.kill(hub, signal.SIGKILL); time.sleep(0.5); ask("type  and after it")
back = until(40, lambda: (json.load(open(f"{run}/root/hub")), open(f"{run}/root/hub.launched").read().strip() != str(hub))[1])
say(bool(back), "the hub is started again"); time.sleep(3)
say(box() == "before the crash and after it", f"the box goes on through it: {box()!r}")
import app; app.hub = json.load(open(f"{run}/root/hub"))
say(bool(until(10, lambda: "and after it" in json.dumps(saved()))), f"and it is kept by the new hub: {saved().get('drafts/' + ids['Run the pumps'], {}).get('text')!r}"); shot("hub-back"); part("the hub killed")

# The driver needs a window all along: a second one stands beside it, and a third, opened after, shows what was kept.
ask("menu New Window"); time.sleep(3); ask("other-window"); time.sleep(0.6); ask("key-window")
say(box() == "before the crash and after it", f"back in the first window: {box()!r}")
press("composer-input"); ask("type , now the window"); ask("menu Close Window")
say(bool(until(5, lambda: "now the window" in json.dumps(saved()))), "the window closed alone right behind the last letter: it is kept")
time.sleep(1); ask("key-window"); ask("menu New Window"); time.sleep(3)
def new_one():
    """The driver goes to the new window: the second read its words before the last ones were typed, and shows those."""
    for _ in range(3):
        ask("key-window"); key("ctrl 2", 1.5); go("Run the pumps"); print("     a window with", repr(box()))
        if "now the window" in (box() or ""): return
        ask("other-window"); time.sleep(0.5)
new_one(); holds("Run the pumps", "now the window", "in a new window"); shot("new-window"); part("the window alone")

if KILL:
    press("composer-input"); key("cmd a", 0.1); end = time.time() + 4; n = 0
    while time.time() < end: n += 1; ask(f"type {n} "); time.sleep(0.1)
    os.kill(int(sys.argv[2]), signal.SIGKILL); open(f"{run}/typed", "w").write(str(n)); say(bool(until(20, gone)), "the app is killed"); part("Command Q"); done()
press("composer-input"); key("cmd a", 0.1); ask("type typed right before the end"); since = time.time(); ask("key cmd q")
say(bool(until(20, gone)), f"Command Q ends the app: {time.time() - since:.1f} s"); part("Command Q")
done()
