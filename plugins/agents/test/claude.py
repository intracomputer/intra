#!/usr/bin/env -S python3 -I
"""A stand-in for the `claude` CLI: it speaks the CLI's stream-json protocol and replays one of T3
Code's recorded sessions (CLAUDE_RECORDING), a turn for each message it is sent. With
CLAUDE_HANGS it takes the message, writes its pid to that file, says "On it" and nothing more until it is
interrupted. A recording of several runs of the CLI (record.py) goes on, when the CLI is resumed, with
what its resumed run said. Every id is new in each run of it, as the CLI's are. With CLAUDE_ACCOUNTS it is signed in where
its settings (.claude.json, in the home for its own folder) name an account. With CLAUDE_ASKS it asks before each tool it uses, and writes what it was told to that
file. With CLAUDE_TOOLS it starts each MCP server it was given and writes the names of their tools to that
file. With CLAUDE_SHELL it runs that in its shell, and writes what it said to that file with `.shell` after its name. With CLAUDE_LOG it writes there how each run of it was started, in which folder, the MCP servers it was given and each
model it was then told to use. A server whose command is not on this Mac fails, as it does in the CLI. Asked to name a chat, it answers CLAUDE_TITLE, or fails as a CLI over its limit does when that is empty. It
never reaches an account. In the folder of a play (replay.py) it plays that, whole and in order."""
import json
import os
import pwd
import re
import shutil
import subprocess
import sys
import threading
import time
import uuid

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import SEEN, Play, Replay, unlike  # noqa: E402


SAYING = threading.Lock()


def say(frame):
    with SAYING:
        sys.stdout.write(json.dumps(frame) + "\n")
        sys.stdout.flush()


def log(entry):
    if "CLAUDE_LOG" in os.environ:
        with open(os.environ["CLAUDE_LOG"], "a") as file:
            file.write(json.dumps(entry) + "\n")


RUN = uuid.uuid4()
SERVERS = {}
IDS = re.compile(r"\b[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\b|\b(?:msg|toolu)_\w+")


COMMANDS = [{"name": "compact", "description": "Clear history but keep a summary", "argumentHint": "[instructions]"},
            {"name": "review", "description": "Review a pull request", "argumentHint": "<number>"},
            {"name": "", "description": "No name", "argumentHint": ""}]


LIMITS = {"rate_limits_available": True, "rate_limits": {
    "five_hour": {"utilization": 25, "resets_at": "2026-12-22T17:00:00Z"},
    "seven_day": {"utilization": 60.5, "resets_at": None},
    "model_scoped": [{"display_name": "Opus", "utilization": 10, "resets_at": None}]}}


def fresh(found):
    """This run's own id for a recorded one: the CLI never says an id again."""
    old = found[0]
    new = uuid.uuid5(RUN, old)
    return str(new) if "_" not in old else f"{old.split('_')[0]}_{new.hex}"


def recording(path):
    """The recorded session, from where this run of the CLI goes on."""
    replay = Replay(path, lambda line: IDS.sub(fresh, line))
    for _ in range(resumes()):
        replay.hear(lambda frame: frame["type"] == "query.open" and frame.get("resume"))
    return replay


def resumes():
    """How often this session was resumed, this time too: kept in the CLI's folder, as its sessions are."""
    folder = os.environ.get("CLAUDE_CONFIG_DIR")
    if not folder or not any(word.split("=")[0] == "--resume" for word in sys.argv):
        return 0
    with open(os.path.join(folder, session() + ".resumed"), "a+") as file:
        file.write("x")
        return file.tell()


def account():
    if "CLAUDE_ACCOUNTS" not in os.environ:
        return {"loggedIn": True}
    folder = os.environ.get("CLAUDE_CONFIG_DIR") or os.environ["HOME"]
    try:
        with open(os.path.join(folder, ".claude.json")) as file:
            return {"loggedIn": True, "email": json.load(file)["email"], "subscriptionType": "max"}
    except (OSError, KeyError):
        return {"loggedIn": False}


