#!/usr/bin/env python3
"""A stand-in for the Codex CLI's `app-server`: it replays a recording (CODEX_RECORDING),
answering each request with what the real one answered and saying what followed. A chat in the folder of a
play (replay.py) gets that one, whole and in order. A connected MCP server
whose command is not on this Mac fails, as it does in the CLI. No model, no account.

CODEX_FAKE_SIGNED_OUT  nobody is signed in; a file of that name is where a sign-in is kept, and `CODEX_FAKE_LOGIN`
                       says how its page ends: `done`, `refused`, or never
CODEX_FAKE_HOMES       each folder it is started on (CODEX_HOME) has a sign-in of its own, in its auth.json; a new one is of
                       the address named here
CODEX_FAKE_CATALOG     `asked`: a moment after it starts it hears which models the plan has, and keeps them in CODEX_HOME;
                       `own`: the person's settings name a catalogue, so it never asks (as without this)
CODEX_FAKE_LOG         a file that gets one JSON line for each message the app sends
"""

import json
import os
import shutil
import sys
import threading
import time

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import SEEN, Play, Replay, unlike  # noqa: E402

LOG = os.environ.get("CODEX_FAKE_LOG", "")
# A method whose answer never comes: `held:` goes on as if it had said it, `lost:` says nothing more of it.
SILENT = os.environ.get("CODEX_FAKE_SILENT", "")
SIGNED_OUT = os.environ.get("CODEX_FAKE_SIGNED_OUT", "")
HOMES = os.environ.get("CODEX_FAKE_HOMES", "")
AUTH = os.path.join(os.environ.get("CODEX_HOME", ""), "auth.json")


def effort(name):
    return {"reasoningEffort": name, "description": name}


def model(slug, name, is_default):
    return {
        "id": slug,
        "model": slug,
        "displayName": name,
        "isDefault": is_default,
        "supportedReasoningEfforts": [effort("low"), effort("medium"), effort("high")],
        "defaultReasoningEffort": "medium",
        "serviceTiers": [{"id": "priority", "name": "Fast", "description": "Faster"}],
    }


ACCOUNT = {"type": "chatgpt", "email": "person@example.com", "planType": "plus"}
ANSWERS = {
    "account/read": {"account": None if SIGNED_OUT else ACCOUNT, "requiresOpenaiAuth": True},
    "model/list": {"data": [model("gpt-6-sol", "GPT-6 Sol", True), model("gpt-5.5", "GPT-5.5", False)]},
    "skills/list": {"data": [{"cwd": "/elsewhere", "errors": [], "skills": [
        {"name": "deploy", "description": "Ship it", "path": "/skills/deploy/SKILL.md", "scope": "user", "enabled": True},
        {"name": "retired", "description": "Off", "path": "/skills/retired/SKILL.md", "scope": "user", "enabled": False},
    ]}]},
    "account/rateLimits/read": {
        "rateLimits": {
            "limitId": "codex",
            "planType": "plus",
            "primary": {"usedPercent": 25, "windowDurationMins": 300, "resetsAt": 1798000000},
            "secondary": {"usedPercent": 50, "windowDurationMins": 10080, "resetsAt": 1798500000},
        }
    },
}


CATALOG = os.environ.get("CODEX_FAKE_CATALOG", "")
if CATALOG:
    EVERY = [model("gpt-6.3-astra", "GPT-6.3 Astra", True), model("gpt-6-luna", "GPT-6 Luna", False)]
    ANSWERS["model/list"] = {"data": EVERY}


