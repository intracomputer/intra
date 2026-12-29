#!/usr/bin/env python3
"""modes.py <run> <pid>: a walk for chromium.sh (TRY=modes.py). A mode picked in a chat is that chat's alone: what each message ran with is
read from the hub's own record, before and after Command Q."""
import glob, json, os, sqlite3, subprocess, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, call, done, els, gone, part, press, ready, run, say, shot, until
PARTS = ("one chat and another", "a project's default", "the new-chat box", "a reply at work", "two windows", "a side chat", "Command Q", "started again")
WORD = {"approval-required": "Ask first", "auto-accept-edits": "Auto-accept edits", "full-access": "Full access"}
ready()

def key(chord, rest=0.4): ask(f"key {chord}"); time.sleep(rest)
def go(title): press(title); time.sleep(0.8)
def ran(chat):
    """The modes the chat's replies went out with, oldest first."""
    db = sqlite3.connect(f"file:{glob.glob(f'{run}/root/**/threads.sqlite', recursive=True)[0]}?mode=ro", uri=True)
    rows = db.execute("select a.payload_json from orchestration_v2_projection_run_attempts a join orchestration_v2_projection_runs r on r.run_id = a.run_id where a.thread_id = ? order by r.ordinal, a.attempt_ordinal", (chat,)).fetchall(); db.close()
    return [m["runtimeMode"] for (p,) in rows if (m := json.loads(p).get("startedModes"))]
def pick(name):
    press("composer-line-model"); press("composer-picker-perm"); press(name); time.sleep(0.4)
    # Only what is open: one Escape more would stop the reply.
    for _ in range(2):
        if any(e["key"] == "composer-picker-perm" for e in els()): key("- esc")
def label():
    press("composer-line-model"); time.sleep(0.4); got = next((e["text"] or e["name"] for e in els() if e["key"] == "composer-picker-perm"), None); key("- esc"); return got
def send(chat, want, why):
    n = len(ran(chat)); press("composer-input"); ask("type /say Done."); key("- enter", 0.6)
    until(15, lambda: len(ran(chat)) > n); got = ran(chat)[n:]
    say(got == [want], f"{why}: ran {got}, must be {want}"); time.sleep(0.8)
def new_chat(): key("cmd t", 0.8); press("new-tab-kind-ask"); time.sleep(0.6)
def says(want, why): got = label(); say(got == WORD[want], f"{why}: the box says {got!r}")
ASK, EDITS, FULL = "approval-required", "auto-accept-edits", "full-access"

if "WALK_AGAIN" in os.environ:
    ids = json.load(open(f"{run}/ids")); key("ctrl 2", 1.0); time.sleep(1)
    go("Second chat"); says(ASK, "after a new start, the second"); shot("again-second"); send(ids["Second chat"], ASK, "nothing picked since, the second")
    go("First chat"); says(FULL, "and the first"); send(ids["First chat"], FULL, "nothing picked since, the first")
    part("started again"); done()

work = f"{run}/home/tides"; os.makedirs(work, exist_ok=True); subprocess.run(["git", "init", "-q", work], check=True)
ids = {t: call("threads.start", {"provider": "mock", "cwd": work, "title": t, "text": "/say Done.", "permission": "edits"})["thread"]["id"] for t in ("First chat", "Second chat", "Third chat")}
json.dump(ids, open(f"{run}/ids", "w")); key("ctrl 2", 1.5)

go("Second chat"); says(EDITS, "as it was started"); pick("Ask first"); send(ids["Second chat"], ASK, "Ask first picked in the second")
go("First chat"); pick("Full access"); shot("first")
go("Second chat"); says(ASK, "Full access picked in the first, the second"); shot("second"); send(ids["Second chat"], ASK, "nothing picked in the second")
go("First chat"); says(FULL, "back in the first"); send(ids["First chat"], FULL, "the first")
go("Third chat"); says(EDITS, "the third"); send(ids["Third chat"], EDITS, "nothing ever picked in the third")
go("Second chat"); pick("Ask first"); go("First chat"); send(ids["First chat"], FULL, "the other way round: Ask first picked in the second, the first")
part("one chat and another")