def sign_in():
    """As `claude auth login`: its page is opened with $BROWSER and comes back by itself; the link it prints ends on a code instead.
    The person's answer on the page is the file `allows` in the home: who they are, or "no"."""
    folder = os.environ.get("CLAUDE_CONFIG_DIR") or os.environ["HOME"]
    page = "https://claude.ai/oauth/authorize?code=true&state=" + uuid.uuid4().hex
    print("Opening browser to sign in...\nIf the browser didn't open, visit: " + page, flush=True)
    subprocess.run([os.environ["BROWSER"], page + "&redirect_uri=http%3A%2F%2Flocalhost%3A62987%2Fcallback"], check=True)
    answer = os.path.join(os.environ["HOME"], "allows")
    while not os.path.exists(answer):
        time.sleep(0.02)
    with open(answer) as file:
        email = file.read()
    os.remove(answer)
    if email == "no":
        sys.exit("Login failed")
    with open(os.path.join(folder, ".claude.json"), "w") as file:
        json.dump({"email": email}, file)


def sign_out():
    os.remove(os.path.join(os.environ.get("CLAUDE_CONFIG_DIR") or os.environ["HOME"], ".claude.json"))


def session():
    flags = ("--session-id",) if "--fork-session" in sys.argv else ("--resume", "--session-id")
    return named(*flags) or "11111111-1111-4111-8111-111111111111"


def named(*flags):
    """The value of the first of these flags it was started with."""
    for flag in flags:
        for at, word in enumerate(sys.argv):
            if word == flag:
                return sys.argv[at + 1]
            if word.startswith(flag + "="):
                return word.split("=", 1)[1]
    return None


def fork(mine):
    """Starts this session as a copy of the one it is forked from, up to the message it is told."""
    kept = os.path.join(os.environ["CLAUDE_CONFIG_DIR"], "projects", "work")
    until = named("--resume-session-at")
    with open(os.path.join(kept, named("--resume") + ".jsonl")) as source, open(os.path.join(kept, mine + ".jsonl"), "w") as copy:
        for line in source:
            copy.write(line)
            if until and json.loads(line)["uuid"] == until:
                break


def keep(message, mine):
    """Adds a message to the session's transcript in the CLI's folder, as the CLI does; a fork is made from it."""
    folder = os.environ.get("CLAUDE_CONFIG_DIR")
    if not folder or message["type"] not in ("user", "assistant"):
        return
    kept = os.path.join(folder, "projects", "work", mine + ".jsonl")
    os.makedirs(os.path.dirname(kept), exist_ok=True)
    with open(kept, "a+") as file:
        file.seek(0)
        before = file.read().splitlines()
        file.write(json.dumps({
            "type": message["type"], "uuid": message.get("uuid") or str(uuid.uuid4()),
            "parentUuid": json.loads(before[-1])["uuid"] if before else None, "sessionId": mine,
            "isSidechain": False, "cwd": os.getcwd(), "timestamp": "2026-12-22T12:00:00.000Z",
            "message": message["message"]}) + "\n")


def started():
    """How each MCP server it was given started."""
    return [{"name": name, "status": "failed" if "command" in server and not shutil.which(server["command"]) else "connected"}
            for name, server in SERVERS.items()]


def offered(servers):
    """The tools of these MCP servers, as the CLI names them, and what each server says of itself."""
    names = []
    for name, server in servers.items():
        if not shutil.which(server.get("command", "")):
            continue
        asks = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18"}},
                {"jsonrpc": "2.0", "method": "notifications/initialized"},
                {"jsonrpc": "2.0", "id": 2, "method": "tools/list"}]
        told = subprocess.run([server["command"], *server["args"]], env={**os.environ, **server["env"]}, text=True,
                              input="".join(json.dumps(ask) + "\n" for ask in asks), stdout=subprocess.PIPE).stdout
        for line in told.splitlines():
            result = json.loads(line).get("result", {})
            names += [f"mcp__{name}__{tool['name']}" for tool in result.get("tools", [])]
            names += [f"{name}: {result['instructions']}"] if result.get("instructions") else []
    return names


