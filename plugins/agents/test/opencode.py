#!/usr/bin/env python3
"""A stand-in for OpenCode 2's CLI: `--version`, and `serve --stdio` with the HTTP and event
routes the adapter speaks. Each prompt plays the turn its words name, in the shapes the real CLI
(2.6.6) sent in recordings/opencode_chat.ndjson. No model, no account.

A folder's opencode.json counts for its `disabled_providers` and its `model`.

A chat in the folder of a play (replay.py) gets that one, whole and in order.

OPENCODE_FAKE_RECORDING  a recording (record.py) to replay in place of that
OPENCODE_FAKE_VERSION  what `--version` answers (2.6.6)
OPENCODE_FAKE_EMPTY    no provider is connected
OPENCODE_FAKE_OLD_LIST  it starts with a model that is gone, and drops it a moment after someone listens
OPENCODE_FAKE_LATE_LIST  it lists test/new-model two seconds after its start, and refuses a message for it before
OPENCODE_FAKE_APP_ASKS  it asks before it runs what an MCP server's app calls
OPENCODE_FAKE_SIGN_IN  how its account's page ends: done | failed; unset, it waits
OPENCODE_FAKE_LOG      a file that gets one JSON line for the server's start and each request
"""

import base64
import glob
import json
import os
import queue
import re
import shutil
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qsl, unquote, urlsplit

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from replay import SEEN, Play, Replay, unlike  # noqa: E402

VERSION = os.environ.get("OPENCODE_FAKE_VERSION", "2.6.6")
LOG = os.environ.get("OPENCODE_FAKE_LOG", "")
PASSWORD = os.environ.get("OPENCODE_PASSWORD", "")
TOKENS = {"input": 10, "output": 5, "reasoning": 0, "cache": {"read": 0, "write": 0}}
MODEL = {"id": "test-model", "providerID": "test"}
STARTED = time.monotonic()
NEW_MODEL = {"providerID": "test", "id": "new-model", "name": "New Model", "variants": []}


def new_models():
    return [NEW_MODEL] if "OPENCODE_FAKE_LATE_LIST" in os.environ and time.monotonic() - STARTED > 2 else []


def settings_in(folder):
    try:
        with open(os.path.join(folder, "opencode.json")) as file:
            return json.load(file)
    except OSError:
        return {}


OLD_LIST = [{"providerID": "test", "id": "gone-model", "name": "A Gone Model", "variants": []}] if "OPENCODE_FAKE_OLD_LIST" in os.environ else []
LOCK = threading.Lock()
SUBSCRIBERS = []
WAITING = {}
SERVERS = []
CONFIGS = {}
STOPPED = set()
ACTIVE = set()
PERMISSIONS = {}
FORMS = {}
SESSIONS = {}
REPLIES = {}
# Its account's page: how often it was asked for, and whether somebody connected one.
ACCOUNT = {"asked": 0, "connected": False}
SIGN_IN = "/api/integration/opencode/connect/oauth"
# What each session holds: the prompts, by their ids.
SAID = {}


def log(**entry):
    if LOG:
        with LOCK, open(LOG, "a") as file:
            file.write(json.dumps(entry) + "\n")


def emit(kind, sessionID, **data):
    session = data["sessionID"] = sessionID
    if kind == "session.execution.started":
        ACTIVE.add(session)
    elif kind.startswith("session.execution."):
        ACTIVE.discard(session)
    broadcast({"type": kind, "data": data})


def broadcast(event):
    frame = ("data: %s\n\n" % json.dumps(event)).encode()
    with LOCK:
        for stream in list(SUBSCRIBERS):
            try:
                stream.write(frame)
                stream.flush()
            except OSError:
                SUBSCRIBERS.remove(stream)


def wait_for(name, session):
    WAITING.setdefault((name, session), threading.Event()).wait(60)


def release(name, session):
    WAITING.setdefault((name, session), threading.Event()).set()


