#!/usr/bin/env python3
"""A stand-in for Cursor's `cursor-agent`: `--version`, `status`, and `acp`, the Agent Client Protocol over standard
input and output. A chat in the folder of a play (replay.py) gets that one, whole and in order, as it was
recorded; any other is only told the models. No model, no account.
"""

import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from kiro import Chat, send  # noqa: E402
from replay import Play  # noqa: E402

LEVELS = {"id": "reasoning_effort", "category": "thought_level", "type": "select", "currentValue": "high", "options": [{"value": one, "name": one} for one in ("low", "medium", "high")]}
SWITCH = {"type": "select", "options": [{"value": "false", "name": "Off"}, {"value": "true", "name": "On"}]}
THINKING = dict(SWITCH, id="thinking", category="thought_level", currentValue="true")
FAST = dict(SWITCH, id="fast", category="model_config", currentValue="true")
MODELS = [
    {"value": "default", "name": "Auto", "configOptions": []},
    {"value": "grok-4.7", "name": "Grok 4.7", "configOptions": [THINKING, LEVELS, FAST]},
]


class Recorded(Chat):
    @staticmethod
    def never_sent(entries, asked):
        """Answered from the recording whenever it is asked."""
        return {id(one) for one in entries if one.get("frame", {}).get("method") == "initialize"}


def list_models():
    for line in sys.stdin:
        asked = json.loads(line)
        if asked["method"] == "initialize":
            send(id=asked["id"], result={"protocolVersion": 1, "agentCapabilities": {"loadSession": True}})
        elif asked["method"] == "cursor/list_available_models":
            send(id=asked["id"], result={"models": MODELS})
        else:
            sys.exit("no play in this folder")


def main():
    args = sys.argv[1:]
    if args == ["--version"]:
        print("2026.10.12-d47ca18")
    elif args == ["status", "--format", "json"]:
        print(json.dumps({"status": "authenticated", "isAuthenticated": True, "userInfo": {"email": "cursor@example.com"}}))
    elif args == ["acp"]:
        play = Play.at_folder(os.getcwd())
        if play is None:
            list_models()
        else:
            Recorded(play).run()
    else:
        sys.exit("unknown command")


if __name__ == "__main__":
    main()