def heard(tell=("interrupt", "stop_task")):
    """The next message; what the CLI is only told is answered on the way, and what it is to `tell` comes whole."""
    for line in sys.stdin:
        asked = json.loads(line)
        if asked["type"] != "control_request":
            return asked
        if asked["request"]["subtype"] == "mcp_set_servers":
            SERVERS.clear()
            SERVERS.update(asked["request"]["servers"])
            log({"servers": SERVERS})
        if asked["request"]["subtype"] == "mcp_set_servers" and "CLAUDE_TOOLS" in os.environ:
            with open(os.environ["CLAUDE_TOOLS"], "w") as file:
                file.write("\n".join(offered(asked["request"]["servers"])))
            if "CLAUDE_SHELL" in os.environ:
                with open(os.environ["CLAUDE_TOOLS"] + ".shell", "w") as file:
                    subprocess.run(["/bin/sh", "-c", os.environ["CLAUDE_SHELL"]], stdout=file, stderr=file)
        if asked["request"]["subtype"] == "set_model":
            log({"model": asked["request"].get("model")})
        told = {"initialize": {"commands": COMMANDS, "account": {"email": "me@example.com", "subscriptionType": "Claude Max"}},
                "get_usage": LIMITS, "mcp_status": {"mcpServers": started()}}.get(asked["request"]["subtype"], {})
        body = {"subtype": "success", "request_id": asked["request_id"], "response": told}
        say({"type": "control_response", "response": body})
        if asked["request"]["subtype"] in tell:
            return {**asked["request"], "type": asked["request"]["subtype"]}
    sys.exit()


def ask(tool):
    """Asks to use a tool, as the CLI does, and waits for the person's word."""
    request = {"subtype": "can_use_tool", "tool_name": tool["name"], "input": tool["input"], "tool_use_id": tool["id"]}
    say({"type": "control_request", "request_id": "ask-" + tool["id"], "request": request})
    told = heard()
    while told["type"] != "control_response":
        told = heard()
    with open(os.environ["CLAUDE_ASKS"], "a") as file:
        file.write(told["response"]["response"]["behavior"] + "\n")


def frames(replay):
    """What the CLI said to one message. Where it was stopped, it waits to be stopped again."""
    yield from replay.said()
    while (replay.expects() or {}).get("type") in ("query.interrupt", "query.stop_task"):
        stop = replay.hear(lambda _: True)["type"]
        while "query." + heard()["type"] != stop:
            pass
        yield from replay.said()


def printed(entries):
    """What each command of a recording printed, by its call."""
    found = {}
    for frame in (entry["frame"] for entry in entries if entry["type"] == "emit_inbound" and entry["frame"]["type"] == "user"):
        result, content = frame.get("tool_use_result"), (frame.get("message") or {}).get("content")
        if isinstance(result, dict) and isinstance(result.get("stdout"), str) and isinstance(content, list):
            for block in content:
                if block["type"] == "tool_result":
                    found[block["tool_use_id"]] = result["stdout"] + (result.get("stderr") or "")
    return found


def runs(task, texts, shown=lambda text: time.sleep(SEEN)):
    """Writes what a command prints to its file, as the CLI does, and gives the app the time to see it."""
    text = texts.get(task.get("tool_use_id"))
    if text is None or task.get("is_backgrounded") is not False or "CLAUDE_CODE_TMPDIR" not in os.environ:
        return say(task)
    tasks = os.path.join(os.environ["CLAUDE_CODE_TMPDIR"], f"claude-{os.getuid()}", "work", task["session_id"], "tasks")
    os.makedirs(tasks, exist_ok=True)
    with open(os.path.join(tasks, task["task_id"] + ".output"), "w") as file:
        file.write(text)
    say(task)
    shown(text)


