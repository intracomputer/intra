"""The two addresses of apps_test.m: one the app declares, one it doesn't. Writes both ports, then a line for each
connection to the second, also one that asks for nothing."""
import http.server
import sys
import threading

out = sys.argv[1]


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        away = self.path == "/away"
        self.send_response(302 if away else 200)
        if away:
            self.send_header("Location", f"http://127.0.0.1:{undeclared.server_port}/sent-on")
        self.send_header("Access-Control-Allow-Origin", "*")
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(b"fine")

    do_POST = do_GET

    def log_message(self, *said):
        pass


class Shut(Page):
    def setup(self):
        super().setup()
        with open(f"{out}/asked", "a") as file:
            file.write("a connection\n")

    def do_GET(self):
        with open(f"{out}/asked", "a") as file:
            file.write(self.path + "\n")
        super().do_GET()

    do_POST = do_GET


declared = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Page)
undeclared = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Shut)
threading.Thread(target=undeclared.serve_forever, daemon=True).start()
with open(f"{out}/ports", "w") as file:
    file.write(f"{declared.server_port} {undeclared.server_port}")
declared.serve_forever()