class Turn:
    def __init__(self, session):
        self.session = session
        self.message = "msg_%d" % time.time_ns()
        self.calls = 0
        self.asks = 0

    def __enter__(self):
        emit("session.execution.started", self.session)
        self.step("started", agent="build", model=MODEL, started=int(time.time() * 1000))
        self.step("first-token")
        return self

    def __exit__(self, *failed):
        if self.session in STOPPED:
            STOPPED.discard(self.session)
            return
        self.step("streamed")
        self.step("ended", finish="stop", rawFinish="stop", tokens=TOKENS, cost=0)
        emit("session.usage.updated", self.session, cost=0, tokens=TOKENS)
        emit("session.execution.succeeded", self.session)

    def step(self, kind, **data):
        emit("session.step." + kind, self.session, assistantMessageID=self.message, **data)

    def block(self, kind, text, ordinal):
        at = {"assistantMessageID": self.message, "ordinal": ordinal}
        emit("session.%s.started" % kind, self.session, **at)
        for piece in text.split(" "):
            emit("session.%s.delta" % kind, self.session, delta=piece + " ", **at)
        emit("session.%s.ended" % kind, self.session, text=text, **at)

    def say(self, text, ordinal=0):
        self.block("text", text, ordinal)

    def think(self, text):
        self.block("reasoning", text, 0)

    def call(self, name, given):
        self.calls += 1
        at = {"assistantMessageID": self.message, "id": "call_%s_%d" % (self.message, self.calls)}
        emit("session.tool.input.started", self.session, name=name, **at)
        emit("session.tool.input.ended", self.session, text=json.dumps(given), **at)
        emit("session.tool.called", self.session, input=given, executed=False, **at)
        return at

    def done(self, at, output, files=(), **metadata):
        emit("session.tool.success", self.session, content=[{"type": "text", "text": output}, *files],
             metadata=metadata, executed=False, **at)

    def tool(self, name, given, output, **metadata):
        self.done(self.call(name, given), output, **metadata)

    def allowed(self, at, action, resource, save, **more):
        """Asks first where the session's rules say so; a refusal fails the call."""
        rules = SESSIONS.get(self.session, {}).get("permissions", [])
        if not any(rule["action"] == action and rule["effect"] == "ask" for rule in rules):
            return True
        self.asks += 1
        ask = dict(more, id="per_%s_%d" % (self.message, self.asks), sessionID=self.session, action=action,
                   resources=[resource], save=[save],
                   source={"type": "tool", "messageID": self.message, "id": at["id"]})
        PERMISSIONS.setdefault(self.session, {})[ask["id"]] = ask
        emit("permission.asked", self.session, **{key: value for key, value in ask.items() if key != "sessionID"})
        wait_for(("permission", ask["id"]), self.session)
        if REPLIES.get(ask["id"]) != "reject":
            return True
        emit("session.tool.failed", self.session, executed=False,
             error={"type": "permission.rejected", "message": "The user declined this request."}, **at)
        return False


# What each shell printed so far.
PRINTED = {}


def command(turn):
    at = turn.call("shell", {"command": "echo TOOL_OK"})
    if turn.allowed(at, "shell", "echo TOOL_OK", "echo *"):
        emit("session.tool.progress", turn.session, metadata={"shellID": "sh_" + at["id"]}, **at)
        turn.done(at, "TOOL_OK\n", status="completed", truncated=False, exit=0)


def leave(turn, ends):
    """A command that moves to the background, and may end a moment after the turn."""
    at = turn.call("shell", {"command": "make"})
    shell = "sh_" + at["id"]
    PRINTED[shell] = "one\n"
    emit("session.tool.progress", turn.session, metadata={"shellID": shell}, **at)
    time.sleep(0.5)
    turn.done(at, "Command moved to the background. DO NOT poll.", status="running", truncated=False, shellID=shell, pid=1)
    if ends:
        threading.Thread(target=report, args=(turn.session, shell), daemon=True).start()


def report(session, shell):
    time.sleep(1.5)
    said = '<background-result kind="shell" id="%s" state="completed" command="make">\none\ntwo\n</background-result>' % shell
    about = {"source": "shell", "shellID": shell, "state": "completed", "exit": 0}
    emit("session.inbox.enqueued", session, inboxID="msg_" + shell, item={"type": "synthetic", "payload": {"text": said, "description": "make", "metadata": about}})
    with Turn(session) as turn:
        emit("session.inbox.delivered", session, inboxID="msg_" + shell)
        turn.say("The command is done.")


def pictures(turn):
    """One picture, and what a tool may call one: an SVG by its name, and one named a PNG."""
    dot = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
    page = b'<svg xmlns="http://www.w3.org/2000/svg"/>'
    files = [{"type": "file", "mime": mime, "uri": "data:%s;base64,%s" % (mime, base64.b64encode(data).decode())}
             for mime, data in (("image/png", dot), ("image/svg+xml", page), ("image/png", page))]
    turn.done(turn.call("docs_draw", {}), "Drawn.", files)


