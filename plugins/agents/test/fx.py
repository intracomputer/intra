#!/usr/bin/env python3
"""A stand-in for Vercel's `fx`: `--version`, `status --json`, `models --json`, and `acp`, the Agent Client Protocol
over standard input and output. A chat in the folder of a play (replay.py) gets that one, whole and in order, as T3
Code recorded it. No model, no account.

T3's app and ours ask for the same with a few other messages, which this one allows for:
- it closes a chat before it ends the CLI, ours only after a Stop, as T3's does too;
- it begins a chat before it loads another one, ours loads at once, and with `session/resume`, which says nothing again;
- its tests have fx review by itself, or ask for what is then let through, where a person here chooses full access.
"""

import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from kiro import SETTING, Chat  # noqa: E402
from replay import Play  # noqa: E402

BACKENDS = {
    "gateway": [
        {"id": "anthropic/claude-opus-5.5", "name": "Claude Opus 5.5", "efforts": ["low", "medium", "high", "xhigh", "max"]},
        {"id": "openai/gpt-5.2", "name": "GPT-5.2", "efforts": ["none", "minimal", "low", "medium", "high"]},
    ],
    "codex": [{"id": "gpt-5.2", "name": "GPT-5.2"}],
}


class Recorded(Chat):
    def __init__(self, play):
        super().__init__(play)
        play.own = {"fx-session": f"{play.name}-session", "<workspace>": play.asked["folder"]}

    @staticmethod
    def never_sent(entries, asked):
        found, began, stopped = set(), 0, False
        for at, one in enumerate(entries):
            if one["type"] == "runtime_exit":
                began, stopped = at + 1, False
                continue
            method = one["frame"]["method"]
            stopped = stopped or method == "session/cancel"
            if method == "initialize" or (method == "session/close" and not stopped):
                found.add(id(one))
            if one["type"] == "expect_outbound" and method == "session/load":
                found.update(id(other) for other in entries[began:at])
        return found

    def differs(self, recorded, sent):
        params = recorded.get("params") or {}
        if recorded["method"] == "session/load" and sent.get("method") == "session/resume":
            recorded = dict(recorded, method="session/resume")
        if recorded["method"] == SETTING and (params.get("value") == "auto" or (params.get("configId") == "mode" and not self.play.asked["permission"] and "full-access" in str(self.settings))) and sent.get("params", {}).get("value") == "full-access":
            recorded = dict(recorded, params=dict(params, value="full-access"))
        return super().differs(recorded, sent)

    def answers(self, message):
        # A setting that is not the recorded one is a fault here: which come, and in what order, is what is tried.
        return super().answers(message) if message.get("method") != SETTING else False

    def say(self, frame):
        if frame["method"] == "session/load":
            frame = dict(frame, method="session/resume")
        if frame["method"] == "session/close":
            self.play.go_on()  # The app ends it on this answer, so that it ended is noted first.
        super().say(frame)


def status():
    backend = os.environ.get("FX_PROVIDER", "gateway")
    play = Play.at_folder(os.getcwd())
    if play:
        # What the chats of the play began with.
        options = next(entry["frame"]["result"]["configOptions"] for entry in play.entries if entry.get("frame", {}).get("method") == "session/new" and "result" in entry["frame"])
        return {"auth": "oidc", "model": next(one["currentValue"] for one in options if one["id"] == "model")}
    if backend not in BACKENDS:
        return {"auth": "missing", "auth_help": f"Run `fx login {backend}`."}
    return {"auth": "oidc", "model": BACKENDS[backend][0]["id"], "modes": [{"id": one} for one in ("auto", "ask", "full-access")]}


def main():
    args = sys.argv[1:]
    if args == ["--version"]:
        print("fx 0.0.18")
    elif args == ["status", "--json"]:
        print(json.dumps(status()))
    elif args == ["models", "--json"]:
        models = BACKENDS.get(os.environ.get("FX_PROVIDER", "gateway"), [])
        print(json.dumps({"ids": [one["id"] for one in models], "models": models}))
    elif args == ["acp"]:
        play = Play.at_folder(os.getcwd())
        if play is None:
            sys.exit("no play in this folder")
        Recorded(play).run()
    else:
        sys.exit("unknown command")


if __name__ == "__main__":
    main()
