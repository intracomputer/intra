"""The pages sites_test.m opens. Writes its port, then each path it is asked for with the name it was asked by."""
import http.server
import sys

out = sys.argv[1]


class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        port = self.server.server_port
        away = f"http://x.localhost:{port}/secret"
        with open(f"{out}/asked", "a") as file:
            file.write(f"{self.headers['Host']}{self.path}\n")
        goes = {"/out": away, "/here": f"http://127.0.0.1:{port}/ok"}.get(self.path)
        self.send_response(302 if goes else 200)
        if goes:
            self.send_header("Location", goes)
        if self.path == "/file":
            self.send_header("Content-Disposition", "attachment; filename=kept.txt")
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write({
            "/frame": f"<iframe src='{away}'></iframe>",
            "/frame-out": "<iframe src='/out'></iframe>",
            "/script": f"<script>location='{away}'</script>",
            "/link": "<a href='/ok'>x</a><script>onload=()=>setTimeout(()=>document.links[0].click(),50)</script>",
            "/form": f"<form action='{away}'></form><script>document.forms[0].submit()</script>",
            "/pop": f"<script>window.open('{away}')</script><a target=_blank href='{away}'>x</a><script>document.links[0].click()</script>",
            "/script-file": "<script>location='file:///etc/hosts'</script>",
            "/script-user": f"<script>location='http://me@localhost:{port}/secret'</script>",
            "/file": "kept",
        }.get(self.path, "fine").encode())

    do_POST = do_GET

    def log_message(self, *said):
        pass


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pages)
with open(f"{out}/port", "w") as file:
    file.write(str(server.server_port))
server.serve_forever()