def write(turn):
    path = os.path.join(folder_of(turn.session), "hello.txt")
    at = turn.call("write", {"path": path, "content": "hello"})
    patch = ("Index: hello.txt\n%s\n--- hello.txt\n+++ hello.txt\n@@ -0,0 +1,1 @@\n+hello\n"
             "\\ No newline at end of file\n" % ("=" * 67))
    change = {"file": "hello.txt", "patch": patch, "status": "added", "additions": 1, "deletions": 0}
    if turn.allowed(at, "edit", "hello.txt", "*", metadata={"files": [change]}):
        with open(path, "w") as file:
            file.write("hello")
        turn.done(at, "Created file successfully: hello.txt", truncated=False)


def started(name):
    """How an MCP server it was given started: one whose command is not on this Mac fails, as in the CLI."""
    command = CONFIGS.get(name, {}).get("command")
    if command and not shutil.which(command[0]):
        return {"name": name, "status": {"status": "failed", "error": "no such command"}}
    return {"name": name, "status": {"status": "connected"}}


class McpServer:
    """An MCP server it was given, over its stdio, for as long as it runs."""

    OPEN = {}

    @classmethod
    def named(cls, name):
        with LOCK:
            if name not in cls.OPEN and name in CONFIGS:
                cls.OPEN[name] = cls(CONFIGS[name])
            return cls.OPEN.get(name)

    def __init__(self, config):
        self.lock = threading.Lock()
        self.process = subprocess.Popen(config["command"], env={**os.environ, **config["environment"]}, text=True,
                                        stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        self.told = self.ask("initialize", {"protocolVersion": "2025-06-18"})
        self.tools = {tool["name"]: tool for tool in self.ask("tools/list", {})["tools"]}

    def ask(self, method, params):
        with self.lock:
            self.process.stdin.write(json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}) + "\n")
            self.process.stdin.flush()
            while True:
                told = json.loads(self.process.stdout.readline())
                if "id" in told:
                    return told.get("result")

    def shows(self, name):
        return self.tools[name].get("_meta", {}).get("ui", {})


def use(turn, steps):
    """Runs [[tool, input], ...] on the newest MCP server given. One that has an app is run from a script, as the CLI does."""
    server = McpServer.named(SERVERS[-1])
    log(instructions=server.told.get("instructions"), tools=list(server.tools))
    for name, given in steps:
        page = server.shows(name).get("resourceUri") if "mcp_apps" in os.environ.get("OPENCODE_FLAGS", "") else None
        at = turn.call(*(("execute", {"code": "return await tools[%r].%s()" % (SERVERS[-1], name)}) if page else (SERVERS[-1] + "_" + name, given)))
        told = server.ask("tools/call", {"name": name, "arguments": given})
        said = told["content"][0]["text"]
        app = {"server": SERVERS[-1], "resourceUri": page, **{key: told[key] for key in ("content", "structuredContent") if key in told}}
        run = {"tool": SERVERS[-1] + "." + name, "status": "completed", "input": given, "metadata": {"mcpApp": app}}
        turn.done(at, said, **({"toolCalls": [run], "truncated": False} if page else {}))


def for_app(name, route, body):
    """What an app asks of its server, as (status, body)."""
    server = McpServer.named(name)
    if route == "resource":
        found = server and server.ask("resources/read", {"uri": body["uri"]})
        return (200, {"data": {"server": name, **found}}) if found else (403, {"_tag": "ForbiddenError", "message": "%s has no %s" % (name, body["uri"])})
    if not server or "app" not in (server.shows(body["name"]).get("visibility", ["app"]) if body["name"] in server.tools else []):
        return 403, {"_tag": "ForbiddenError", "message": "MCP server \"%s\" has no tool \"%s\" its app can call" % (name, body["name"])}
    if "OPENCODE_FAKE_APP_ASKS" in os.environ:
        ask, session = "per_app_%d" % time.time_ns(), body["sessionID"]
        emit("permission.asked", session, id=ask, action=name + "_" + body["name"], resources=["*"], save=["*"], metadata={"input": body["arguments"], "app": True})
        wait_for(("permission", ask), session)
        if REPLIES.get(ask) == "reject":
            return 200, {"data": {"isError": True, "content": [{"type": "text", "text": "The user declined this request."}]}}
    return 200, {"data": {"isError": False, **server.ask("tools/call", {"name": body["name"], "arguments": body["arguments"]})}}