def play(replay, asked, mine):
    texts = printed(replay.entries)
    for frame in frames(replay):
        if "session_id" in frame:
            frame["session_id"] = mine
        if "user_message_uuid" in frame and "uuid" in asked:
            frame["user_message_uuid"] = asked["uuid"]
        if "user_message_uuids" in frame and "uuid" in asked:
            frame["user_message_uuids"] = [asked["uuid"]]
        if frame.get("subtype") == "init":
            frame["mcp_servers"] = started()
        if frame.get("subtype") == "task_started" and frame.get("task_type") == "local_bash":
            runs(frame, texts)
        else:
            say(frame)
        keep(frame, mine)
        if "CLAUDE_ASKS" in os.environ and frame["type"] == "assistant":
            for block in frame["message"]["content"]:
                if block["type"] == "tool_use":
                    ask(block)


PERMISSION = {"suggestions": "permission_suggestions", "blockedPath": "blocked_path", "decisionReason": "decision_reason",
              "title": "title", "displayName": "display_name", "description": "description", "toolUseID": "tool_use_id",
              "agentID": "agent_id"}


class Held:
    """This run of the CLI in a play: T3 recorded at the Agent SDK, so each side is put in the SDK's words."""

    def __init__(self, play):
        self.play = play
        self.printed = printed(play.entries)

    def opened(self):
        opened = {"model": named("--model"), "permissionMode": named("--permission-mode"),
                  "resumeSessionAt": named("--resume-session-at")}
        kind = "resume" if named("--resume") and "--fork-session" not in sys.argv else "sessionId"
        return {"type": "query.open", "options": {**opened, kind: session()}}

    def listen(self):
        self.play.sent.put(self.opened())
        told = {"interrupt", "stop_task", "background_tasks", "set_model", "set_permission_mode", "apply_flag_settings"}
        try:
            while True:
                sent = heard(told)
                kind = sent["type"]
                if kind == "user":
                    self.play.sent.put({"type": "prompt.offer", "message": sent})
                elif kind == "control_response":
                    self.play.sent.put({"type": "permission.response", "result": sent["response"].get("response")})
                elif kind in told:
                    words = {"task_id": "taskId", "tool_use_id": "toolUseId"}
                    self.play.sent.put({"type": "query." + kind, **{words.get(k, k): v for k, v in sent.items() if k not in ("type", "subtype")}})
        except SystemExit:
            self.play.sent.put(None)

    def differs(self, recorded, sent):
        own, kind = self.play.own, recorded["type"]
        if kind == "session.fork" and sent["type"] == "query.open" and "--fork-session" in sys.argv:
            # The CLI forks as it opens; the SDK did it before, in a call of its own.
            self.play.sent.queue.appendleft(self.opened())
            return unlike([self.play.ours(recorded["sessionId"]), recorded["options"].get("upToMessageId")],
                          [named("--resume"), named("--resume-session-at")], "the session it forks")
        if kind == "query.open" and sent["type"] == kind:
            options = dict(recorded["options"])
            if "--fork-session" in sys.argv:
                options.update(sessionId=options.pop("resume"), resumeSessionAt=named("--resume-session-at"))
            if "sessionId" in options and "sessionId" in sent["options"]:
                own.setdefault(options["sessionId"], sent["options"]["sessionId"])
            keys = ["model", "sessionId", "resume", "resumeSessionAt", *(["permissionMode"] if self.play.asked["permission"] else [])]
            return unlike(self.play.ours({key: options.get(key) for key in keys}), sent["options"], "options") or self.extra(options, sent, keys)
        if kind == "prompt.offer" and sent["type"] == kind:
            if "uuid" in recorded["message"]:
                own[recorded["message"]["uuid"]] = sent["message"].get("uuid", "")
            said = [words if isinstance(words, str) else "".join(part.get("text", "") for part in words)
                    for words in (recorded["message"]["message"]["content"], sent["message"]["message"]["content"])]
            return unlike(*said, "the prompt")
        return unlike(self.play.ours(recorded), sent)

    @staticmethod
    def extra(options, sent, keys):
        more = [key for key in keys if sent["options"].get(key) is not None and options.get(key) is None]
        return f"it was opened with {more}, which was not recorded" if more else None

    def say(self, frame):
        frame = self.play.ours(frame)
        if frame["type"] == "session.forked":
            self.play.own[frame["sessionId"]] = session()
        elif frame["type"] == "permission.request":
            asked = {PERMISSION[key]: value for key, value in frame["options"].items()}
            say({"type": "control_request", "request_id": "ask-" + asked["tool_use_id"],
                 "request": {"subtype": "can_use_tool", "tool_name": frame["toolName"], "input": frame["input"], **asked}})
        elif frame.get("subtype") == "task_started" and frame.get("task_type") == "local_bash":
            runs(frame, self.printed, self.play.shown)
        else:
            say(frame)

    def run(self):
        # The CLI keeps each conversation in its folder: one that is not there can't be resumed.
        kept = os.path.join(os.environ["CLAUDE_CONFIG_DIR"], "projects", "work", session() + ".jsonl")
        os.makedirs(os.path.dirname(kept), exist_ok=True)
        open(kept, "a").close()
        threading.Thread(target=self.listen, daemon=True).start()
        # T3 asks the SDK for what an agent wrote; the app reads the CLI's own files.
        ended = self.play.run(self.say, self.differs, lambda entry: entry["frame"]["type"].startswith("subagent.lookup"))
        sys.exit(0 if ended in ("success", None) else 1)


