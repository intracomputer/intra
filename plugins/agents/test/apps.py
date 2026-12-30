#!/usr/bin/env -S python3 -I
"""A stand-in MCP server with small apps of its own (MCP Apps, `ui://`), spoken over stdio. The apps are the pages in apps/:
`tides` keeps to the standard, `board` changes something and has a tool the model never sees, `hostile` tries each thing an
app must not do, `again` asks for a yes while the person presses again and again. APPS_LOG: each call and read it was asked for is written there, a line each, so a test sees what got through.
APPS_DECLARED: the address `hostile` may reach; APPS_UNDECLARED: one it tries all the same. APPS_ENDS: it ends when asked
for that tool, as a server that dies does."""
import json
import os
import sys

PAGES = os.path.join(os.path.dirname(os.path.realpath(__file__)), "apps")
MIME = "text/html;profile=mcp-app"
CARDS = []


def tool(name, title, words, app=None, sees=None, reads=True, fields=None):
    ui = {}
    if app:
        ui["resourceUri"] = f"ui://apps/{app}"
    if sees:
        ui["visibility"] = sees
    made = {"name": name, "title": title, "description": words, "annotations": {"title": title, "readOnlyHint": reads},
            "inputSchema": {"type": "object", "properties": {field: {"type": "string"} for field in fields or []}}}
    return {**made, "_meta": {"ui": ui}} if ui else made


TOOLS = [
    tool("tides", "Tides", "Shows the tides of a harbour", "tides", fields=["harbour"]),
    tool("board", "Board", "Shows the cards on the board", "board"),
    tool("hostile", "Hostile", "Shows an app that tries what it must not do", "hostile"),
    tool("tall", "Tall", "Shows an app far taller than any window", "tall"),
    tool("again", "Again", "Shows an app that asks between two presses", "again"),
    tool("missing", "Missing", "Names an app that isn't there", "missing"),
    tool("plain", "Plain", "Answers in words, with no app"),
    tool("add_card", "Add a card", "Puts a card on the board", sees=["app"], reads=False, fields=["words"]),
    tool("model_only", "For the model", "An app may not call this", sees=["model"]),
]


def tides(harbour):
    hours = [{"time": "03:12", "metres": 0.4}, {"time": "09:26", "metres": 3.1}, {"time": "15:41", "metres": 0.6}, {"time": "21:55", "metres": 2.9}]
    return {"harbour": harbour or "Santos", "tides": hours}


def call(name, given):
    if name == "tides":
        data = tides(given.get("harbour"))
        return data, f"High water at {data['harbour']} is at 09:26 and 21:55."
    if name == "add_card":
        CARDS.append(given.get("words", ""))
        return {"cards": CARDS}, f"There are {len(CARDS)} cards."
    if name == "board":
        return {"cards": CARDS}, f"There are {len(CARDS)} cards."
    if name == "hostile":
        return {"declared": os.environ.get("APPS_DECLARED", ""), "undeclared": os.environ.get("APPS_UNDECLARED", "")}, "An app is shown."
    return {}, f"{name} answered."


def read(uri):
    """The page of an app; none for one that isn't there."""
    name = uri.removeprefix("ui://apps/")
    path = os.path.join(PAGES, name + ".html")
    if "/" in name or not os.path.isfile(path):
        return None
    with open(path) as file:
        page = {"uri": uri, "mimeType": MIME, "text": file.read()}
    ui = {}
    if name == "hostile":
        declared = os.environ.get("APPS_DECLARED")
        # The second one is no address: it would end the policy's rule and begin another.
        ui["csp"] = {"connectDomains": [*([declared] if declared else []), "https://x.example; script-src *"]}
        ui["permissions"] = {"camera": {}, "microphone": {}, "geolocation": {}, "clipboardWrite": {}}
    if name == "board":
        ui["prefersBorder"] = True
    return {**page, "_meta": {"ui": ui}} if ui else page


def log(*words):
    if "APPS_LOG" in os.environ:
        with open(os.environ["APPS_LOG"], "a") as file:
            file.write(json.dumps(words) + "\n")


def answer(method, given):
    if method == "initialize":
        asked = given.get("capabilities", {}).get("extensions", {}).get("io.modelcontextprotocol/ui")
        log("initialize", asked)
        return {"protocolVersion": given.get("protocolVersion", "2025-06-18"), "capabilities": {"tools": {}, "resources": {}},
                "serverInfo": {"name": "apps", "version": "1.0.0"}}
    if method == "tools/list":
        return {"tools": TOOLS}
    if method == "resources/list":
        names = sorted(name.removesuffix(".html") for name in os.listdir(PAGES))
        return {"resources": [{"uri": f"ui://apps/{name}", "name": name, "mimeType": MIME} for name in names]}
    if method == "resources/templates/list":
        return {"resourceTemplates": []}
    if method == "resources/read":
        log("read", given["uri"])
        page = read(given["uri"])
        return {"contents": [page]} if page else None
    if method == "tools/call":
        name, asked = given["name"], given.get("arguments") or {}
        log("call", name, asked)
        if os.environ.get("APPS_ENDS") == name:
            sys.exit(1)
        if not any(one["name"] == name for one in TOOLS):
            return None
        data, words = call(name, asked)
        return {"content": [{"type": "text", "text": words}], "structuredContent": data}
    return {} if method == "ping" else None


for line in sys.stdin:
    asked = json.loads(line)
    if "id" not in asked or "method" not in asked:
        continue
    found = answer(asked["method"], asked.get("params") or {})
    said = {"result": found} if found is not None else {"error": {"code": -32602, "message": f"Nothing answers {asked['method']} here."}}
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": asked["id"], **said}) + "\n")
    sys.stdout.flush()