def hear_of_the_plan():
    kept = {"fetched_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 1)), "models": [{"slug": "gpt-6-luna"}]}
    path = os.path.join(os.environ["CODEX_HOME"], "models_cache.json")
    ANSWERS["model/list"] = {"data": EVERY[1:]}
    with open(path + ".new", "w") as file:
        json.dump(kept, file)
    os.replace(path + ".new", path)


def log_in(message):
    """The page is done a moment after it was given, once for another sign-in and once for this one."""
    send({"id": message["id"], "result": {"type": "chatgpt", "loginId": "login-1", "authUrl": "https://auth.example/authorize"}})
    how = os.environ.get("CODEX_FAKE_LOGIN", "")
    if not how:
        return
    if how == "done" and HOMES:
        with open(AUTH, "w") as file:
            json.dump({**ACCOUNT, "email": HOMES}, file)
    elif how == "done":
        open(SIGNED_OUT, "w").close()
    for one in ("login-0", "login-1"):
        send({"method": "account/login/completed", "params": {"loginId": one, "success": how == "done", "error": None if how == "done" else "denied"}})


def log(entry):
    if LOG:
        with open(LOG, "a") as file:
            file.write(json.dumps(entry, separators=(",", ":")) + "\n")


MOMENTS = {"startedAtMs": 1000, "completedAtMs": 1000, "startedAt": 1, "completedAt": 1}


def now_instead(value, later=None):
    """A recorded message as if said now: its moments keep their distances, its last one is now."""
    if later is None:
        found = []
        moments(value, found)
        later = time.time() - max(found) if found else 0
    if isinstance(value, list):
        return [now_instead(item, later) for item in value]
    if isinstance(value, dict):
        return {k: int(v + later * MOMENTS[k]) if k in MOMENTS and type(v) in (int, float) else now_instead(v, later)
                for k, v in value.items()}
    return value


def moments(value, found):
    for key, item in value.items() if isinstance(value, dict) else enumerate(value):
        if key in MOMENTS and type(item) in (int, float):
            found.append(item / MOMENTS[key])
        elif isinstance(item, (dict, list)):
            moments(item, found)


SENDING = threading.Lock()


def send(frame):
    with SENDING:
        print(json.dumps(frame), flush=True)


def servers_that_fail(asked, thread):
    for key, server in (asked.get("config") or {}).items():
        kind, _, name = key.partition(".")
        if kind == "mcp_servers" and isinstance(server, dict) and "command" in server and not shutil.which(server["command"]):
            send({"method": "mcpServer/startupStatus/updated", "params": {
                "threadId": thread, "name": name, "status": "failed", "error": "no such command", "failureReason": None}})


class Turns:
    def __init__(self, path):
        pictures = os.path.join(os.path.dirname(os.path.realpath(__file__)), "recordings/pictures")
        self.replay = Replay(path, lambda line: line.replace("<pictures>", pictures))
        # The recording's request ids, by the ids this app asked with.
        self.ids = {}
        self.prints = False

    def heard(self, message):
        """Goes to where the recording expects this message and says what followed it."""
        method = message.get("method")
        if method is None:
            frame = self.replay.hear(lambda frame: "method" not in frame and frame.get("id") == message.get("id"))
        else:
            frame = self.replay.hear(lambda frame: frame.get("method") == method)
        if frame is None:
            return False
        if method is not None and "id" in message:
            self.ids[frame["id"]] = message["id"]
        for said in self.replay.said():
            if "method" not in said:
                if said.get("id") not in self.ids:
                    continue
                said = dict(said, id=self.ids.pop(said["id"]))
                if SILENT == "held:" + str(method):
                    continue
            if said.get("method") == "item/commandExecution/outputDelta":
                self.prints = True
            elif self.prints and said.get("method") == "item/completed":
                self.prints = False
                time.sleep(SEEN)
            send(now_instead(said))
            if method in ("thread/start", "thread/resume") and "result" in said:
                servers_that_fail(message["params"], said["result"]["thread"]["id"])
        return True


class Held:
    """A thread of this app-server in a play. What the app looks up on the way is no part of the conversation."""

    LOOKED_UP = {"initialize", "initialized", "config/read", "thread/name/set", "thread/settings/update", "account/read",
                 "account/rateLimits/read", "model/list", "skills/list", "mcpServerStatus/list", "thread/unsubscribe",
                 "thread/backgroundTerminals/list"}
    COMPARED = ("threadId", "turnId", "expectedTurnId", "processId", "model", "effort")

    # By the play's name; and which of them asked the app, under what id of its own.
    OPEN = {}
    ASKED = {}

    @classmethod
    def of(cls, message):
        """The play a message is about, if it is about one."""
        asked = message.get("params") or {}
        if message.get("method") is None:
            return cls.ASKED.get(message["id"], (None,))[0]
        if message["method"] in ("thread/start", "thread/resume"):
            play = Play.at_folder(asked.get("cwd"))
            if play and play.name not in cls.OPEN:
                cls.OPEN[play.name] = cls(play)
        thread = asked.get("threadId")
        if message["method"] == "thread/start":
            return cls.OPEN.get(os.path.basename(asked.get("cwd") or ""))
        return next((held for held in cls.OPEN.values() if thread and thread in held.text), None)

    def __init__(self, play):
        self.play = play
        self.text = json.dumps(play.entries)
        # The app's request ids, by the recorded ones.
        self.ids = {}
        asked = [entry["frame"] for entry in play.entries if entry["type"] == "expect_outbound"]
        self.looked_up = {frame["id"] for frame in asked if frame.get("method") in self.LOOKED_UP and "id" in frame}
        self.resumed = {frame["params"]["threadId"] for frame in asked if frame.get("method") == "thread/resume"}
        self.answers = {}
        self.prints = ""
        methods = {frame["id"]: frame["method"] for frame in asked if "method" in frame and "id" in frame}
        for entry in play.entries:
            frame = entry.get("frame", {})
            if entry["type"] == "emit_inbound" and "method" not in frame and frame.get("id") in self.looked_up:
                self.answers.setdefault(methods[frame["id"]], frame)
        threading.Thread(target=self.run, daemon=True).start()

    def aside(self, entry):
        frame = entry["frame"]
        return frame["method"] in self.LOOKED_UP if "method" in frame else entry["type"] == "emit_inbound" and frame.get("id") in self.looked_up

    def heard(self, message):
        method, asked = message.get("method"), message.get("params") or {}
        child = method == "thread/read" or method == "thread/resume" and asked["threadId"] not in self.resumed
        if method is None:
            message = {**message, "id": self.ASKED.pop(message["id"])[1]}
        if child:
            send({"id": message["id"], "result": {"thread": {"id": asked["threadId"]}, "model": None}})
        elif method not in self.LOOKED_UP:
            self.play.sent.put(message)
        elif "id" in message:
            send({"result": {}, **self.answers.get(method, {}), "id": message["id"]})

    def differs(self, recorded, sent):
        if "method" not in recorded:
            return unlike(recorded, sent)
        if recorded["method"] != sent.get("method"):
            return f"the app sent {json.dumps(sent)[:600]}, recorded {recorded['method']}"
        self.ids[recorded.get("id")] = sent.get("id")
        said, told = recorded.get("params") or {}, sent.get("params") or {}
        words = [[part.get("text") for part in one.get("input", ())] for one in (said, told)]
        modes = [(one.get("collaborationMode") or {}).get("mode") for one in (said, told)]
        return unlike({key: said[key] for key in self.COMPARED if key in said}, told, recorded["method"]) \
            or unlike(*words, "the prompt") or unlike(*modes, "the mode")

    def say(self, frame):
        if "method" not in frame:
            frame = dict(frame, id=self.ids.pop(frame["id"]))
        elif "id" in frame:
            own = len(self.ASKED) + 1000 * list(self.OPEN).index(self.play.name) + self.play.at
            self.ASKED[own] = (self, frame["id"])
            frame = dict(frame, id=own)
        if frame.get("method") == "item/commandExecution/outputDelta":
            self.prints += frame["params"]["delta"]
        elif self.prints and frame.get("method") == "item/completed":
            self.play.shown(self.prints)
            self.prints = ""
        send(json.loads(json.dumps(frame).replace("<workspace>", self.play.asked["folder"])))

    def run(self):
        # The app-server is shared: only a recording that goes on after its end ends it.
        if self.play.run(self.say, self.differs, self.aside) and self.play.at < len(self.play.entries):
            os._exit(0)


def name():
    """`codex mcp list` and the `codex exec` that names a chat."""
    if "mcp" in sys.argv:
        print(json.dumps([{"name": "docs", "enabled": True}, {"name": "off", "enabled": False}]))
        return
    log({"exec": sys.argv[2:], "asked": sys.stdin.read()})
    with open(sys.argv[sys.argv.index("--output-last-message") + 1], "w") as file:
        json.dump({"title": "Named by Codex", "needsRefinement": False}, file)


def main():
    if sys.argv[1:2] == ["exec"] or "mcp" in sys.argv:
        return name()
    if sys.argv[1:2] != ["app-server"]:
        sys.exit("only `app-server`, `mcp list` and `exec` are played")
    turns = Turns(os.environ["CODEX_RECORDING"]) if "CODEX_RECORDING" in os.environ else None
    log({"started": os.getpid()})
    if CATALOG == "asked":
        threading.Timer(0.3, hear_of_the_plan).start()
    for line in sys.stdin:
        message = json.loads(line)
        log(message)
        method = message.get("method")
        if method is not None and SILENT == "lost:" + method:
            continue
        held = Held.of(message)
        if held:
            held.heard(message)
        elif method == "config/read" and message.get("params") == {"includeLayers": False}:
            send({"id": message["id"], "result": {"config": {} if CATALOG == "asked" else {"model_catalog_json": "/models.json"}}})
        elif method == "account/login/start":
            log_in(message)
        elif method == "account/logout" and HOMES:
            os.remove(AUTH)
            send({"id": message["id"], "result": {}})
        elif method == "account/read" and HOMES:
            account = json.load(open(AUTH)) if os.path.exists(AUTH) else None
            send({"id": message["id"], "result": {"account": account, "requiresOpenaiAuth": True}})
        elif method == "account/read" and os.path.exists(SIGNED_OUT):
            send({"id": message["id"], "result": {"account": ACCOUNT, "requiresOpenaiAuth": True}})
        elif method in ANSWERS:
            send({"id": message["id"], "result": ANSWERS[method]})
        elif not (turns and turns.heard(message)) and method is not None and "id" in message:
            send({"id": message["id"], "result": {}})


if __name__ == "__main__":
    main()