def name():
    """One answer in the shape asked for, as `claude -p --output-format json` gives it."""
    log({"argv": sys.argv[1:], "asked": sys.stdin.read()})
    title = os.environ.get("CLAUDE_TITLE", "A clearer title")
    if not title:
        print(json.dumps([{"type": "result", "is_error": True, "result": "You've hit your usage limit"}]))
        sys.exit(1)
    print(json.dumps([{"type": "system"}, {"type": "result", "is_error": False,
                                           "structured_output": {"title": title, "needsRefinement": False}}]))


def stay_out():
    """Never runs in a real Claude folder: a test that inherits the shell's would write its chats there."""
    folder = os.environ.get("CLAUDE_CONFIG_DIR")
    home = os.path.realpath(pwd.getpwuid(os.getuid()).pw_dir)
    if folder and os.path.realpath(folder).startswith(home + os.sep):
        sys.exit(f"the stand-in does not run in {folder}: set CLAUDE_CONFIG_DIR to a folder of the test")


def main():
    stay_out()
    if "--version" in sys.argv:
        print("2.1.354 (Claude Code)")
        return
    if sys.argv[1:3] == ["auth", "status"]:
        print(json.dumps(account()))
        return
    if sys.argv[1:3] == ["auth", "login"]:
        return sign_in()
    if sys.argv[1:3] == ["auth", "logout"]:
        return sign_out()
    if "--json-schema" in sys.argv:
        name()
        return
    log({"argv": sys.argv[1:], "folder": os.environ.get("CLAUDE_CONFIG_DIR", "")})
    held = Play.at_folder(os.getcwd())
    if held:
        return Held(held).run()
    replay = recording(os.environ["CLAUDE_RECORDING"])
    mine = session()
    if "--fork-session" in sys.argv:
        fork(mine)
    while True:
        asked = heard()
        if asked["type"] == "interrupt":
            say({"type": "result", "subtype": "error_during_execution", "is_error": True, "session_id": mine,
                 "terminal_reason": "aborted_streaming", "duration_ms": 1, "duration_api_ms": 1, "num_turns": 1,
                 "total_cost_usd": 0, "usage": {}, "permission_denials": [], "errors": []})
        elif asked["type"] == "user" and "CLAUDE_HANGS" in os.environ:
            with open(os.environ["CLAUDE_HANGS"], "w") as pid:
                pid.write(str(os.getpid()))
            say({"type": "assistant", "uuid": str(uuid.uuid4()), "session_id": mine, "parent_tool_use_id": None, "message": {
                "id": "msg_" + uuid.uuid4().hex, "type": "message", "role": "assistant", "model": "claude-sonnet-4-6",
                "content": [{"type": "text", "text": "On it"}], "stop_reason": None, "usage": {}}})
        elif asked["type"] == "user" and replay.hear(lambda frame: frame["type"] == "prompt.offer"):
            log({"user": True})
            keep(asked, mine)
            play(replay, asked, mine)


main()
