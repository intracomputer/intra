#!/usr/bin/env python3 -I
"""A stand-in for the `claude` CLI that plays ADEMark's fixed sessions, so an app is measured and never the model, the
network or an account. A message such as `replay:hi` picks the session (<BENCH_SESSIONS>/hi.jsonl); its turns are said as the CLI
says them: whole at once where the session says so, else 16 letters every 50 ms, as ADEMark's own server paces them. What is not a
session's message is answered `ok`. BENCH_LOG gets the time (CLOCK_UPTIME_RAW, in ns) at which each run started and heard."""
import json
import os
import sys
import time
import uuid

SESSIONS, LOG = os.environ["BENCH_SESSIONS"], os.environ["BENCH_LOG"]


def note(what):
    with open(LOG, "a") as file:
        file.write(json.dumps({"t": time.clock_gettime_ns(time.CLOCK_UPTIME_RAW), "what": what, "pid": os.getpid()}) + "\n")


def say(frame):
    sys.stdout.write(json.dumps({**frame, "session_id": MINE, "uuid": str(uuid.uuid4())}) + "\n")
    sys.stdout.flush()


def named(*flags):
    for at, word in enumerate(sys.argv):
        for flag in flags:
            if word == flag:
                return sys.argv[at + 1]
            if word.startswith(flag + "="):
                return word.split("=", 1)[1]
    return None


MINE = named("--resume", "--session-id") or str(uuid.uuid4())
USAGE = {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 20000, "output_tokens": 20}


def turn(blocks, stop, paced, asked):
    msg = "msg_" + uuid.uuid4().hex
    about = {"parent_tool_use_id": None, "user_message_uuid": asked.get("uuid")}
    message = {"id": msg, "type": "message", "role": "assistant", "model": "claude-opus-5-6", "content": [], "stop_reason": None, "usage": USAGE}
    event = lambda e: say({"type": "stream_event", "event": e, "api_message_id": msg, **about})
    event({"type": "message_start", "message": message})
    for at, block in enumerate(blocks):
        text = block["type"] == "text"
        event({"type": "content_block_start", "index": at, "content_block": {"type": "text", "text": ""} if text else {**block, "input": {}}})
        words = block["text"] if text else json.dumps(block["input"])
        size = 16 if paced else max(1, len(words))
        due = time.monotonic()
        for i in range(0, len(words), size):
            part = words[i:i + size]
            event({"type": "content_block_delta", "index": at, "delta": {"type": "text_delta", "text": part} if text else {"type": "input_json_delta", "partial_json": part}})
            if paced:
                due += 0.05
                time.sleep(max(0, due - time.monotonic()))
        say({"type": "assistant", "message": {**message, "content": [block]}, **about})
        event({"type": "content_block_stop", "index": at})
    event({"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None}, "usage": USAGE})
    event({"type": "message_stop"})


def answer(asked):
    content = asked["message"]["content"]
    text = (content if isinstance(content, str) else "".join(b.get("text", "") for b in content)).strip()
    path = os.path.join(SESSIONS, text.removeprefix("replay:") + ".jsonl")
    head, turns = {"pacing": "none"}, [{"blocks": [{"type": "text", "text": "ok"}], "stop_reason": "end_turn"}]
    if text.startswith("replay:") and os.path.isfile(path):
        with open(path) as file:
            head, *turns = map(json.loads, file)
    began = time.time()
    say({"type": "system", "subtype": "init", "cwd": os.getcwd(), "tools": ["Bash", "Edit", "Read", "Write"], "mcp_servers": [], "model": "claude-opus-5-6",
         "permissionMode": "bypassPermissions", "claude_code_version": "2.1.357"})
    for one in turns:
        blocks = json.loads(json.dumps(one["blocks"]).replace(head.get("root", "\0"), os.getcwd()))
        turn(blocks, one["stop_reason"], head.get("pacing") != "none", asked)
        for block in blocks:
            if block["type"] == "tool_use":
                try:
                    with open(block["input"].get("file_path", "")) as file:
                        said = "".join(f"{n:6}\t{line}" for n, line in enumerate(file, 1))
                except OSError as error:
                    said = str(error)
                say({"type": "user", "parent_tool_use_id": None, "message": {"role": "user", "content": [{"type": "tool_result", "tool_use_id": block["id"], "content": said}]},
                     "tool_use_result": {"type": "text", "file": {"filePath": block["input"].get("file_path"), "content": said}}})
    ms = int((time.time() - began) * 1000)
    say({"type": "result", "subtype": "success", "is_error": False, "duration_ms": ms, "duration_api_ms": ms, "num_turns": len(turns), "result": "", "stop_reason": "end_turn",
         "total_cost_usd": 0, "usage": USAGE, "modelUsage": {}, "permission_denials": [], "terminal_reason": "completed"})


def main():
    if "--version" in sys.argv:
        return print("2.1.357 (Claude Code)")
    if sys.argv[1:3] == ["auth", "status"]:
        return print(json.dumps({"loggedIn": True}))
    if "--json-schema" in sys.argv:
        note("title")
        sys.stdin.read()
        return print(json.dumps([{"type": "result", "is_error": False, "structured_output": {"title": "A title", "needsRefinement": False}}]))
    note("start")
    for line in sys.stdin:
        asked = json.loads(line)
        if asked["type"] == "control_request":
            told = {"initialize": {"commands": [], "account": {"email": "me@example.com", "subscriptionType": "Claude Max"}},
                    "mcp_status": {"mcpServers": []}}.get(asked["request"]["subtype"], {})
            sys.stdout.write(json.dumps({"type": "control_response", "response": {"subtype": "success", "request_id": asked["request_id"], "response": told}}) + "\n")
            sys.stdout.flush()
        elif asked["type"] == "user":
            note("heard")
            answer(asked)


main()