def play(session, text):
    with Turn(session) as turn:
        if "User message:" in text or "Thread contents:" in text:
            turn.say('{"title": "Named by OpenCode", "needsRefinement": false}')
            return
        if text.startswith("use "):
            use(turn, json.loads(text[4:]))
            turn.say("Done.")
            return
        if "think" in text:
            turn.think("Let me look first.")
        if "command" in text:
            command(turn)
        if "leave" in text:
            leave(turn, ends="wait" not in text)
        if "edit" in text:
            write(turn)
        if "picture" in text:
            pictures(turn)
        if "mcp" in text:
            turn.tool("docs_lookup", {"query": "rune"}, "Found it.")
        if "browser" in text:
            turn.tool(SERVERS[-1] + "_browser_run", {"script": "await open('https://example.com')"}, "Opened.")
        if "question" in text:
            form = {"id": "form_1", "sessionID": session, "fields": [
                {"key": "colour", "type": "string", "title": "Colour", "description": "Which colour?",
                 "options": [{"label": "Red", "value": "red"}, {"label": "Blue", "value": "blue"}]}]}
            FORMS[session] = form
            with LOCK:
                frame = ("data: %s\n\n" % json.dumps({"type": "form.created", "data": {"form": form}})).encode()
                for stream in SUBSCRIBERS:
                    stream.write(frame)
                    stream.flush()
            wait_for("form", session)
        if "wait" in text:
            turn.say("Waiting.")
            wait_for("steer", session)
            # The next one waits for its own.
            WAITING.pop(("steer", session), None)
        turn.say(text if text.startswith("Reviewed ") else "Hello from OpenCode.", 1)


def admit(session, inbox, kind, payload):
    emit("session.inbox.enqueued", session, inboxID=inbox, item={"type": kind, "payload": payload, "delivery": "steer"})
    emit("session.inbox.delivered", session, inboxID=inbox)


class Recorded:
    """One session of the recording, under the ids, folder and file of this run."""

    def __init__(self, path):
        self.replay = Replay(path)
        self.lock = threading.Lock()
        # What each shell had printed at each look, by the cursor it was looked at from.
        self.printed = {}
        self.own = {}
        self.writes = {}

    def heard(self, session, kind, body):
        with self.lock:
            said = body.get("text") if kind == "prompt" else body.get("decision")
            frame = self.replay.hear(lambda frame: frame["type"] == kind and said in (frame["body"].get("text"), frame["body"].get("decision")))
            if frame is None:
                return
            self.own.update({frame["session"]: session, "/work/": os.path.join(folder_of(session), "")})
            if kind == "prompt":
                self.own[frame["body"]["id"]] = body["id"]
            for event in self.replay.said():
                self.say(session, event)

    def say(self, session, event):
        text = json.dumps(event)
        for recorded, own in self.own.items():
            text = text.replace(recorded, own)
        if SERVERS:
            # The app names a chat's servers after the chat.
            text = re.sub(r"t3u-[0-9a-f]{8}-", SERVERS[-1][:13], text)
        kind, data = json.loads(text).values()
        if kind == "shell.output":
            page = data["page"].get("data", data["page"])
            self.printed.setdefault(data["shell"], []).append(page)
            return time.sleep(SEEN if page.get("output") else 0)
        if kind == "permission.asked":
            PERMISSIONS.setdefault(session, {})[data["id"]] = data
        elif kind == "session.tool.called" and "content" in data["input"]:
            self.writes[data["id"]] = data["input"]
        elif kind == "session.tool.success" and data["id"] in self.writes:
            with open(self.writes[data["id"]]["path"], "w") as file:
                file.write(self.writes[data["id"]]["content"])
        emit(kind, **data)


