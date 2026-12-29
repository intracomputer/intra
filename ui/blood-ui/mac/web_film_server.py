"""A web of a test's own, on this Mac: a server with certificates made for the run, in place of films.test, clips.test and strange.test.
It answers with `film`, which its user sets, and `asked` holds what it was asked. web_film_test.py and ui/host/try/web.py use it."""
import atexit, http.server, re, shutil, socket, ssl, subprocess, tempfile, threading, time
at = tempfile.mkdtemp(prefix="web-film-"); atexit.register(shutil.rmtree, at, True)
film = long = b""; mended = gone = False; asked = []  # of each: its host, its path, and the names of its headers
given = [0]  # how many bytes of `long`, which is at /long.mp4, went out

def openssl(*words): subprocess.run(["/usr/bin/openssl", *words], check=True, capture_output=True)
def authority(name):
    openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "30", "-subj", f"/CN={name}", "-keyout", f"{at}/{name}.key", "-out", f"{at}/{name}.pem")
def certificate(name, by, hosts):
    open(f"{at}/{name}.ext", "w").write(f"subjectAltName={','.join('DNS:' + h for h in hosts)}\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n")
    openssl("req", "-newkey", "rsa:2048", "-nodes", "-subj", f"/CN={hosts[0]}", "-keyout", f"{at}/{name}.key", "-out", f"{at}/{name}.csr")
    openssl("x509", "-req", "-days", "30", "-in", f"{at}/{name}.csr", "-CA", f"{at}/{by}.pem", "-CAkey", f"{at}/{by}.key", "-set_serial", "7", "-extfile", f"{at}/{name}.ext", "-out", f"{at}/{name}.pem")
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); context.load_cert_chain(f"{at}/{name}.pem", f"{at}/{name}.key"); return context
authority("known"); authority("stranger"); openssl("x509", "-in", f"{at}/known.pem", "-outform", "der", "-out", f"{at}/known.der")
good = certificate("good", "known", ["films.test", "clips.test"]); strange = certificate("strange", "stranger", ["strange.test"])
good.sni_callback = lambda sock, name, _: setattr(sock, "context", strange) if name == "strange.test" else None

# A port of this Mac that must hear nothing, and lists of other addresses that lead there, dressed as films.
trap = socket.create_server(("127.0.0.1", 0)); trapped = []
def lurk():
    while True: line, _ = trap.accept(); trapped.append(line); line.close()
threading.Thread(target=lurk, daemon=True).start()
def lists(scheme):
    to = f"{scheme}://127.0.0.1:{trap.getsockname()[1]}"
    return {f"/parts-{scheme}": f"#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-VERSION:3\n#EXTINF:1,\n{to}/a.ts\n#EXT-X-ENDLIST\n".encode(), f"/lists-{scheme}": f"#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100000\n{to}/a.m3u8\n".encode()}
dressed = lists("http") | lists("https")
class Answer(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *_): pass
    def say(self, status, body=b"", **headers):
        self.send_response(status)
        for name, value in {"Content-Length": str(len(body)), "Connection": "close", **{k.replace("_", "-"): v for k, v in headers.items()}}.items(): self.send_header(name, value)
        self.end_headers(); self.wfile.write(body); self.close_connection = True
    def do_GET(self):
        asked.append((self.headers.get("Host"), self.path, {k.lower() for k in self.headers.keys()}))
        path, _, to = self.path.partition("?to=")
        if path == "/goes": return self.say(302, Location=to, Set_Cookie="who=you; Path=/")
        if path == "/home.mp4": return self.say(302, Location="https://home.test/tide.mp4")
        if path == "/round": return self.say(302, Location="/round")
        if path == "/page": return self.say(200, b"<html>a page</html>", Content_Type="text/html")
        if path == "/list": return self.say(200, b"#EXTM3U\n#EXTINF:1,\nhttps://films.test/tide.mp4\n", Content_Type="application/vnd.apple.mpegurl")
        if path == "/huge-head": return self.say(200, film, Content_Type="video/mp4", X_Long="x" * 60000, X_Longer="x" * 60000)
        if path == "/packed": return self.say(200, film, Content_Type="video/mp4", Content_Encoding="gzip")
        if path == "/broken.mp4" and not mended: return self.say(404)
        if path == "/slow.mp4" and len([1 for one in asked if one[1] == "/slow.mp4"]) == 1: time.sleep(2)
        if path == "/whole": return self.say(200, film, Content_Type="video/mp4")
        if path == "/halves":
            head = f"HTTP/1.1 200 OK\r\nContent-Type: video/mp4\r\nContent-Length: {len(film)}\r\nConnection: close\r\n\r\n".encode()
            for part in (head[:40], head[40:] + film): self.wfile.write(part); time.sleep(.1)
            self.close_connection = True; return
        if path.removesuffix(".m3u8") in dressed: return self.say(200, dressed[path.removesuffix(".m3u8")], Content_Type="application/octet-stream" if path.endswith(".m3u8") else "video/mp4")
        if path == "/drops" and sum(one[1] == "/drops" for one in asked) in (2, 3):
            head = f"HTTP/1.1 206 Partial Content\r\nContent-Type: video/mp4\r\nContent-Length: {len(film)}\r\nContent-Range: bytes 0-{len(film) - 1}/{len(film)}\r\n\r\n".encode()
            self.wfile.write(head + film[:len(film) // 2]); self.close_connection = True; return
        if path == "/no-start":
            if self.headers["Range"].startswith("bytes=0-"): return self.say(404)
            time.sleep(.6)
        if path == "/none-of-it": return self.say(206, b"", Content_Type="video/mp4", Content_Range=f"bytes 0-0/{len(film)}")
        if path == "/long.mp4" and gone: return self.say(404)
        if path == "/long.mp4":
            a, b = map(int, re.fullmatch(r"bytes=(\d+)-(\d+)", self.headers["Range"]).groups()); b = min(b, len(long) - 1); given[0] += b + 1 - a
            return self.say(206, long[a:b + 1], Content_Type="video/mp4", Content_Range=f"bytes {a}-{b}/{len(long)}")
        a, b = re.fullmatch(r"bytes=(\d+)-(\d*)", self.headers["Range"]).groups(); a, b = int(a), min(int(b or len(film)), len(film) - 1)
        off = int(path == "/another-part")
        self.say(206, film[a:b + 1], Content_Type="text/html" if path == "/film-as-page" else "video/mp4", Content_Range=f"bytes {a + off}-{b + off}/{len(film) + off}", Set_Cookie="who=you; Path=/")
class Server(http.server.ThreadingHTTPServer):
    def handle_error(self, *_): pass  # one that hangs up at our certificate is what some rows are for
    def finish_request(self, sock, who): super().finish_request(good.wrap_socket(sock, server_side=True), who)
server = Server(("127.0.0.1", 0), Answer); threading.Thread(target=server.serve_forever, daemon=True).start()

