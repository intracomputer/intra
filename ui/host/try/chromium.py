#!/usr/bin/env python3
"""chromium.py <run> <pid>: run by walk.sh beside the app. It has the driver (ui/host/try/drive.m) take the window
off every display, lets frame.m use it, and prints what frame.m says. Exits 1 when something in there failed."""
import contextlib
import http.server
import json
import os
import signal
import socket
import subprocess
import sys
import threading
import time
import urllib.request
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import part
PARTS = ("window", "chats", "pages", "left", "started again")  # chromium.sh fails a walk of which one was never played

run, pid = sys.argv[1], int(sys.argv[2])
again = "WALK_AGAIN" in os.environ  # the second start on the same data: it is only looked at
played = os.environ["WALK_PART"]  # this app's part of the walk (frame.m); only "left" is quit and started again
# Other browsers for the Tools sheet to find: made-up ones, in this run's own home. First of all: Browser looks once, as it starts.
fixtures = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fixtures/import-profiles.py")
support = f"{run}/home/Library/Application Support"
if not again:
    for folder in ("Google/Chrome/Default", "Arc/User Data/Default/Network", f"Arc/User Data/Default/Extensions/{'a' * 32}/1.0", f"Aside/User Data/Default/Extensions/{'b' * 32}/2.0"):
        os.makedirs(f"{support}/{folder}", exist_ok=True)
    subprocess.run([sys.executable, "-I", fixtures, support], check=True, capture_output=True)


def ask(command):
    with socket.socket(socket.AF_UNIX) as s:
        s.settimeout(20)
        s.connect(f"{run}/d.sock")
        s.sendall(f"{time.time_ns()} {command}\n".encode())
        return b"".join(iter(lambda: s.recv(1 << 16), b"")).decode().strip()


for command in ("ping", "offscreen", "key-window"):
    until = time.time() + 20
    while True:
        try:
            said = ask(command)
        except OSError as why:
            said = str(why)
        if said.startswith("ok") and "refused" not in said:
            break
        if time.time() > until:
            sys.exit(f"{command}: {said}")
        time.sleep(0.05)
# A chat to open in Code, from the scripted provider of this run's own hub.
until = time.time() + 20
while not os.path.exists(f"{run}/root/hub") and time.time() < until:
    time.sleep(0.05)
with open(f"{run}/root/hub") as file:
    hub = json.load(file)
tides = f"{run}/home/tides"  # a Git folder with one commit, and one file changed since
os.makedirs(tides, exist_ok=True)


def git(*words):
    subprocess.run(["git", "-C", tides, "-c", "user.name=Walk", "-c", "user.email=walk@example.com", *words], check=True, capture_output=True)


for name, text in (("tides.md", "# Tides\n\nLow water at six.\nHigh water at noon.\n"), ("harbours.txt", "Porto\nVigo\n")):
    with open(f"{tides}/{name}", "w") as file:
        file.write(text)
if not again:
    git("init", "-b", "main")
    git("add", ".")
    git("commit", "-m", "The tide table")
with open(f"{tides}/tides.md", "w") as file:
    file.write("# Tides\n\nLow water at 06:12.\nHigh water at noon.\nSlack water at 09:06.\n")


def call(method, params):
    asked = urllib.request.Request(f"{hub['url'].rstrip('/')}/rpc", json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode(), {
        "Authorization": f"Bearer {hub['token']}", "Content-Type": "application/json"})
    with urllib.request.urlopen(asked, timeout=20) as answer:
        said = json.load(answer)
    if "error" in said:
        sys.exit(f"{method}: {said['error']}")
    return said["result"]


if not again:
    call("threads.start", {"provider": "mock", "cwd": tides, "title": "Draw the tide chart", "text": "/say Done."})