# What T3 calls each request in its recordings, by method and path; what a path names goes with the body.
OPERATIONS = [(method, re.compile("/api/" + path), name) for method, path, name in (
    ("GET", "model", "model.list"), ("GET", "agent", "agent.list"), ("GET", "command", "command.list"),
    ("GET", "skill", "skill.list"), ("GET", "session/active", "session.active"), ("POST", "session", "session.create"),
    ("PUT", "experimental/session/(?P<sessionID>[^/]+)/instructions/entries/(?P<key>[^/]+)", "session.instructions.entry.put"),
    ("GET", "session/(?P<sessionID>[^/]+)", "session.get"), ("PATCH", "session/(?P<sessionID>[^/]+)", "session.update"),
    ("GET", "session/(?P<sessionID>[^/]+)/message", "message.list"),
    ("GET", "session/(?P<sessionID>[^/]+)/permission", "permission.list"),
    ("GET", "session/(?P<sessionID>[^/]+)/form", "session.form.list"),
    ("POST", "session/(?P<sessionID>[^/]+)/permission/(?P<requestID>[^/]+)/reply", "permission.reply"),
    ("POST", "session/(?P<sessionID>[^/]+)/form/(?P<formID>[^/]+)/reply", "session.form.reply"),
    ("POST", "session/(?P<sessionID>[^/]+)/(?P<call>[^/]+)", "session."),
)]


class Held:
    """A session of this server in a play. What the app looks up on the way is no part of the conversation."""

    LOOKED_UP = {"event.subscribe", "model.list", "agent.list", "command.list", "skill.list", "session.active", "session.get",
                 "session.update", "session.instructions.entry.put", "message.list", "permission.list", "session.form.list"}
    LISTS = {"model.list", "agent.list", "command.list", "skill.list"}
    OPEN = {}

    @classmethod
    def of(cls, play):
        with LOCK:
            if play and play.name not in cls.OPEN:
                cls.OPEN[play.name] = cls(play)
            return cls.OPEN[play.name] if play else None

    @classmethod
    def asked(cls, method, url, body):
        """The answer to a request, as (status, body), and for one the play waits with, what to set once it is written;
        None when it is about no play."""
        path = unquote(url.path)
        found = next(((name, match) for verb, shape, name in OPERATIONS if verb == method and (match := shape.fullmatch(path))), None)
        if not Play.FOLDER or not found:
            return None
        named = found[1].groupdict()
        kind = found[0] + named.pop("call", "")
        given = {**named, **dict(parse_qsl(url.query)), **{k: v for k, v in (body or {}).items() if v is not None}}
        if kind in cls.LISTS:
            return 200, {"data": cls.recorded_lists(kind)}
        if kind == "session.active":
            return 200, {"data": {key: value for held in list(cls.OPEN.values()) for key, value in held.recorded(kind, {"data": {}})["data"].items()}}
        if kind == "session.create":
            held = cls.of(Play.at_folder(given["location"]["directory"]))
        else:
            held = next((one for one in list(cls.OPEN.values()) if given["sessionID"] in one.text), None) or cls.of(Play.that_knows(given["sessionID"]))
        return held.answer(kind, given) if held else None

    @staticmethod
    def recorded_lists(kind):
        """What any recording has: the app looks these up before there is a chat."""
        found = {}
        for path in sorted(glob.glob(os.path.join(os.path.dirname(os.path.realpath(__file__)), "recordings/t3code/opencode2_*/*.ndjson"))):
            for entry in Replay(path).entries:
                frame = entry["frame"]
                if frame.get("type") == "sdk.response" and frame["operation"] == kind:
                    for one in frame["data"]["data"]:
                        found.setdefault((one.get("providerID"), one.get("id", one.get("name"))), one)
        return list(found.values())

    def __init__(self, play):
        self.play = play
        self.text = json.dumps(play.entries)
        self.waiting = {}
        self.folder = play.asked["folder"]
        threading.Thread(target=self.run, daemon=True).start()

    def run(self):
        self.play.run(self.say, self.differs, self.aside)
        if self.play.at < len(self.play.entries) and self.play.entries[self.play.at - 1]["type"] == "runtime_exit":
            os._exit(0)

    def recorded(self, kind, otherwise):
        return next((entry["frame"]["data"] for entry in self.play.entries if entry["type"] == "emit_inbound"
                     and entry["frame"]["type"] == "sdk.response" and entry["frame"]["operation"] == kind), otherwise)

    def aside(self, entry):
        frame = entry["frame"]
        return frame.get("operation", frame["type"]) in self.LOOKED_UP or frame.get("event", {}).get("type") == "server.connected"

    def answer(self, kind, given):
        if kind in ("session.get", "session.update"):
            made = self.recorded("session.create", {"data": {}})["data"]
            return 200, self.here({"data": {**made, "id": given["sessionID"]}})
        if kind in self.LOOKED_UP:
            return self.whole(self.here(self.recorded(kind, None if kind.endswith("put") else {"data": []})))
        answer, told = queue.Queue(), threading.Event()
        self.play.sent.put({"type": kind, "input": given, "answer": answer, "told": told})
        return *self.whole(answer.get()), told

    @staticmethod
    def whole(data):
        if data is None:
            return 204, None
        return (data["status"], data["body"]) if isinstance(data, dict) and set(data) == {"status", "body"} else (200, data)

    def differs(self, recorded, sent):
        self.waiting.setdefault(sent["type"], []).append(sent)
        if "id" in recorded.get("input", {}) and sent["type"] == "session.prompt":
            self.play.own[recorded["input"]["id"]] = sent["input"].get("id", "")
        return unlike(self.here(recorded), {"type": sent["type"], "input": sent["input"]})

    def here(self, frame):
        return json.loads(json.dumps(self.play.ours(frame)).replace("<work>", self.folder))

    def say(self, frame):
        if frame["type"] == "sdk.event":
            return broadcast(self.here(frame["event"]))
        sent = self.waiting[frame["operation"]].pop(0)
        if frame["operation"] == "session.prompt" and "id" in sent["input"] and "data" in frame["data"]:
            self.play.own[frame["data"]["data"]["id"]] = sent["input"]["id"]
        sent["answer"].put(self.here(frame["data"]))
        # What was recorded after it comes after it, the server's end too: else that end overtook the answer on a busy Mac.
        sent["told"].wait()


