#!/usr/bin/env python3
"""That an app takes the file update-feed.py makes, and only a true one. A made-up app, a made-up key and Sparkle's own
updater, over 127.0.0.1: version 1.0 becomes 1.1; it stays 1.0 when the download was
changed on the way; and the script makes no file for a version no app would take. Opens no window, touches no keychain."""

import concurrent.futures
import contextlib
import functools
import http.server
import importlib.util
import os
import plistlib
import shutil
import subprocess
import sys
import tempfile
import threading

HERE = os.path.dirname(os.path.abspath(__file__))
loaded = importlib.util.spec_from_file_location("feed", f"{HERE}/update-feed.py")
feed = importlib.util.module_from_spec(loaded)
loaded.loader.exec_module(feed)
ID = f"test.intra.update-feed-{os.getpid()}"  # and the case, as Sparkle does one thing at a time for each app
KEYS = """import CryptoKit
import Foundation
for _ in 0..<2 {
  let key = Curve25519.Signing.PrivateKey()
  print(key.rawRepresentation.base64EncodedString(), key.publicKey.rawRepresentation.base64EncodedString())
}
"""
bad = 0


def say(name, ok, more=""):
    global bad
    bad += not ok
    print(f"{'PASS' if ok else 'FAIL'}: {name}{'' if ok else ': ' + more}")


def app(at, name, version, key, needs="15.0"):
    os.makedirs(f"{at}/Intra.app/Contents/MacOS")
    with open(f"{at}/Intra.app/Contents/MacOS/Intra", "w") as file:
        file.write("#!/bin/sh\n")
    os.chmod(f"{at}/Intra.app/Contents/MacOS/Intra", 0o755)
    about = {"CFBundleIdentifier": f"{ID}.{name}", "CFBundleName": "Intra", "CFBundleExecutable": "Intra", "CFBundlePackageType": "APPL", "CFBundleVersion": version,
             "CFBundleShortVersionString": version, "LSMinimumSystemVersion": needs, "LSUIElement": True,
             "SUVerifyUpdateBeforeExtraction": True}  # as build/apple/tweak_info_plist.py of the browser writes it
    with open(f"{at}/Intra.app/Contents/Info.plist", "wb") as file:
        plistlib.dump(about | ({"SUPublicEDKey": key} if key else {}), file)
    return f"{at}/Intra.app"


def dmg(work, name, *of):
    """The release of one version as GitHub serves it: <releases>/download/v<version>/Intra-<version>.dmg."""
    app(f"{work}/{name}/in", name, *of)
    folder = f"{work}/{name}/releases/download/v{of[0]}"
    os.makedirs(folder)
    subprocess.run(["hdiutil", "create", "-quiet", "-srcfolder", f"{work}/{name}/in", "-volname", "Intra", "-format", "UDZO", f"{folder}/Intra-{of[0]}.dmg"], check=True)
    return f"{folder}/Intra-{of[0]}.dmg"


def make(file, folder, key, releases="https://example.com"):
    run = subprocess.run([sys.executable, f"{HERE}/update-feed.py", file, folder, "--key-file", key, "--releases", releases], capture_output=True, text=True)
    return run.returncode, run.stdout + run.stderr


def main():
    tools = feed.sparkle()
    work = tempfile.mkdtemp()
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(http.server.SimpleHTTPRequestHandler, directory=work))
    http.server.SimpleHTTPRequestHandler.log_message = lambda *_: None
    threading.Thread(target=server.serve_forever, daemon=True).start()
    here = f"http://127.0.0.1:{server.server_port}"
    try:
        with open(f"{work}/keys.swift", "w") as file:
            file.write(KEYS)
        lines = subprocess.run(["xcrun", "swift", f"{work}/keys.swift"], check=True, capture_output=True, text=True).stdout.split("\n")
        (secret, public), (other, _) = lines[0].split(), lines[1].split()
        for name, value in (("key", secret), ("other", other)):
            with open(os.open(f"{work}/{name}", os.O_CREAT | os.O_WRONLY, 0o600), "w") as file:
                file.write(value)

        def publish(name, version, needs="15.0", spoil=False):
            file = dmg(work, name, version, public, needs)
            code, said = make(file, f"{work}/{name}/feed", f"{work}/key", f"{here}/{name}/releases")
            if code:
                raise RuntimeError(said)
            if spoil:
                with open(file, "r+b") as of:
                    of.seek(100)
                    byte = of.read(1)
                    of.seek(100)
                    of.write(bytes([byte[0] ^ 1]))

        def update(name):
            """What an installed 1.0 is after Sparkle has read the feed of this name, and what Sparkle said."""
            mine = app(f"{work}/{name}/installed", name, "1.0", public)
            run = subprocess.run([f"{tools}/sparkle.app/Contents/MacOS/sparkle", mine, "--check-immediately", "--verbose", "--feed-url", f"{here}/{name}/feed/appcast.xml"],
                                 capture_output=True, text=True, timeout=120)
            with open(f"{mine}/Contents/Info.plist", "rb") as of:
                return plistlib.load(of)["CFBundleVersion"], f"{run.returncode} {run.stdout}{run.stderr}"

        cases = [("an installed 1.0 becomes 1.1", ("good", "1.1"), "1.1", ""),
                 ("a download changed on the way is refused", ("spoiled", "1.2", "15.0", True), "1.0", "improperly signed"),
                 ("an older version is not taken", ("older", "0.9"), "1.0", ""),
                 ("a version for a later macOS is not taken", ("newer-mac", "1.3", "99.0"), "1.0", "")]
        with concurrent.futures.ThreadPoolExecutor(len(cases)) as pool:
            # All feeds first: the Mac opens one disk image at a time, and Sparkle does not wait for its turn.
            list(pool.map(lambda case: publish(*case[1]), cases))
            for (name, _, wanted, word), (is_, said) in zip(cases, pool.map(lambda case: update(case[1][0]), cases)):
                say(name, is_ == wanted and word in said, f"{is_} {said}")

        good = f"{work}/good/releases/download/v1.1/Intra-1.1.dmg"
        tries = [("no file for a version that does not rise", lambda: make(good, f"{work}/good/feed", f"{work}/key"), "is not higher"),
                 ("no file signed by a key the app does not know", lambda: make(shutil.copy(good, f"{work}/Intra-1.1.dmg"), f"{work}/x", f"{work}/other"), "SUPublicEDKey"),
                 ("no file for an app that could not update again", lambda: make(dmg(work, "keyless", "1.1", None), f"{work}/x", f"{work}/key"), "never update")]
        with concurrent.futures.ThreadPoolExecutor(len(tries)) as pool:
            for (name, _, word), (code, said) in zip(tries, pool.map(lambda one: one[1](), tries)):
                say(name, code and word in said and not os.path.exists(f"{work}/x"), said)
    finally:
        server.shutdown()
        shutil.rmtree(work)
        # What Sparkle kept under the made-up apps' own names.
        for name in ("good", "spoiled", "older", "newer-mac"):
            subprocess.run(["defaults", "delete", f"{ID}.{name}"], capture_output=True)
            shutil.rmtree(os.path.expanduser(f"~/Library/Caches/{ID}.{name}"), ignore_errors=True)
            with contextlib.suppress(FileNotFoundError):
                os.remove(os.path.expanduser(f"~/Library/Preferences/{ID}.{name}.plist"))
    sys.exit(bool(bad))


if __name__ == "__main__":
    main()
