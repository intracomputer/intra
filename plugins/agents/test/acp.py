#!/usr/bin/env python3
"""A stand-in for an agent that speaks the Agent Client Protocol: it replays a recording of T3 Code's
(ACP_RECORDING), answering each request with what the real one answered and saying what followed.
A recording names a request by its method alone, so answers go to the requests in order. It ends
when the app answers a request of its own other than the real app did.
No model, no account.

ACP_FAKE_LOG     a file that gets one JSON line for each message the app sends
ACP_FAKE_SILENT  a method this one never answers
"""

import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import Replay  # noqa: E402

LOG = os.environ.get("ACP_FAKE_LOG", "")
SILENT = os.environ.get("ACP_FAKE_SILENT", "")


def log(entry):
    if LOG:
        with open(LOG, "a") as file:
            file.write(json.dumps(entry, separators=(",", ":")) + "\n")


def send(frame):
    print(json.dumps(dict(frame, jsonrpc="2.0")), flush=True)


class Agent:
    def __init__(self, path):
        self.replay = Replay(path)
        # The app's requests that wait for an answer, and this agent's, each by method.
        self.asked = {}
        self.asking = {}
        self.next = 0

    def heard(self, message):
        method, kind = message.get("method"), "notification"
        if method is None:
            method, kind = self.asking.pop(message.get("id"), None), "response"
        elif "id" in message:
            kind = "request"
            self.asked.setdefault(method, []).append(message["id"])
        if method == SILENT:
            return
        recorded = self.replay.hear(lambda frame: frame["kind"] == kind and frame["method"] == method)
        if recorded is None:
            if kind == "request":
                self.asked[method].pop()
                send({"id": message["id"], "error": {"code": -32601, "message": "Method not found: " + method}})
            return
        if kind == "response" and recorded.get("result") != message.get("result"):
            sys.exit("the real one was answered otherwise")
        for said in self.replay.said():
            self.say(said)

    def say(self, said):
        method = said["method"]
        if said["kind"] == "response":
            answer = {key: said[key] for key in ("result", "error") if key in said}
            send(dict(answer, id=self.asked[method].pop(0)))
        elif said["kind"] == "request":
            self.next += 1
            self.asking[self.next] = method
            send({"id": self.next, "method": method, "params": said["params"]})
        else:
            send({"method": method, "params": said["params"]})


def main():
    agent = Agent(os.environ["ACP_RECORDING"])
    log({"started": os.getpid(), "args": sys.argv[1:]})
    for line in sys.stdin:
        message = json.loads(line)
        log(message)
        agent.heard(message)


if __name__ == "__main__":
    main()