RECORDED = Recorded(os.environ["OPENCODE_FAKE_RECORDING"]) if "OPENCODE_FAKE_RECORDING" in os.environ else None


def folder_of(session):
    return SESSIONS.get(session, {}).get("location", {"directory": os.getcwd()})["directory"]


def session_of(session):
    kept = SESSIONS.get(session, {})
    return {"id": session, "model": dict(MODEL, variant="default"), "agent": "build", "title": "turn",
            "permissions": kept.get("permissions", []), "location": {"directory": folder_of(session)}}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def reply(self, data, status=200):
        body = json.dumps({"data": data}).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def handle_one(self, method):
        path = unquote(self.path.split("?")[0])
        length = int(self.headers.get("content-length") or 0)
        body = json.loads(self.rfile.read(length) or b"null") if length else None
        expected = "Basic " + base64.b64encode(("opencode:" + PASSWORD).encode()).decode()
        if self.headers.get("authorization") != expected:
            return self.reply({}, 401)
        if path == "/api/event":
            return self.events()
        log(method=method, path=path, body=body)
        if path == "/api/info":
            return self.reply_bare({"version": VERSION, "pid": os.getpid()})
        played = Held.asked(method, urlsplit(self.path), body)
        if played:
            status, answer, *told = played
            try:
                return self.reply_bare(answer, status)
            finally:
                for one in told:
                    one.set()
        empty = bool(os.environ.get("OPENCODE_FAKE_EMPTY")) and not ACCOUNT["connected"]
        if path.startswith(SIGN_IN):
            return self.sign_in(method, path, body)
        settings = settings_in(dict(parse_qsl(urlsplit(self.path).query)).get("location[directory]", ""))
        if path == "/api/model":
            return self.reply([] if empty or "test" in settings.get("disabled_providers", []) else OLD_LIST + new_models() + [
                dict(MODEL, name="Test Model", limit={"context": 100000}, variants=[{"id": "low"}, {"id": "high"}]),
                {"providerID": "test", "id": "old-model", "name": "Old Model", "variants": [], "status": "deprecated"},
            ])
        if path == "/api/provider" and Play.FOLDER:
            return self.reply([{"id": name, "name": name} for name in sorted({one["providerID"] for one in Held.recorded_lists("model.list")})])
        if path == "/api/provider":
            return self.reply([] if empty else [{"id": "test", "name": "Test Provider"}])
        if path == "/api/agent":
            return self.reply([{"id": "build", "permissions": []}, {"id": "plan", "permissions": []}])
        if path == "/api/command":
            return self.reply([{"name": "review", "description": "Review the changes"}])
        if path == "/api/skill":
            return self.reply([{"id": "deploy", "name": "deploy", "description": "Ship it",
                                "path": "/skills/deploy/SKILL.md", "content": ""}])
        if path == "/api/mcp":
            return self.reply([started(name) for name in ["docs", *SERVERS]])
        if path == "/api/model/default":
            return self.reply(dict(zip(("providerID", "id"), settings["model"].split("/"))) if "model" in settings else MODEL)
        if path == "/api/session/active":
            return self.reply({session: {"sessionID": session} for session in ACTIVE})
        if path.startswith("/api/experimental/mcp/") and "/app/" in path:
            name, _, route = path.split("/")[4:]
            told = for_app(name, route, body)
            return self.reply_bare(told[1], told[0])
        if path.startswith("/api/experimental/mcp/") and method == "PUT":
            SERVERS.append(path.rsplit("/", 1)[1])
            CONFIGS[SERVERS[-1]] = body["config"]
        parts = path.split("/")[2:]
        if RECORDED and parts[:1] == ["shell"] and parts[-1] == "output":
            cursor = int(dict(parse_qsl(urlsplit(self.path).query)).get("cursor", 0))
            pages = [page for page in RECORDED.printed.get(parts[1], []) if page.get("cursor", 0) > cursor]
            return self.reply(pages[0] if pages else {"output": "", "cursor": cursor, "size": cursor})
        if parts[:1] == ["shell"] and parts[-1] == "output" and parts[1] in PRINTED:
            cursor = int(dict(parse_qsl(urlsplit(self.path).query)).get("cursor", 0))
            said = PRINTED[parts[1]]
            return self.reply({"output": said[cursor:], "cursor": len(said), "size": len(said)})
        if parts[:1] != ["session"]:
            return self.reply([])
        if len(parts) == 1:
            made = "ses_%d" % time.time_ns()
            SESSIONS[made] = body
            return self.reply(session_of(made))
        session, rest = parts[1], parts[2:]
        if not rest:
            if method == "PATCH":
                SESSIONS.setdefault(session, {}).update(body)
            return self.reply(session_of(session))
        if RECORDED and method == "POST" and rest[-1] in ("prompt", "reply", "interrupt", "synthetic"):
            PERMISSIONS.get(session, {}).pop(rest[1] if rest[0] == "permission" else "", None)
            self.reply({"id": body.get("id"), "type": "user"} if rest == ["prompt"] else {})
            return RECORDED.heard(session, rest[-1], body or {})
        if rest == ["prompt"]:
            if SESSIONS.get(session, {}).get("model", {}).get("id") == NEW_MODEL["id"] and not new_models():
                return self.reply({"message": "Model unavailable: test/new-model"}, 400)
            self.reply({"id": body.get("id"), "type": "user"})
            if body.get("delivery") == "steer":
                admit(session, body.get("id"), "user", body)
                release("steer", session)
            else:
                SAID.setdefault(session, []).append({"id": body.get("id"), "type": "user", "text": body.get("text", "")})
                admit(session, body.get("id"), "user", {"text": body.get("text", "")})
                threading.Thread(target=play, args=(session, body.get("text", "")), daemon=True).start()
            return None
        if rest == ["fork"]:
            made, said = "ses_%d" % time.time_ns(), SAID.get(session, [])
            ids = [one["id"] for one in said]
            if body.get("before") and body["before"] not in ids:
                return self.reply({"_tag": "MessageNotFoundError"}, 404)
            SESSIONS[made] = json.loads(json.dumps(SESSIONS.get(session, {})))
            SAID[made] = said[:ids.index(body["before"])] if body.get("before") else list(said)
            log(forked=made, holds=[one["text"] for one in SAID[made]])
            return self.reply(session_of(made))
        if rest[0] == "message" and len(rest) == 2:
            found = [one for one in SAID.get(session, []) if one["id"] == rest[1]]
            return self.reply(found[0]) if found else self.reply({"_tag": "MessageNotFoundError"}, 404)
        if rest == ["compact"]:
            self.reply({})
            emit("session.execution.started", session)
            emit("session.compaction.started", session, reason="manual")
            emit("session.compaction.ended", session, reason="manual", text="The chat so far.")
            emit("session.execution.succeeded", session)
            return None
        if rest == ["command"]:
            SAID.setdefault(session, []).append({"id": "msg_%d" % time.time_ns(), "type": "user", "text": "/%s %s" % (body["name"], body.get("text", ""))})
            play(session, "Reviewed %s." % body.get("text", ""))
            return self.reply({})
        if rest == ["interrupt"]:
            STOPPED.add(session)
            release("steer", session)
            for ask in PERMISSIONS.get(session, {}):
                release(("permission", ask), session)
            release("form", session)
            self.reply({"interrupted": True})
            emit("session.step.failed", session, error={"type": "aborted", "message": "Step interrupted"})
            emit("session.execution.interrupted", session, reason="user")
            return None
        if rest == ["permission"]:
            return self.reply(list(PERMISSIONS.get(session, {}).values()))
        if rest == ["form"]:
            return self.reply([FORMS[session]] if session in FORMS else [])
        if rest == ["synthetic"]:
            admit(session, "msg_%d" % time.time_ns(), "synthetic", {"text": body.get("text", "")})
        if rest[0] == "permission" and rest[-1] == "reply":
            PERMISSIONS.get(session, {}).pop(rest[1], None)
            REPLIES[rest[1]] = body.get("decision")
            emit("permission.replied", session, requestID=rest[1], reply=body.get("decision"))
            release(("permission", rest[1]), session)
        if rest[0] == "form":
            FORMS.pop(session, None)
            release("form", session)
        asked = dict(parse_qsl(urlsplit(self.path).query))
        if rest == ["message"] and asked.get("limit") == "1":
            said = SAID.get(session, [])
            # A cursor stands before a message: the one after the newest leads to what comes next.
            first = int(asked["cursor"][3:]) if "cursor" in asked else 0 if asked["order"] == "asc" else max(len(said) - 1, 0)
            page = said[first:first + 1]
            return self.reply_bare({"data": page, "cursor": {"previous": "at_%d" % len(said) if page else None, "next": None}})
        if rest == ["message"]:
            return self.reply([])
        return self.reply({})

    def sign_in(self, method, path, body):
        if path == SIGN_IN:
            ACCOUNT["asked"] += 1
            # A server that just started doesn't know its accounts yet.
            if ACCOUNT["asked"] == 1:
                return self.reply_bare({"_tag": "IntegrationNotFoundError"}, 404)
            assert body == {"methodID": "device"}, body
            return self.reply({"attemptID": "con_1", "url": "https://opencode.example/device?user_code=ABCD-EFGH",
                               "instructions": "Enter code: ABCD-EFGH", "mode": "auto"})
        if method == "DELETE":
            return self.reply_bare(None, 204)
        how = os.environ.get("OPENCODE_FAKE_SIGN_IN", "")
        ACCOUNT["connected"] = how == "done"
        return self.reply({"status": {"done": "complete", "failed": "failed"}.get(how, "pending"), "message": "denied"})

    def reply_bare(self, value, status=200):
        body = b"" if value is None else json.dumps(value).encode()
        self.send_response(status)
        if body:
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def events(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        self.wfile.write(b'data: {"type":"server.connected","data":{}}\n\n')
        self.wfile.flush()
        with LOCK:
            SUBSCRIBERS.append(self.wfile)
        if OLD_LIST:
            time.sleep(1)
            OLD_LIST.clear()
            broadcast({"type": "model.updated", "data": {}})
        while True:
            time.sleep(10)
            with LOCK:
                try:
                    self.wfile.write(b'data: {"type":"server.heartbeat","data":{}}\n\n')
                    self.wfile.flush()
                except OSError:
                    break

    def do_GET(self):
        self.handle_one("GET")

    def do_POST(self):
        self.handle_one("POST")

    def do_PUT(self):
        self.handle_one("PUT")

    def do_PATCH(self):
        self.handle_one("PATCH")

    def do_DELETE(self):
        self.handle_one("DELETE")


def main():
    if "--version" in sys.argv:
        print("opencode v" + VERSION)
        return
    if "serve" not in sys.argv or "--stdio" not in sys.argv:
        sys.exit("only --version and serve --stdio")
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    server.daemon_threads = True
    threading.Thread(target=server.serve_forever, daemon=True).start()
    log(started=os.getpid())
    print(json.dumps({"url": "http://127.0.0.1:%d" % server.server_address[1]}), flush=True)
    sys.stdin.read()
    os._exit(0)


main()
