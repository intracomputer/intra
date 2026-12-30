#!/usr/bin/env -S python3 -I
"""Records a real chat with the CLI of any provider, for the stand-in of that CLI to replay (replay.py).

As the CLI, it runs the real one with the person's own sign-in, whose files it never opens, and keeps
what goes both ways. `record.py scrub <provider> <raw> <out> <version> <scenario> <folder>` keeps from that
what a replay needs and nothing of the person's: no account, address, key, home folder or session id.

    INTRA_RECORD=<claude|codex|opencode|antigravity> scripts/hub-tests.sh Recorded

It spends the person's usage, so it runs only by hand (hub/recorded_test.go).

RECORD_PROVIDER  whose CLI this stands for
RECORD_REAL      the real CLI
RECORD_RAW       the file that gets what passed, unscrubbed: the test deletes it
"""
import getpass
import http.client
import json
import os
import pwd
import re
import signal
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote, urlsplit

LOCK = threading.Lock()
# The person's own, also in a test that has a home of its own.
HOME = pwd.getpwuid(os.getuid()).pw_dir


def keep(way, frame):
    raw = os.open(os.environ["RECORD_RAW"], os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o600)
    with LOCK, open(raw, "a") as file:
        file.write(json.dumps({"way": way, "frame": frame}) + "\n")


