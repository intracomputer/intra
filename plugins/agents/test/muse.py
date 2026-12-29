#!/usr/bin/env python3
"""A stand-in for Muse Code's `muse serve`: a chat in the folder of a play (replay.py) gets that play's recording,
whole and in order. Outside a play it answers enough to list models, name a chat and take a session up again. No model, no account."""

import json
import os
import sys
import threading

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import Play, unlike  # noqa: E402

MODEL = "muse-spark-1.3-contributor"
COMPARED = ("sessionId", "turnId", "expectedTurnId", "approvalId", "requirementId", "choiceId", "approvalMode",
            "permissionProfile", "providerId", "modelId", "model", "reasoningEffort", "ifBusy", "mode", "userInputId", "answers")
SENDING = threading.Lock()


def send(frame):
    with SENDING:
        print(json.dumps(frame), flush=True)


def hello(message):
    asked = message["params"]["capabilities"]["requestedCapabilities"]
    send({"jsonrpc": "2.0", "id": message["id"], "result": {
        "serverInfo": {"name": "muse", "version": "1.4.6"}, "schema": {"version": 1}, "grantedCapabilities": asked}})


class Held:
    """The host of one play's chat."""

    def __init__(self, play):
        self.play = play
        # The app's request ids, by the recorded ones.
        self.ids = {}
        self.resumed = self.begun_again = False
        asked = [entry["frame"] for entry in play.entries if entry["type"] == "expect_outbound"]
        self.hello = {frame["id"] for frame in asked if frame.get("method") == "initialize"}
        args = next(frame["args"] for frame in asked if frame.get("type") == "host_start")
        if args != sys.argv[1:]:
            play.fault(f"it was started with {sys.argv[1:]}, recorded {args}")
        threading.Thread(target=self.run, daemon=True).start()

    def aside(self, entry):
        frame = entry["frame"]
        if entry["type"] == "emit_inbound":
            return "method" not in frame and frame.get("id") in self.hello
        return frame.get("type") == "host_start" or frame.get("method") in ("initialize", "initialized")

    def differs(self, recorded, sent):
        # Our answer to one of its own requests.
        if "method" not in recorded:
            return unlike(recorded, sent)
        if recorded["method"] != sent.get("method"):
            return f"the app sent {json.dumps(sent)[:600]}, recorded {recorded['method']}"
        self.ids[recorded["id"]] = sent["id"]
        said, told = recorded.get("params") or {}, sent.get("params") or {}
        # This app names its sessions and turns itself.
        if recorded["method"] == "session/start":
            self.begun_again = self.resumed
            self.play.own[said["sessionId"]] = told.get("sessionId")
        self.resumed = self.resumed or recorded["method"] == "session/resume"
        if recorded["method"] == "turn/start":
            self.play.own[said["commandId"]] = told.get("commandId")
        said = self.play.ours(said)
        words = [(one.get("input") or [{}])[-1].get("text") for one in (said, told)]
        # The recorded app begins again with nothing said; this one hands over what was.
        if self.begun_again and (words[1] or "").startswith("Context handoff ("):
            words[1] = words[1][-len(words[0]):]
        return unlike({key: said[key] for key in COMPARED if key in said}, told, recorded["method"]) \
            or unlike(*words, "the prompt")

    def say(self, frame):
        frame = self.play.ours(frame)
        if "method" not in frame:
            frame = dict(frame, id=self.ids.pop(frame["id"]))
        send(json.loads(json.dumps(frame).replace("<workspace>", self.play.asked["folder"])))

    def run(self):
        if self.play.run(self.say, self.differs, self.aside):
            ended = self.play.entries[self.play.at - 1]
            print(ended.get("stderr", ""), end="", file=sys.stderr, flush=True)
            os._exit(ended.get("code", 0))


def apart(message):
    """What the host that reads the catalog or names a chat answers."""
    method, asked = message.get("method"), message.get("params") or {}
    if method == "model/list":
        result = {"providerId": "meta", "models": [{
            "modelId": MODEL, "providerId": "meta", "displayLabel": MODEL, "isDefault": True,
            "variants": ["low", "medium", "high", "xhigh", "max"]}]}
    elif method == "session/start":
        result = {"session": {"sessionId": asked["sessionId"]}}
    elif method == "session/resume":
        result = {"session": {"sessionId": asked["sessionId"]}, "history": {}}
    elif method == "turn/start":
        result = {"turnId": asked["commandId"]}
    else:
        result = {}
    send({"jsonrpc": "2.0", "id": message["id"], "result": result})
    if method == "turn/start":
        said = {"sessionId": asked["sessionId"], "turnId": asked["commandId"]}
        title = json.dumps({"title": "Named by Muse", "needsRefinement": False})
        send({"jsonrpc": "2.0", "method": "item/completed", "params": {**said, "item": {"kind": "agentMessage", "text": title}}})
        send({"jsonrpc": "2.0", "method": "turn/completed", "params": said})


def main():
    if sys.argv[1:2] != ["serve"]:
        sys.exit("only `serve` is played")
    held = None
    for line in sys.stdin:
        message = json.loads(line)
        method = message.get("method")
        if held:
            held.play.sent.put(message)
        elif method == "initialize":
            hello(message)
        elif method in ("session/start", "session/resume") and "--disable-write" not in sys.argv and (play := Play.at_folder(os.getcwd())):
            held = Held(play)
            play.sent.put(message)
        elif "id" in message and method:
            apart(message)
    if held:
        held.play.sent.put(None)


if __name__ == "__main__":
    main()
