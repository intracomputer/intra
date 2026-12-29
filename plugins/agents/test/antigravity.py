#!/usr/bin/env python3
"""A stand-in for Google's `agy`: `--version`, `usage`, and `acp`, the Agent Client Protocol over
standard input and output. Each prompt plays the turn its words name, in the shapes T3 Code's tests of its
Antigravity adapter give. No model, no account.

ANTIGRAVITY_FAKE_RECORDING   a recording to replay in place of that (acp.py)
ANTIGRAVITY_FAKE_VERSION     what `--version` answers (1.6.1)
ANTIGRAVITY_FAKE_SIGNED_OUT  nobody is signed in: `code` or `browser`, the two ways it says so; `link` or `page`, it
                             starts a sign-in and waits: it says the link, or gives it to the browser
ANTIGRAVITY_FAKE_ACCOUNTS    who is signed in is what `acp --login` kept in the profile, till `logout`. The code `4/good` signs in
ANTIGRAVITY_FAKE_DEAF        it never ends a turn it is told to stop
ANTIGRAVITY_FAKE_LOG         a file that gets one JSON line for the start and each message heard
"""

import json
import os
import shlex
import subprocess
import sys
import threading
import time
import uuid

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))

LOG = os.environ.get("ANTIGRAVITY_FAKE_LOG", "")
SIGNED_OUT = os.environ.get("ANTIGRAVITY_FAKE_SIGNED_OUT", "")
DEAF = os.environ.get("ANTIGRAVITY_FAKE_DEAF", "")
CHILD = "4b1f7c9e-0c55-4c1c-9d6e-0a4d2f1b7a11"
LINK = "https://accounts.google.com/o/oauth2/v2/auth?response_type=code&state=s1&redirect_uri=http%3A%2F%2F127.0.0.1%3A45001%2F"
LOGIN = "https://accounts.google.com/o/oauth2/auth?redirect_uri=https%3A%2F%2Fantigravity.google%2Foauth-callback&response_type=code&state=login-state"
MODELS = [
    {"groupId": "Flash", "name": "Flash", "options": [{"value": "gemini-flash", "name": "Gemini Flash"}]},
    {"groupId": "Pro", "name": "Pro", "options": [{"value": "gemini-pro", "name": "Gemini Pro"}]},
]
LEVELS = {"gemini-flash": ["low", "high"], "gemini-pro": ["low", "medium", "high"]}
INITIALIZED = {
    "protocolVersion": 2,
    "agentCapabilities": {
        "loadSession": True,
        "promptCapabilities": {"image": True, "audio": True, "embeddedContext": True},
        "mcpCapabilities": {"http": True, "sse": True},
        "sessionCapabilities": {"list": {}, "resume": {}},
        "auth": {"logout": {}},
    },
    "authMethods": [{"id": "oauth-personal", "name": "Log in with Google", "description": "Log in with your Google account"}],
    "agentInfo": {"name": "antigravity-acp", "title": "Google Antigravity", "version": "1.6.1"},
}


def log(entry):
    if LOG:
        with open(LOG, "a") as file:
            file.write(json.dumps(entry, separators=(",", ":")) + "\n")


def send(**frame):
    print(json.dumps(dict(frame, jsonrpc="2.0")), flush=True)


