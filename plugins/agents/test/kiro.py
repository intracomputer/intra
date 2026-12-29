#!/usr/bin/env python3
"""A stand-in for Amazon's `kiro-cli`: `--version`, `whoami`, `chat --list-models`, and `acp`, the Agent Client
Protocol over standard input and output. A chat in the folder of a play (replay.py) gets that one, whole and
in order, as T3 Code recorded it. No model, no account.

T3's app and ours ask for the same with a few other messages, which this one allows for:
- it closes a chat before it ends the CLI, ours ends it;
- it begins a chat only to copy another one into it, ours copies at once;
- a setting that is not in the recording is answered from the settings the chat has.
"""

import hashlib
import json
import os
import queue
import re
import sys
import threading

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import Play, unlike  # noqa: E402

MODELS = {
    "default_model": "auto",
    "models": [
        {"model_id": "auto", "model_name": "Auto"},
        {"model_id": "claude-haiku-4.5", "model_name": "Claude Haiku 4.5"},
        {"model_id": "claude-sonnet-4.5", "model_name": "Claude Sonnet 4.5"},
        {"model_id": "claude-opus-5.5", "model_name": "Claude Opus 5.5"},
    ],
}
SETTING = "session/set_config_option"
# How the ids in every recording begin. They are the same in all of them, and a chat's is its own.
RECORDED = "00000000-0000-4000"


def send(**frame):
    print(json.dumps(dict(frame, jsonrpc="2.0")), flush=True)


def request_in(prompt):
    """What the person said, without what each app adds for the model in its own words."""
    text = "\n".join(block.get("text", "") for block in prompt if block["type"] == "text")
    whole = re.search(r"<user_request>\n(.*?)\n</user_request>", text, re.S)
    return whole.group(1) if whole else prompt[0].get("text", "")


class Heard(queue.Queue):
    """What the app sent, without the messages that are answered whatever the recording is at."""

    def __init__(self, chat):
        super().__init__()
        self.chat = chat

    def get(self):
        while True:
            message = super().get()
            if message is None or not self.chat.answers(message):
                return message


class Chat:
    def __init__(self, play):
        self.play = play
        self.asked = {}  # The app's requests that wait for an answer, and this one's, each by method.
        self.asking = {}
        self.next = 0
        self.settings = []
        own = hashlib.sha256(play.name.encode()).hexdigest()
        play.own = {RECORDED: f"{own[:8]}-{own[8:12]}-4{own[12:15]}", "<workspace>": play.asked["folder"]}
        frames = [entry.get("frame", {}) for entry in play.entries]
        self.hello = next(frame["result"] for frame in frames if frame.get("method") == "initialize" and "result" in frame)
        self.unsent = self.never_sent(play.entries, play.asked)
        play.sent = Heard(self)

    @staticmethod
    def never_sent(entries, asked):
        """The messages of T3's app that ours has no use for, and their answers."""
        found = {id(one) for one in entries if one.get("frame", {}).get("method") in ("initialize", "session/close")}
        if not asked["permission"]:
            # What T3's tests let the agent do there is said in another way than a person can choose here.
            told = [id(one) for one in entries if one.get("frame", {}).get("params", {}).get("configId") == "autopilot"]
            for at, one in enumerate(entries):
                if id(one) in told:
                    found.add(id(one))
                    found.add(next(id(other) for other in entries[at:] if other["frame"]["kind"] == "response" and other["frame"]["method"] == SETTING))
        began = 0
        for at, one in enumerate(entries):
            if one["type"] == "runtime_exit":
                began = at + 1
            if one["type"] == "expect_outbound" and one["frame"]["method"] == "session/fork":
                found.update(id(other) for other in entries[began:at])
        return found

    def listen(self):
        for line in sys.stdin:
            self.play.sent.put(json.loads(line))
        self.play.sent.put(None)

    def answers(self, message):
        method = message.get("method")
        if method == "initialize":
            send(id=message["id"], result=self.hello)
            return True
        if method != SETTING:
            return False
        named = [message["params"][key] for key in ("configId", "value")]
        recorded = self.play.expects() or {}
        if recorded.get("method") == SETTING and [recorded["params"][key] for key in ("configId", "value")] == named:
            return False
        for one in self.settings:
            if one["id"] == named[0]:
                one["currentValue"] = named[1]
        send(id=message["id"], result={"configOptions": self.settings})
        return True

    def differs(self, recorded, sent):
        method, kind = sent.get("method"), "notification"
        if method is None:
            method, kind = self.asking.pop(sent.get("id"), None), "response"
        elif "id" in sent:
            kind = "request"
            self.asked.setdefault(method, []).append(sent["id"])
        if (recorded["kind"], recorded["method"]) != (kind, method):
            return f"the app sent {json.dumps(sent)[:600]}, recorded {json.dumps(recorded)[:600]}"
        key = "result" if kind == "response" else "params"
        said, wanted = sent.get(key), self.play.ours(recorded.get(key))
        if method == "session/prompt" and wanted["prompt"] != "<any>" and request_in(said["prompt"]) == request_in(wanted["prompt"]):
            wanted = dict(wanted, prompt="<any>")
        if method in ("session/new", "session/load", "session/resume", "session/fork"):
            wanted = dict(wanted, cwd="<any>", mcpServers="<any>")
        return unlike(wanted, said)

    def say(self, frame):
        frame = self.play.ours(frame)
        method = frame["method"]
        told = frame.get("result") or (frame.get("params") or {}).get("update") or {}
        self.settings = told.get("configOptions") or self.settings
        if frame["kind"] == "response":
            send(id=self.asked[method].pop(0), **{key: frame[key] for key in ("result", "error") if key in frame})
        elif frame["kind"] == "request":
            self.next += 1
            self.asking[self.next] = method
            send(id=self.next, method=method, params=frame["params"])
        else:
            send(method=method, params=frame["params"])

    def run(self):
        threading.Thread(target=self.listen, daemon=True).start()
        self.play.run(self.say, self.differs, lambda entry: id(entry) in self.unsent)


def main():
    args = sys.argv[1:]
    if args == ["--version"]:
        print("kiro-cli 2.32.0")
    elif args[:1] == ["whoami"]:
        print(json.dumps({"account": "BuilderId", "email": "kiro@example.com"}))
    elif args[:2] == ["chat", "--list-models"]:
        print(json.dumps(MODELS))
    elif args[:1] == ["acp"]:
        play = Play.at_folder(os.getcwd())
        if play is None:
            sys.exit("no play in this folder")
        Chat(play).run()
    else:
        sys.exit("unknown command")


if __name__ == "__main__":
    main()