def lines_both_ways(real, args):
    """A CLI that speaks JSON lines on stdin and stdout."""
    child = subprocess.Popen([real, *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    signal.signal(signal.SIGTERM, lambda *_: child.terminate())

    def listen():
        for line in sys.stdin:
            keep("in", json.loads(line))
            child.stdin.write(line)
            child.stdin.flush()
        child.stdin.close()

    threading.Thread(target=listen, daemon=True).start()
    for line in child.stdout:
        keep("out", json.loads(line))
        sys.stdout.write(line)
        sys.stdout.flush()
    sys.exit(child.wait())


class Claude:
    KEPT = {"assistant", "user", "result", "stream_event", "system"}
    SYSTEM = {"init", "status", "task_started", "task_progress", "task_updated", "task_notification", "thinking_tokens"}
    PRIVATE = {"request_id", "requestId", "account", "organization", "credential_expires_at", "total_cost_usd", "modelUsage"}
    INIT = {"type", "subtype", "session_id", "uuid", "cwd", "model", "permissionMode", "claude_code_version", "tools"}

    def run(self, real, given):
        """Without the person's settings, memory or MCP servers."""
        args, rest = [], iter(given)
        for word in rest:
            if word == "--setting-sources":
                next(rest)
            elif not word.startswith("--setting-sources="):
                args.append(word)
        if not any(word.split("=")[0] == "--input-format" for word in args):
            os.execv(real, [real, *args])
        keep("open", {"resume": any(word.split("=")[0] == "--resume" for word in args)})
        lines_both_ways(real, [*args, "--setting-sources=", "--strict-mcp-config"])

    def replayed(self, entries):
        for way, frame in entries:
            kind = frame.get("type")
            if way == "open":
                yield "expect_outbound", {"type": "query.open", "resume": frame["resume"]}
            elif way == "in" and kind == "user":
                yield "expect_outbound", {"type": "prompt.offer"}
            elif way == "in" and kind == "control_request" and frame["request"]["subtype"] in ("interrupt", "stop_task"):
                yield "expect_outbound", {"type": "query." + frame["request"]["subtype"]}
            elif way == "out" and kind in self.KEPT and (kind != "system" or frame["subtype"] in self.SYSTEM):
                if frame.get("subtype") == "init":
                    frame = {k: v for k, v in frame.items() if k in self.INIT}
                    frame["tools"] = [tool for tool in frame.get("tools", []) if not tool.startswith("mcp__")]
                yield "emit_inbound", frame


class Codex:
    # What the app asks beside a chat: the stand-in answers these itself.
    PRIVATE = {"accountId", "email", "installationId", "instructionSources"}
    ASIDE = {"account/read", "account/rateLimits/read", "model/list", "config/read", "mcpServerStatus/list", "skills/list"}
    SAID = ("turn/", "item/", "mcpServer/elicitation/", "thread/started", "thread/status/", "thread/tokenUsage/", "error", "serverRequest/resolved")
    THREAD = {"thread", "model", "modelProvider", "serviceTier", "cwd", "approvalPolicy", "approvalsReviewer", "sandbox", "reasoningEffort"}

    def run(self, real, args):
        if args[:1] != ["app-server"]:
            os.execv(real, [real, *args])
        lines_both_ways(real, args)

    def replayed(self, entries):
        asked = {}
        chats = {frame["params"]["threadId"] for way, frame in entries if way == "in" and "threadId" in (frame.get("params") or {})}
        for way, frame in entries:
            method = frame.get("method")
            item = (frame.get("params") or {}).get("item") or {}
            if item.get("type") == "imageGeneration":
                # The stand-in has a picture of its own to show.
                item.update({key: value for key, value in (("result", "aW1hZ2UtYnl0ZXM="), ("savedPath", "<pictures>/a.png")) if item.get(key)})
            if way == "in":
                if "id" in frame and method:
                    asked[frame["id"]] = method
                if method not in self.ASIDE:
                    # A replay matches what was asked by its method; an answer to the CLI is kept whole.
                    yield "expect_outbound", {k: v for k, v in frame.items() if k in ("id", "method")} if method else frame
            elif method:
                if method != "turn/moderationMetadata" and method.startswith(self.SAID) and (frame.get("params") or {}).get("threadId", next(iter(chats), None)) in chats | {None}:
                    yield "emit_inbound", frame
            elif asked.get(frame.get("id")) not in self.ASIDE:
                answers = asked.get(frame.get("id"))
                if answers in ("thread/start", "thread/resume", "thread/fork") and "result" in frame:
                    result = {k: v for k, v in frame["result"].items() if k in self.THREAD}
                    result["thread"] = {k: v for k, v in result["thread"].items() if k not in ("path", "gitInfo")}
                    frame = {"id": frame["id"], "result": result}
                yield "emit_inbound", frame


class OpenCode:
    # `native` is the model's provider's own, sealed words among it.
    PRIVATE = {"projectID", "subpath", "native"}
    # What the app sends that the CLI goes on from.
    ASKED = ("prompt", "command", "compact", "interrupt", "synthetic", "reply")
    SAID = ("session.execution.", "session.step.", "session.text.", "session.reasoning.", "session.tool.",
            "session.created", "session.inbox.", "session.usage.", "session.compaction.", "permission.", "form.")

    def run(self, real, args):
        """Between the app and the real server; of its sessions it keeps the app's own and no other."""
        if "serve" not in args:
            os.execv(real, [real, *args])
        server = subprocess.Popen([real, *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        for line in server.stdout:
            if line.startswith("{") and "url" in line:
                target = urlsplit(json.loads(line)["url"])
                break
        else:
            sys.exit(server.wait() or 1)
        proxy = ThreadingHTTPServer(("127.0.0.1", 0), self.between(target))
        proxy.daemon_threads = True
        threading.Thread(target=proxy.serve_forever, daemon=True).start()
        print(json.dumps({"url": "http://127.0.0.1:%d" % proxy.server_address[1]}), flush=True)
        threading.Thread(target=lambda: [None for _ in server.stdout], daemon=True).start()
        sys.stdin.read()
        server.stdin.close()
        try:
            server.wait(10)
        except subprocess.TimeoutExpired:
            server.kill()

    def between(self, target):
        ours = set()
        # A chat resumed by a new engine is served by a new server: its session was made before.
        if os.path.exists(os.environ["RECORD_RAW"]):
            with open(os.environ["RECORD_RAW"]) as kept:
                ours.update(entry["frame"]["session"] for entry in map(json.loads, kept) if entry["way"] == "open")

        class Between(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.0"

            def log_message(self, *_):
                pass

            def pass_on(self):
                path = unquote(urlsplit(self.path).path)
                length = int(self.headers.get("content-length") or 0)
                body = self.rfile.read(length) if length else None
                parts = path.split("/")[2:]
                if self.command == "POST" and parts[:1] == ["session"] and len(parts) > 2 and parts[1] in ours and parts[-1] in OpenCode.ASKED:
                    keep("in", {"type": parts[-1], "session": parts[1], "body": json.loads(body) if body else {}})
                upstream = http.client.HTTPConnection(target.hostname, target.port)
                headers = {name: value for name, value in self.headers.items() if name.lower() not in ("host", "connection")}
                upstream.request(self.command, self.path, body=body, headers=headers)
                reply = upstream.getresponse()
                if path == "/api/event":
                    self.begin(reply)
                    return self.events(reply)
                said = reply.read()
                if re.fullmatch("/api/shell/[^/]+/output", path) and b'"output":""' not in said and reply.status == 200:
                    keep("out", {"type": "shell.output", "data": {"shell": parts[1], "page": json.loads(said)}})
                if self.command == "POST" and path == "/api/session" and reply.status == 200:
                    made = json.loads(said)["data"]["id"]
                    ours.add(made)
                    keep("open", {"session": made})
                self.begin(reply)
                self.wfile.write(said)

            def begin(self, reply):
                self.send_response(reply.status)
                self.send_header("Content-Type", reply.getheader("content-type") or "application/json")
                self.end_headers()

            def events(self, reply):
                for line in iter(reply.readline, b""):
                    if line.startswith(b"data:"):
                        event = json.loads(line[5:])
                        data = event.get("data") or {}
                        session = data.get("sessionID") or (data.get("form") or {}).get("sessionID")
                        # An agent the chat started has a session of its own.
                        if event["type"] == "session.created" and data.get("parentID") in ours:
                            ours.add(session)
                        if session in ours and event["type"].startswith(OpenCode.SAID):
                            keep("out", {"type": event["type"], "data": data})
                    try:
                        self.wfile.write(line)
                        self.wfile.flush()
                    except OSError:
                        return

            do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = pass_on

        return Between

    def replayed(self, entries):
        for way, frame in entries:
            if way != "open":
                yield "expect_outbound" if way == "in" else "emit_inbound", frame


class Antigravity:
    PRIVATE = {"_meta", "authMethods", "messageId"}
    # What keeps Intra's sign-in in a profile of its own. Without these it finds the person's, which has the chat.
    APART = {"SSH_CONNECTION", "GEMINI_HOME", "AGY_ACP_FORCE_FILE_STORAGE"}
    # Of what it says beside a chat, the rest names the person's own commands and settings.
    TOLD = {"agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update", "plan", "usage_update"}

    def run(self, real, args):
        """Its process that only lists the models is kept apart by its number."""
        if args[:1] != ["acp"]:
            os.execv(real, [real, *args])
        env = {name: value for name, value in os.environ.items() if name not in self.APART}
        child = subprocess.Popen([real, *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env=dict(env, HOME=HOME))
        signal.signal(signal.SIGTERM, lambda *_: child.terminate())

        def listen():
            for line in sys.stdin:
                keep("in", {"from": child.pid, "said": json.loads(line)})
                child.stdin.write(line)
                child.stdin.flush()
            child.stdin.close()

        threading.Thread(target=listen, daemon=True).start()
        for line in child.stdout:
            if line.startswith("{"):
                keep("out", {"from": child.pid, "said": json.loads(line)})
            sys.stdout.write(line)
            sys.stdout.flush()
        sys.exit(child.wait())

    def replayed(self, entries):
        """In the shape of T3 Code's recordings of the protocol (acp.py)."""
        chats = [frame["from"] for way, frame in entries if way == "in" and frame["said"].get("method") == "session/prompt"]
        asked = {"in": {}, "out": {}}
        for way, frame in entries:
            said, other = frame["said"], "out" if way == "in" else "in"
            if frame["from"] not in chats[:1]:
                continue
            method, out = said.get("method"), {}
            if method and "id" in said:
                asked[way][said["id"]] = method
                out = {"kind": "request", "method": method}
            elif method:
                out = {"kind": "notification", "method": method}
            else:
                out = {"kind": "response", "method": asked[other].get(said.get("id"))}
                out.update({key: said[key] for key in ("result", "error") if key in said})
            if way == "out" and method:
                if method == "session/update" and said["params"]["update"].get("sessionUpdate") not in self.TOLD:
                    continue
                out["params"] = said["params"]
            yield "expect_outbound" if way == "in" else "emit_inbound", out

    def whole(self, lines, words):
        """Puts together the pieces of a reply where something of the person's is cut between two of them."""
        kept, run = [], []

        def end():
            pieces = [content["text"] for _, content in run]
            if words("".join(pieces)) != "".join(map(words, pieces)):
                run[0][1]["text"] = "".join(pieces)
                rest = {id(line) for line, _ in run[1:]}
                kept[:] = [line for line in kept if id(line) not in rest]
            run.clear()

        said = None
        for line in lines:
            update = line[1].get("params", {}).get("update", {}) if line[0] == "emit_inbound" else {}
            kind = update.get("sessionUpdate")
            if kind != "usage_update" and kind != said:
                end()
                said = kind
            kept.append(line)
            if kind in ("agent_message_chunk", "agent_thought_chunk") and "text" in update["content"]:
                run.append((line, update["content"]))
        end()
        return kept


PROVIDERS = {"claude": Claude(), "codex": Codex(), "opencode": OpenCode(), "antigravity": Antigravity()}
IDS = re.compile(r"\b[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\b|\b(ses|msg|per|sh|frm|toolu|call|resp|rs|fc)_(?=[\w:-]*\d)[\w:-]{8,}")
KEYS = re.compile(r"\b(?:sk|pk|ghp|gho|key)[-_][A-Za-z0-9_-]{8,}|Bearer [A-Za-z0-9._-]+|\beyJ[\w-]{10,}\.[\w.-]+")


class Scrubber:
    def __init__(self, folder, private):
        self.folder, self.private, self.ids = folder, private, {}

    def id(self, found):
        number = self.ids.setdefault(found[0], len(self.ids) + 1)
        return "%s_%04d" % (found[1], number) if found[1] else "00000000-0000-4000-8000-%012d" % number

    def words(self, text):
        text = text.replace(os.path.realpath(self.folder), "/work").replace(self.folder, "/work")
        text = re.sub(r"(/private)?/(var/folders|tmp)/[^\"\\\s]+", "/work/temporary", text)
        text = text.replace(HOME, "/home/me")
        text = re.sub(re.escape(getpass.getuser()), "me", text, flags=re.I)
        # The app's names for the person's accounts, also in what a tool of its own answered.
        text = re.sub(r"\b(claude-code|codex|opencode):[0-9a-f]{10}\b", r"\1", text)
        text = re.sub(r'(displayName\\*"\s*:\s*\\*")[^"\\]*', r"\1Provider", text)
        text = re.sub(r"[\w.+-]+@[\w-]+\.[\w.]+", "me@example.com", text)
        return IDS.sub(self.id, KEYS.sub("scrubbed", text))

    def clean(self, value, key=""):
        if key == "signature":
            return "signature"
        if key == "displayName" and isinstance(value, str):
            return "Provider"
        if isinstance(value, dict) and "canRunChildTask" in value:
            value = {**value, "models": []}  # The subscriptions the person has.
        if isinstance(value, str) and "canRunChildTask" in value and value.startswith("{"):
            return json.dumps(self.clean(json.loads(value)))
        if isinstance(value, dict):
            return {k: self.clean(v, k) for k, v in value.items() if k not in self.private}
        if isinstance(value, list):
            return [self.clean(item) for item in value]
        return self.words(value) if isinstance(value, str) else value


def scrub(provider, source, target, version, scenario, folder):
    with open(source) as lines:
        entries = [(entry["way"], entry["frame"]) for entry in map(json.loads, lines)]
    scrubber = Scrubber(folder, PROVIDERS[provider].PRIVATE)
    out = [{"type": "transcript_start", "provider": provider, "version": version, "scenario": scenario}]
    lines = list(PROVIDERS[provider].replayed(entries))
    if provider == "antigravity":
        lines = PROVIDERS[provider].whole(lines, scrubber.words)
    out += [{"type": way, "frame": scrubber.clean(frame)} for way, frame in lines]
    with tempfile.NamedTemporaryFile("w", dir=os.path.dirname(target), delete=False) as file:
        file.writelines(json.dumps(line, separators=(",", ":")) + "\n" for line in out)
    os.chmod(file.name, 0o644)
    os.replace(file.name, target)


if __name__ == "__main__":
    if sys.argv[1:2] == ["scrub"]:
        scrub(*sys.argv[2:])
    else:
        PROVIDERS[os.environ["RECORD_PROVIDER"]].run(os.environ["RECORD_REAL"], sys.argv[1:])