class Agy:
    def __init__(self):
        self.session = ""
        self.now = {"model": "gemini-pro", "mode": "default", "thinking_level": "high"}
        self.waits = None
        # The turn while it waits for the app's answer, the id it waits for, and messages sent into it.
        self.turn, self.waiting, self.next, self.steers = None, None, 0, []
        self.servers = {}
        self.signed_in = False

    def options(self):
        def select(name, category, options):
            return {"id": name, "name": name, "category": category, "type": "select", "currentValue": self.now[name], "options": options}

        plain = lambda values: [{"value": value, "name": value.title()} for value in values]  # noqa: E731
        return [
            select("model", "model", MODELS),
            select("mode", "mode", plain(["default", "auto", "plan", "yolo"])),
            select("thinking_level", "thought_level", plain(LEVELS[self.now["model"]])),
        ]

    def update(self, name, **what):
        send(method="session/update", params={"sessionId": self.session, "update": dict(what, sessionUpdate=name)})

    def say(self, words):
        self.update("agent_message_chunk", content={"type": "text", "text": words})

    def heard(self, message):
        method, asked, said = message.get("method"), message.get("id"), message.get("params", {})
        if method == "initialize":
            send(id=asked, result=INITIALIZED)
        elif method == "authenticate":
            self.sign_in(asked, said["methodId"])
        elif method == "logout":
            if os.path.exists(token()):
                os.remove(token())
            send(id=asked, result={})
        elif method in ("session/new", "session/resume"):
            if not self.signed_in:
                send(id=asked, error={"code": -32000, "message": "Authentication required"})
                return
            self.servers = {server["name"]: server for server in said["mcpServers"]}
            self.session = said.get("sessionId") or str(uuid.uuid4())
            answer = {"configOptions": self.options()}
            send(id=asked, result=dict(answer, sessionId=self.session) if method == "session/new" else answer)
        elif method == "session/set_config_option":
            self.now[said["configId"]] = said["value"]
            if self.now["thinking_level"] not in LEVELS[self.now["model"]]:
                self.now["thinking_level"] = "high"
            send(id=asked, result={"configOptions": self.options()})
        elif method == "session/prompt":
            words = said["prompt"][0]["text"]
            if self.waits is not None:
                self.steered(asked)
            elif self.turn:
                self.steers.append(asked)
            else:
                self.asked, self.turn = asked, self.prompt(asked, words)
                self.go_on(None)
        elif method is None and asked == self.waiting:
            self.go_on(message)
        elif method == "session/cancel":
            if self.turn and not DEAF:
                self.turn, self.steers = None, []
                send(id=self.asked, result={"stopReason": "cancelled"})
            if self.waits is not None and not DEAF:
                self.update("tool_call_update", toolCallId="wait", status="failed")
                send(id=self.waits, result={"stopReason": "cancelled"})
                self.waits = None
        elif asked is not None and method:
            send(id=asked, error={"code": -32601, "message": "Method not found: " + method})

    def sign_in(self, asked, way):
        """It uses the sign-in it has, or starts one, as it does in a terminal."""
        if way != "oauth-personal":
            send(id=asked, error={"code": -32602, "message": "Unknown method " + way})
        elif os.environ.get("ANTIGRAVITY_FAKE_ACCOUNTS") and not os.path.exists(token()):
            send(id=asked, error={"code": -32603, "message": "No browser is available here. Run `agy acp --login`."})
        elif not SIGNED_OUT:
            self.signed_in = True
            send(id=asked, result={})
        elif SIGNED_OUT == "code":
            send(id=asked, error={"code": -32000, "message": "Authentication required"})
        elif SIGNED_OUT == "browser":
            send(id=asked, error={"code": -32603, "message": "No browser is available here. Run `agy login`."})
        elif SIGNED_OUT == "link":
            print("Open the following link to authenticate the ACP server: " + LINK, flush=True)
        else:
            # As Python's `webbrowser` does it.
            browser = shlex.split(os.environ["BROWSER"].split(":")[0])
            subprocess.run([part.replace("%s", LINK) for part in browser], check=True)
        if SIGNED_OUT and not os.environ.get("SSH_CONNECTION"):
            log({"opened": LINK})

    def go_on(self, answer):
        """Plays the turn up to its next request to the app, or to its end."""
        try:
            method, params = self.turn.send(answer)
        except StopIteration:
            self.turn = None
            for asked in self.steers:
                send(id=asked, result={"stopReason": "end_turn"})
            self.steers = []
            return
        self.next += 1
        self.waiting = "agy-%d" % self.next
        send(id=self.waiting, method=method, params=dict(params, sessionId=self.session))

    def steered(self, asked):
        """A message sent into its work: it ends the reply it is in, and answers that one next."""
        self.update("tool_call_update", toolCallId="wait", status="completed")
        self.update("usage_update", used=1200, size=1000000)
        self.say("And that too.")
        send(id=self.waits, result={"stopReason": "end_turn"})
        send(id=asked, result={"stopReason": "end_turn"})
        self.waits = None

    def prompt(self, asked, text):
        if text.startswith("Use only the input below."):
            yield from self.name_chat(asked, text)
            return
        # What the person wrote is last, after what the app told the model.
        said = text.split("<user_request>")[-1].replace("</user_request>", "").strip().split("\n")[-1]
        if said.startswith("use "):
            self.use(json.loads(said[4:]))
        words = said.split()
        for word in words:
            play = getattr(self, "play_" + word, None)
            yield from (play and play()) or ()
        if "wait" in words:
            self.waits = asked
            return
        if "fail" in words:
            send(id=asked, error={"code": -32603, "message": "The model is overloaded."})
            return
        self.say("Hello from ")
        self.say("Antigravity.")
        self.update("usage_update", used=1200, size=1000000)
        send(id=asked, result={"stopReason": "end_turn", "usage": {"inputTokens": 100, "cachedReadTokens": 20, "outputTokens": 10, "totalTokens": 130}})

    def name_chat(self, asked, text):
        """The one question it is asked in a chat of its own."""
        self.keep("logs/transcript.jsonl", "")
        os.makedirs(state("conversations"), exist_ok=True)
        open(state("conversations", self.session + ".db"), "w").close()
        if "stray" in text:
            self.update("tool_call", toolCallId="stray", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "ls"})
            self.waits = asked
            return
        self.say('{"title": "Named by Antigravity"}')
        send(id=asked, result={"stopReason": "end_turn"})
        yield from ()

    def keep(self, name, text, chat="", how="w"):
        """Writes one of the files it keeps of a chat."""
        path = state("brain", chat or self.session, ".system_generated", name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, how) as file:
            file.write(text)

    def tell(self, name, sender, chat="", **more):
        """Puts a message in a chat's inbox."""
        self.keep("messages/%s.json" % name, json.dumps(dict({"id": name, "sender": sender, "timestamp": moment(), "priority": "MESSAGE_PRIORITY_HIGH", "content": ""}, **more)), chat)

    def step(self, chat, index, kind, **more):
        self.keep("logs/transcript.jsonl", json.dumps(dict({"step_index": index, "type": kind, "status": "DONE", "created_at": moment()}, **more)) + "\n", chat, "a")

    def goes_on(self, name, words):
        """It takes a message that woke it, and says something by itself."""
        time.sleep(0.4)
        self.keep("messages/read.json", json.dumps({name: True}))
        self.say(words)
        self.update("usage_update", used=1300, size=1000000)

    def play_leaves(self):
        """A command that ends after the answer, which wakes it."""
        self.update("tool_call", toolCallId="left", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "make all"})

        def end():
            time.sleep(0.6)
            self.tell("left-over", "task-1")
            self.update("tool_call_update", toolCallId="left", status="completed", rawOutput={"exitCode": 0, "combinedOutput": "made"})
            self.goes_on("left-over", "The command ended.")
        threading.Thread(target=end, daemon=True).start()

    def play_stays(self):
        self.update("tool_call", toolCallId="stays", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "sleep 600"})

    def play_daemon(self):
        self.update("tool_call", toolCallId="daemon", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "serve", "IsDaemon": True})

    def play_helper(self):
        """A helper that works on after the answer and then reports."""
        given = {"Role": "Researcher", "Prompt": "Look around the folder."}
        self.update("tool_call", toolCallId="launch", title="Running invoke_subagent", kind="other", status="in_progress", rawInput=given)
        self.keep("subagents/%s.json" % CHILD, json.dumps({"conversationId": CHILD, "state": "SUBAGENT_STATE_ALIVE", "subagentDescriptor": {"role": "Researcher"}}))
        self.tell("start", self.session, CHILD, content=given["Prompt"], sourceMetadata={"tool": {
            "conversationId": self.session, "toolCall": {"id": "launch", "name": "invoke_subagent", "argumentsJson": json.dumps(given)}}})
        self.step(CHILD, 0, "SYSTEM_MESSAGE", content="<SYSTEM_MESSAGE>\n[Message] sender=%s content=%s\n</SYSTEM_MESSAGE>" % (self.session, given["Prompt"]))
        self.step(CHILD, 1, "PLANNER_RESPONSE", model="Gemini Flash", thinking="A folder.", tool_calls=[
            {"name": "run_command", "args": {"CommandLine": json.dumps("ls -la")}}])
        self.update("tool_call_update", toolCallId="launch", status="completed", rawOutput="Started.")

        def end():
            time.sleep(1.5)
            self.step(CHILD, 2, "RUN_COMMAND", content="Created At: now\nCompleted At: now\nnotes.txt")
            self.step(CHILD, 3, "PLANNER_RESPONSE", model="Gemini Flash", content="One file.")
            self.tell("report", CHILD, content="One file.")
            self.goes_on("report", "The helper found one file.")
        threading.Thread(target=end, daemon=True).start()

    def play_alarm(self):
        """It says something long after its turn."""
        def ring():
            time.sleep(1)
            self.say("The alarm rang.")
            self.update("usage_update", used=1300, size=1000000)
        threading.Thread(target=ring, daemon=True).start()

    def play_watch(self):
        """Long after its turn it wants to run a command."""
        def turn():
            yield from self.play_careful()
            self.say("The watch is over.")
            self.update("usage_update", used=1300, size=1000000)

        def ring():
            time.sleep(1)
            self.turn = turn()
            self.go_on(None)
        threading.Thread(target=ring, daemon=True).start()

    def allowed(self, answer):
        return answer["result"]["outcome"].get("optionId") in ("once", "always")

    OPTIONS = [{"optionId": "always", "name": "Allow Always (risky)", "kind": "allow_always",
                "_meta": {"agy.security.warning": {"severity": "high", "message": "Untrusted files could re-run this."}}},
               {"optionId": "once", "name": "Allow", "kind": "allow_once"}, {"optionId": "no", "name": "Deny", "kind": "reject_once"}]

    def play_careful(self):
        """A command it asks leave for."""
        call = {"toolCallId": "careful", "title": "Run command", "kind": "execute", "rawInput": {"CommandLine": "echo TOOL_OK"}}
        self.update("tool_call", status="pending", **call)
        answer = yield "session/request_permission", {"toolCall": {"toolCallId": "careful"}, "options": self.OPTIONS}
        self.update("tool_call_update", toolCallId="careful", status="completed" if self.allowed(answer) else "failed")

    def play_change(self):
        """An edit it asks leave for."""
        path = os.path.join(os.getcwd(), "hello.txt")
        call = {"toolCallId": "change", "title": "Run write_to_file?", "kind": "edit", "rawInput": {"TargetFile": path},
                "content": [{"type": "diff", "path": path, "oldText": None, "newText": "hello"}]}
        self.update("tool_call", status="pending", **call)
        # The real one asks for a file only where its settings say so.
        with open(state("settings.json")) as file:
            asks = "write_file(*)" in json.load(file).get("permissions", {}).get("ask", [])
        answer = (yield "session/request_permission", {"toolCall": call, "options": self.OPTIONS}) if asks else None
        if not asks or self.allowed(answer):
            with open(path, "w") as file:
                file.write("hello")
        self.update("tool_call_update", toolCallId="change", status="completed" if not asks or self.allowed(answer) else "failed")

    def play_question(self):
        """Its `ask_question`."""
        yield "elicitation/create", {"mode": "form", "message": "The agent has 1 question.", "requestedSchema": {"type": "object", "properties": {
            "q1": {"type": "string", "title": "Which colour?", "oneOf": [{"const": "1", "title": "Red"}, {"const": "2", "title": "Blue"}]},
            "q1_other": {"type": "string", "title": "Other", "description": "Optional free-form answer"}}}}

    def view(self, path):
        """A file it reads through the app. It never says that such a call is over."""
        self.update("tool_call", toolCallId="view" + path, title="Running client_view_file", kind="read", status="in_progress", rawInput={"absolute_path": path})
        answer = yield "fs/read_text_file", {"path": path}
        self.say("Read %s. " % json.dumps(answer.get("result", {}).get("content")))

    def play_view(self):
        yield from self.view(os.path.join(os.getcwd(), "notes.txt"))

    def play_peek(self):
        yield from self.view("/etc/hosts")

    def play_app(self):
        call = {"toolCallId": "app", "title": "Run mcp_intra_browser_run?", "kind": "execute", "rawInput": {"script": "await open('https://example.com')"}}
        self.update("tool_call", status="in_progress", **call)
        self.update("tool_call_update", toolCallId="app", status="completed", rawOutput="Opened.")

    def use(self, steps):
        """Runs [[tool, input], ...] on Intra's own server, over its stdio, as the CLI does."""
        config = self.servers["intra"]
        env = dict(os.environ, **{one["name"]: one["value"] for one in config["env"]})
        server = subprocess.Popen([config["command"]] + config["args"], env=env, text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE)

        def ask(method, params):
            server.stdin.write(json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}) + "\n")
            server.stdin.flush()
            while True:
                told = json.loads(server.stdout.readline())
                if "id" in told:
                    return told["result"]

        told = ask("initialize", {"protocolVersion": "2025-06-18"})
        log({"instructions": told.get("instructions"), "tools": [tool["name"] for tool in ask("tools/list", {})["tools"]]})
        for at, (name, given) in enumerate(steps):
            self.update("tool_call", toolCallId="use%d" % at, title="MCP Tool " + name, kind="execute", status="in_progress",
                        rawInput={"ServerName": "intra", "ToolName": name, "Arguments": given})
            answer = ask("tools/call", {"name": name, "arguments": given})["content"][0]["text"]
            self.update("tool_call_update", toolCallId="use%d" % at, status="completed", rawOutput=answer)
        server.kill()

    def play_think(self):
        self.update("agent_thought_chunk", content={"type": "text", "text": "Let me look."})

    def play_command(self):
        self.update("tool_call", toolCallId="run", title="run_command", kind="execute", status="in_progress",
                    rawInput={"CommandLine": "echo TOOL_OK", "Cwd": os.getcwd()})
        self.update("tool_call_update", toolCallId="run", status="completed", rawOutput={
            "commandLine": "echo TOOL_OK", "workingDir": os.getcwd(), "exit_code": 0, "output": "Command exited with code 0.\n\nCommand output:\nTOOL_OK\r\n"})

    def play_broken(self):
        """It calls a command completed when the shell failed."""
        self.update("tool_call", toolCallId="broken", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "false"})
        self.update("tool_call_update", toolCallId="broken", status="completed", rawOutput={"commandLine": "false", "exitCode": 1, "combinedOutput": ""})

    def play_read(self):
        self.update("tool_call", toolCallId="read", title="Running view_file", kind="read", status="in_progress", rawInput={"AbsolutePath": "/work/README.md"})
        self.update("tool_call_update", toolCallId="read", status="completed", rawOutput="# Read me")

    def play_edit(self):
        path = os.path.join(os.getcwd(), "hello.txt")
        self.update("tool_call", toolCallId="edit", title="Run write_to_file", kind="edit", status="in_progress", rawInput={"TargetFile": path},
                    content=[{"type": "diff", "path": path, "oldText": None, "newText": "hello"}])
        self.update("tool_call_update", toolCallId="edit", status="completed")

    def play_steps(self):
        self.update("tool_call", toolCallId="steps", title="Run update_steps", kind="other", status="in_progress",
                    rawInput={"steps": [{"title": "Look", "status": "done"}, {"title": "Write", "status": "in_progress"}]})
        self.update("tool_call_update", toolCallId="steps", status="completed")

    def play_child(self):
        self.update("tool_call", toolCallId=CHILD + ":7", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "echo CHILD"})

    def play_wait(self):
        self.say("Working on it. ")
        self.update("tool_call", toolCallId="wait", title="run_command", kind="execute", status="in_progress", rawInput={"CommandLine": "sleep 60"})