other = f"{run}/home/moors"; os.makedirs(other, exist_ok=True); subprocess.run(["git", "init", "-q", other], check=True)
outside = call("threads.start", {"provider": "mock", "cwd": other, "title": "Outside chat", "text": "/say Done.", "permission": "edits"})["thread"]["id"]
project = next(p for p in call("projects.list", {})["projects"] if p["workspaceRoot"].endswith("/tides"))
call("data.set", {"plugin": "code", "key": f"projects/{project['id']}", "value": {"id": project["id"], "path": project["workspaceRoot"], "name": "tides", "kind": "default", "hue": 3, "defaultPermission": "full"}}); time.sleep(1)
new_chat(); press("composer-line-folder"); time.sleep(0.6); ask("type tides"); key("- enter", 0.8); says(FULL, "the project's own default is Full access, its new-chat box"); key("- esc"); key("- esc")
go("Outside chat"); says(EDITS, "a chat outside that project"); send(outside, EDITS, "a chat outside that project")
go("Second chat"); says(ASK, "a chat of that project"); send(ids["Second chat"], ASK, "a chat of that project")
part("a project's default")

go("Second chat"); new_chat(); pick("Auto-accept edits"); key("- esc"); new_chat(); says(EDITS, "Auto-accept edits picked in the new-chat box, that box"); shot("new-chat"); key("- esc"); key("- esc")
go("Second chat"); says(ASK, "Auto-accept edits picked in the new-chat box, the chat behind it"); send(ids["Second chat"], ASK, "the chat behind the new-chat box")
part("the new-chat box")

def later(): return next((w for e in els() for w in (e["text"] or "", e["name"] or "") if "counts once this answer has ended" in w), "")
def queue(): press("composer-input"); ask("type /say Done."); key("cmd enter", 0.8)
def at_work(title, first, then, wants):
    """One message waits, `then` is picked, another waits after it; the reply is stopped and the queue let go."""
    chat = call("threads.start", {"provider": "mock", "cwd": work, "title": title, "text": "/wait", "permission": "ask" if first == ASK else "full"})["thread"]["id"]; time.sleep(1); go(title)
    queue(); pick(WORD[then]); says(then, f"{title}: picked while it works"); said = later(); say(WORD[then] in said and WORD[first] in said, f"{title}: the box says from when it counts: {said!r}"); shot(title.split()[0].lower())
    queue(); n = len(ran(chat)); say(ran(chat) == [first], f"{title}: the reply at work keeps {ran(chat)}")
    call("threads.stop", {"threadId": chat}); time.sleep(1); call("threads.resume", {"threadId": chat}); until(20, lambda: len(ran(chat)) >= n + 2)
    say(ran(chat)[n:] == wants, f"{title}: the two that waited ran {ran(chat)[n:]}, must be {wants}"); say(not later(), f"{title}: nothing more to say once it has ended")
at_work("Wider while working", ASK, FULL, [ASK, FULL]); at_work("Stricter while working", FULL, ASK, [ASK, ASK])
part("a reply at work")

go("Third chat"); ask("menu New Window"); time.sleep(3); ask("key-window"); key("ctrl 2", 1.5); go("Third chat"); pick("Ask first"); ask("other-window"); time.sleep(0.8)
says(ASK, "Ask first picked in the second window, the first one, same chat"); send(ids["Third chat"], ASK, "sent from the first window")
part("two windows")

go("Second chat")
side = call("threads.fork", {"threadId": ids["Second chat"], "title": "Beside the second"})["thread"]; say(side.get("permission") == "ask", f"a side chat has its chat's mode: {side.get('permission')}")
go("First chat"); pick("Full access"); go("Second chat"); press("details-toggle"); time.sleep(0.6); press("Beside the second"); time.sleep(1); shot("side")
n = len(ran(side["id"])); press("lane-composer-input"); ask("type /say Done."); key("- enter", 0.6); until(15, lambda: len(ran(side["id"])) > n)
say(ran(side["id"])[n:] == [ASK], f"Full access picked in another chat, the side chat ran {ran(side['id'])[n:]}")
part("a side chat")
since = time.time(); ask("key cmd q"); say(bool(until(20, gone)), f"Command Q ends the app: {time.time() - since:.1f} s"); part("Command Q")
done()