class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        name, body = {"/": ("Tide tables", '<h1>Tide tables</h1><p style="font-size:24px"><a href="/high">High water, by harbour, for the whole of the week</a></p><p>Low water at 06:12, high water at noon.</p>'),
                      "/high": ("High water", "<h1>High water</h1><p>Noon.</p>")}.get(self.path, ("", ""))
        self.send_response(200 if name else 404)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.end_headers()
        self.wfile.write(f"<!doctype html><title>{name}</title><body style='font:16px system-ui;margin:40px'>{body}".encode())

    def log_message(self, *said):
        pass


# The page the walk opens in Browser.
pages = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pages)
threading.Thread(target=pages.serve_forever, daemon=True).start()
with open(f"{run}/pages", "w") as file:
    file.write(f"127.0.0.1:{pages.server_port}/")
open(f"{run}/go", "w").close()
said = ""
while "\ndone" not in said:
    os.kill(pid, 0)  # raises when the app is gone
    time.sleep(0.1)
    for mode in ("light", "dark"):
        if os.path.exists(f"{run}/{mode}.wish"):
            call("theme.set", {"theme": None, "mode": mode})
            os.unlink(f"{run}/{mode}.wish")
    if os.path.exists(f"{run}/frame.log"):
        with open(f"{run}/frame.log") as file:
            now = file.read()
        print(now[len(said):], end="", flush=True)
        said = now
failed = "\nFAIL" in "\n" + said
if not again and played == "left":
    # The hub keeps the window as it was left, and Cmd-Q ends the app.
    until = time.time() + 5
    while not ((left := call("shell.get", {}))["sidebarCollapsed"] and left["place"].startswith("code:")) and time.time() < until:
        time.sleep(0.1)
    kept = left["sidebarCollapsed"] and left["place"].startswith("code:")
    helpers = [int(line.split()[0]) for line in subprocess.run(["ps", "-axo", "pid=,ppid="], capture_output=True, text=True).stdout.splitlines() if int(line.split()[1]) == pid]
    call("theme.set", {"theme": None, "mode": "light"})  # the next start is a light one: AppKit's title bar is another there
    with open(f"{run}/root/hub.launched") as file:
        hub_pid = int(file.read())
    open(f"{run}/quit", "w").close()
    until = time.time() + 20
    gone = False
    while not gone and time.time() < until:
        time.sleep(0.1)
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            gone = True
    # The app says goodbye to the hub, which then ends by itself, and for nothing else: a refused goodbye leaves it standing, and
    # the next update waits for it (2026-12-24).
    until, left_on = time.time() + 8, True
    while left_on and time.time() < until:
        time.sleep(0.1)
        try:
            os.kill(hub_pid, 0)
        except ProcessLookupError:
            left_on = False
    print(f"{'FAIL' if left_on else 'ok  '} the hub takes the app's goodbye and ends by itself", flush=True)
    failed = failed or left_on
    if left_on:
        with open(f"{run}/root/hub.log") as file:
            print("     the hub's last lines:", *file.read().splitlines()[-25:], sep="\n     ", flush=True)
        print(subprocess.run(["ps", "-o", "pid,ppid,etime,stat,command", "-g", str(hub_pid)], capture_output=True, text=True).stdout, flush=True)
    # A helper of this app may outlive it: it gets two seconds, then it is ended.
    def running(one):
        try:
            os.kill(one, 0)
        except ProcessLookupError:
            return False
        return True
    until = time.time() + 2
    while time.time() < until and any(map(running, helpers)):
        time.sleep(0.05)
    for helper in helpers:
        if run in subprocess.run(["ps", "-o", "command=", "-p", str(helper)], capture_output=True, text=True).stdout:
            with contextlib.suppress(ProcessLookupError):
                os.kill(helper, signal.SIGKILL)
            print(f"     a helper outlived the app and was ended: {helper}", flush=True)
    print(f"{'ok  ' if kept else 'FAIL'} the hub keeps how the window was left: {left}\n{'ok  ' if gone else 'FAIL'} Cmd-Q ends the app", flush=True)
    failed = failed or not kept or not gone
part("started again" if again else played)
sys.exit(failed)
