"""road.py <port>, on the Windows machine, as the person: a test's hub for far-hub.mjs, which speaks to it over one
connection to 127.0.0.1:<port>, a JSON object a line. It ends, and ends its hub, once that connection does.

All of it is in %LOCALAPPDATA%\\IntraTry\\line\\<name>. What the hub keeps of the line is told as the test's own machine
would read it: the two secrets opened by DPAPI, which only this Windows user can do, and only after a look that the file
holds none in the clear."""

import base64
import ctypes
import json
import os
import socket
import subprocess
import sys
import threading
import time
from ctypes import wintypes
from pathlib import Path

base = Path(__file__).resolve().parents[3]
bundle = base / "build" / "out" / "bundle"


class Blob(ctypes.Structure):
    _fields_ = [("n", wintypes.DWORD), ("at", ctypes.POINTER(ctypes.c_char))]


def opened(name, sealed):
    def blob(data):
        return Blob(len(data), ctypes.cast(ctypes.create_string_buffer(data, len(data)), ctypes.POINTER(ctypes.c_char)))

    out = Blob()
    if not ctypes.windll.crypt32.CryptUnprotectData(ctypes.byref(blob(sealed)), None, ctypes.byref(blob(name)), None, None, 1, ctypes.byref(out)):
        return None
    clear = ctypes.string_at(out.at, out.n)
    ctypes.windll.kernel32.LocalFree(out.at)
    if clear in sealed:
        raise SystemExit(f"road: {name} is kept in the clear")
    return clear


def main(port):
    door = socket.create_server(("127.0.0.1", port))
    door.settimeout(60)
    line, _ = door.accept()
    door.close()
    line.settimeout(None)
    heard = line.makefile("r", encoding="utf-8")
    lock = threading.Lock()

    def tell(**it):
        with lock:
            line.sendall((json.dumps(it) + "\n").encode())

    first = json.loads(heard.readline())
    at = Path(os.environ["LOCALAPPDATA"]) / "IntraTry" / "line" / first["name"]
    home = at / "root" / "home"
    home.mkdir(parents=True, exist_ok=True)
    for name in ("ca.pem", "ca.der"):
        (at / name).write_bytes(base64.b64decode(first[name]))
    env = dict(os.environ, HOME=str(home), USERPROFILE=str(home), LOCALAPPDATA=str(home / "local"), APPDATA=str(home / "roaming"),
               SSL_CERT_FILE=str(at / "ca.pem"), INTRA_TEST_TRUST=f"localhost {at / 'ca.der'}", no_proxy="localhost")
    hub = subprocess.Popen([str(bundle.with_name("test-hub.exe"))], env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                           creationflags=subprocess.CREATE_NO_WINDOW)
    config = dict(first["config"], Root=str(at / "root"), Plugins=str(bundle / "plugins"), Contract=str(bundle / "contract/generated"), Path=os.environ["PATH"])
    hub.stdin.write((json.dumps({"Config": config}) + "\n").encode())
    hub.stdin.flush()
    tell(at=str(at))

    def pipe(stream, name):
        for one in stream:
            tell(**{name: one.decode("utf-8", "replace").rstrip("\r\n")})

    def kept():
        seen = {}
        while True:
            for name in ("line.json", "devices.json", "line-key", "line-credential"):
                try:
                    data = (at / "root/remote" / name).read_bytes()
                except OSError:
                    continue
                if seen.get(name) == data:
                    continue
                clear = opened(name[5:].encode(), data) if data and "." not in name else data
                if clear is not None:
                    seen[name] = data
                    tell(file=name, data=base64.b64encode(clear).decode())
            time.sleep(0.05)

    for work in ((pipe, hub.stdout, "stdout"), (pipe, hub.stderr, "stderr"), (kept,)):
        threading.Thread(target=work[0], args=work[1:], daemon=True).start()

    def ended():
        code = hub.wait()
        time.sleep(0.2)
        tell(exit=code)

    threading.Thread(target=ended, daemon=True).start()
    try:
        for text in heard:
            it = json.loads(text)
            if "stdin" in it:
                hub.stdin.write((it["stdin"] + "\n").encode())
                hub.stdin.flush()
            if "hold" in it:
                getattr(ctypes.windll.ntdll, "NtSuspendProcess" if it["hold"] else "NtResumeProcess")(wintypes.HANDLE(int(hub._handle)))
                tell(hold=it["hold"])
            if "put" in it:
                (at / it["put"]).write_bytes(base64.b64decode(it["data"]))
                tell(put=it["put"])
    except OSError:
        pass
    finally:
        hub.kill()


main(int(sys.argv[1]))