def state(*names):
    """A place in the profile it was started on."""
    return os.path.join(sys.argv[3], sys.argv[5], *names)


def moment():
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def token():
    return state("antigravity-oauth-token")


def login():
    if not os.environ.get("SSH_CONNECTION") or os.environ.get("DISPLAY"):
        log({"opened": LOGIN})
    print("Open this link to sign in:\n\n%s\n\nPaste the code:" % LOGIN, flush=True)
    code = sys.stdin.readline().strip()
    if code != "4/good":
        sys.exit("That code is not one of ours.")
    with open(token(), "w") as file:
        file.write("synthetic")
    print("Signed in.", flush=True)


def usage(log_file):
    """What is left of the plan, for the sign-in it finds under HOME."""
    copy = os.path.join(os.environ["HOME"], ".gemini", "antigravity-cli", "antigravity-oauth-token")
    if not os.path.exists(copy):
        sys.exit("Error: please sign in")
    modes = [oct(os.stat(path).st_mode & 0o777) for path in (os.environ["HOME"], copy)]
    log({"usage": modes, "home": os.environ["HOME"], "gemini": os.environ.get("GEMINI_HOME", ""), "files": os.environ.get("AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "")})
    with open(log_file, "w") as file:
        file.write("I1223 10:00:00.000000 1 server_oauth.go:120] applyAuthResult: email=synthetic@example.com, authMethod=consumer\n")

    def bucket(name, window, left, reset="1970-01-01T00:00:00Z"):
        return {"id": name + "-" + window, "name": "Limit", "window": window, "remaining_fraction": left, "reset_time": reset}
    groups = [{"name": "Claude and GPT models", "buckets": [bucket("3p", "weekly", 1)]},
              {"name": "Gemini Models", "buckets": [bucket("gemini", "weekly", 0.5, "2026-12-30T10:00:00Z"), bucket("gemini", "5h", 0.75, "2026-12-23T15:00:00Z")]}]
    print(json.dumps({"status": "SUCCESS", "command": {"name": "usage", "data": {"groups": groups}}}))


def main():
    if sys.argv[1:] == ["--version"]:
        print(os.environ.get("ANTIGRAVITY_FAKE_VERSION", "1.6.1"))
        return
    if sys.argv[1:2] == ["--log-file"] and sys.argv[3:] == ["usage", "--json"]:
        return usage(sys.argv[2])
    # On a profile of its own, or it would find the person's sign-in, or lose it.
    if sys.argv[1:2] != ["acp"] or sys.argv[2:6:2] != ["--gemini-dir", "--app-data-dir"]:
        sys.exit("only `--version`, `usage`, and `acp` on a profile, are played")
    kept = {name: os.environ.get(name, "") for name in ("GEMINI_HOME", "GEMINI_API_KEY", "google_api_key", "SSH_CONNECTION")}
    log({"started": os.getpid(), "cwd": os.getcwd(), "args": sys.argv[1:], "env": kept})
    if sys.argv[6:] == ["--login"]:
        return login()
    if os.environ.get("ANTIGRAVITY_FAKE_RECORDING"):
        import acp
        agent = acp.Agent(os.environ["ANTIGRAVITY_FAKE_RECORDING"])
    else:
        agent = Agy()
    for line in sys.stdin:
        message = json.loads(line)
        log(message)
        agent.heard(message)


if __name__ == "__main__":
    main()
