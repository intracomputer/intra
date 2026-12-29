#!/usr/bin/env python3
"""A stand-in for `pi --mode rpc`: a chat in the folder of a play (replay.py) gets T3 Code's recording of
it, whole and in order. A chat elsewhere whose message is `paseo:<extension>/<name>` gets that recording of
Paseo's (recordings/paseo) as one turn, and what its dialogs were answered is written to `answers.jsonl`
in its folder. One asked without a session (`--no-session`) is a question about Pi itself, and
is answered here. No model, no account.
"""

import json
import os
import sys
import threading

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import Play, unlike  # noqa: E402

# What T3's recorder passed to the real Pi to pin its model and keep the person's own files out. They
# are of that test run, not of the app.
RECORDER = {"--provider": 1, "--model": 1, "--no-extensions": 0, "--no-skills": 0, "--no-prompt-templates": 0, "--no-context-files": 0, "--approve": 0}
# T3 loads its MCP servers and its permission gate as a JavaScript extension. Intra has no JavaScript,
# so this one argument of the recordings is overlooked: Pi gets neither here.
OURS_LACKS = {"--extension": 1}

MODEL = {"provider": "openrouter", "id": "test/model", "name": "Test model", "reasoning": True, "contextWindow": 200000}


def say(frame):
    print(json.dumps(frame), flush=True)


def without(args, skipped):
    kept, at = [], 0
    while at < len(args):
        if args[at] in skipped:
            at += 1 + skipped[args[at]]
        else:
            kept.append(args[at])
            at += 1
    return kept


def recorded_by_paseo(name, lines):
    """One turn that says what an extension said. A dialog waits for its answer, as Pi does."""
    with open(os.path.join(os.path.dirname(os.path.realpath(__file__)), "recordings", "paseo", name + ".json")) as file:
        recording = json.load(file)
    say({"type": "agent_start"})
    for frame in recording.get("events") or recording["frames"]:
        say(frame)
        if frame["type"] == "extension_ui_request":
            answered = next(lines)
            with open("answers.jsonl", "a") as file:
                file.write(json.dumps(answered) + "\n")
    say({"type": "agent_settled"})


def answer(sent, lines):
    kind = sent.get("type")
    data = {
        "get_state": {"model": MODEL, "thinkingLevel": "medium", "sessionFile": os.path.join(os.getcwd(), "session.jsonl")},
        "get_available_models": {"models": [MODEL]},
        "get_commands": {"commands": [{"name": "skill:tidy", "description": "Tidy up", "source": "skill"}]},
        "get_last_assistant_text": {"text": "A short title"},
    }.get(kind)
    say({"id": sent.get("id"), "type": "response", "command": kind, "success": True, **({"data": data} if data else {})})
    if kind == "prompt":
        message = sent.get("message", "")
        if message.startswith("paseo:"):
            recorded_by_paseo(message[len("paseo:"):], lines)
        else:
            say({"type": "agent_settled"})


def heard():
    for line in sys.stdin:
        yield json.loads(line)


def main():
    args = sys.argv[1:]
    play = None if "--no-session" in args else Play.at_folder(os.getcwd())
    if not play:
        lines = heard()
        for sent in lines:
            answer(sent, lines)
        return
    # The app's ids of its requests, by the recorded ones, and by command where T3 sent none.
    ids, unnamed = {}, {}

    def listen():
        for sent in heard():
            play.sent.put(sent)
        play.sent.put(None)

    def differs(recorded, sent):
        if recorded.get("type") == "process_start":
            recorded = {**recorded, "args": without(recorded["args"], {**RECORDER, **OURS_LACKS})}
            return unlike(recorded["args"], sent.get("args"), "the arguments")
        # A chat's title is the one recorded.ts starts it with, not the one of T3's test.
        skipped = {"id", "name"} if recorded.get("type") == "set_session_name" else {"id"}
        bare = {key: value for key, value in recorded.items() if key not in skipped}
        ours = {key: value for key, value in sent.items() if key not in skipped}
        why = unlike(play.ours(bare), ours) or unlike(ours, play.ours(bare))
        if not why and "id" in recorded:
            ids[recorded["id"]] = sent.get("id")
        elif not why:
            unnamed.setdefault(recorded.get("type"), []).append(sent.get("id"))
        return why

    def tell(frame):
        frame = play.ours(frame)
        if frame.get("type") == "response":
            # Pi gives a request's id back on its answer, whoever asked.
            if frame.get("id") in ids:
                frame["id"] = ids[frame["id"]]
            elif "id" not in frame and unnamed.get(frame.get("command")):
                frame["id"] = unnamed[frame["command"]].pop(0)
        say(frame)

    play.sent.put({"type": "process_start", "args": args})
    threading.Thread(target=listen, daemon=True).start()
    status = play.run(tell, differs)
    if status is None:
        # Over, or the app said something else: it waits to be ended.
        while play.sent.get() is not None:
            pass
    sys.exit(0)


main()
