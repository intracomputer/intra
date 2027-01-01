#!/usr/bin/env python3
"""The browser's program, stood in for: there is none without Chromium, and with no tab the window has no page to show.

tabs.py <root> <out> <story.json>: serves a hub of its own, which <out>/hub names. What the story's `given` hub answers is
answered so; all else goes on to the hub that serves <root>. Point the host at <out> with --intra-root.
"""
import http.client, http.server, json, os, secrets, sys, time, urllib.parse

root, out, story = sys.argv[1:4]
given = {k: v for k, v in json.load(open(story))["given"]["hub"].items() if k.startswith("browser")}
token = secrets.token_hex(16)


class Door(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_POST(self):
        if not secrets.compare_digest(self.headers.get("Authorization", ""), "Bearer " + token):
            return self.send_error(401)
        body = self.rfile.read(int(self.headers["Content-Length"]))
        asked = json.loads(body)
        self.send_response(200)
        self.send_header("Content-Type", "application/x-ndjson")
        self.end_headers()
        route = asked["method"]
        if route in given or route.startswith("browser"):
            said = given.get(route, {})
            for e in said.get("events", []):
                self.line({"jsonrpc": "2.0", "method": "event", "params": e})
            # A stream stays open for as long as the window follows it.
            if isinstance(asked["params"], dict) and asked["params"].get("watch"):
                while True:
                    time.sleep(3600)
            return self.line({"jsonrpc": "2.0", "id": asked["id"], "result": said})
        real = json.load(open(root + "/hub"))
        at = urllib.parse.urlparse(real["url"])
        on = http.client.HTTPConnection(at.hostname, at.port)
        on.request("POST", "/rpc", body, {"Authorization": "Bearer " + real["token"], "Content-Type": "application/json",
                                          "Accept": "application/x-ndjson, application/json"})
        came = on.getresponse()
        while chunk := came.read1(65536):
            self.wfile.write(chunk)
            self.wfile.flush()

    def line(self, what):
        self.wfile.write(json.dumps(what).encode() + b"\n")
        self.wfile.flush()


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Door)
server.daemon_threads = True
os.makedirs(out, mode=0o700, exist_ok=True)
with os.fdopen(os.open(out + "/hub", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
    json.dump({"url": f"http://127.0.0.1:{server.server_port}", "token": token}, f)
server.serve_forever()
