#!/usr/bin/env python3
"""That an app takes the file update-feed.py makes, and only a true one. A made-up app, a made-up key and Sparkle's own
updater, over 127.0.0.1: version 1.0 becomes 1.1; it stays 1.0 when the download was
changed on the way; and the script makes no file for a version no app would take. Opens no window, touches no keychain."""

import concurrent.futures
import contextlib
import functools
import http.server
import importlib.util
import json
import os
import plistlib
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from datetime import datetime, timedelta, timezone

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


def app(at, name, version, key, needs="15.0", chromium="159.0.10.9", google="made-up"):
    os.makedirs(f"{at}/Intra.app/Contents/MacOS")
    with open(f"{at}/Intra.app/Contents/MacOS/Intra", "w") as file:
        file.write("#!/bin/sh\n")
    os.chmod(f"{at}/Intra.app/Contents/MacOS/Intra", 0o755)
    about = {"CFBundleIdentifier": f"{ID}.{name}", "CFBundleName": "Intra", "CFBundleExecutable": "Intra", "CFBundlePackageType": "APPL", "CFBundleVersion": version,
             "CFBundleShortVersionString": version, "LSMinimumSystemVersion": needs, "LSUIElement": True,
             "SUVerifyUpdateBeforeExtraction": True}  # as build/apple/tweak_info_plist.py of the browser writes it
    with open(f"{at}/Intra.app/Contents/Info.plist", "wb") as file:
        plistlib.dump(about | ({"SUPublicEDKey": key} if key else {}), file)
    engine = f"{at}/Intra.app/Contents/Frameworks/Intra Framework.framework/Versions/{chromium}/Resources"
    os.makedirs(engine)
    with open(f"{engine}/Info.plist", "wb") as file:
        plistlib.dump({"GOOGLE_API_KEY": google} if google else {}, file)
    if name != "ours":  # one that was not made for the public
        os.makedirs(f"{at}/Intra.app/Contents/Resources/intra")
        with open(f"{at}/Intra.app/Contents/Resources/intra/count", "w") as file:
            file.write(feed.COUNT)
    return f"{at}/Intra.app"


def dmg(work, name, *of):
    """The release of one version as GitHub serves it: <releases>/download/v<version>/Intra-<version>.dmg."""
    app(f"{work}/{name}/in", name, *of)
    folder = f"{work}/{name}/releases/download/v{of[0]}"
    os.makedirs(folder)
    with feed.one_image():
        subprocess.run(["hdiutil", "create", "-quiet", "-srcfolder", f"{work}/{name}/in", "-volname", "Intra", "-format", "UDZO", f"{folder}/Intra-{of[0]}.dmg"], check=True)
    return f"{folder}/Intra-{of[0]}.dmg"


def make(file, folder, key, releases="https://example.com"):
    # Beside the folder with the DMGs' work: what Chrome gave out, and how many days ago.
    chrome = f"file://{os.path.dirname(key)}/chrome.json"
    run = subprocess.run([sys.executable, f"{HERE}/update-feed.py", file, folder, "--key-file", key, "--releases", releases, "--chrome", chrome], capture_output=True, text=True)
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

        with open(f"{work}/chrome.json", "w") as file:
            json.dump({"releases": [{"version": v, "fraction": part, "serving": {"startTime": (datetime.now(timezone.utc) - timedelta(days=days)).isoformat()}} for v, part, days in
                                    (("160.0.1.1", 0.005, 30), ("159.0.10.12", 1, 2), ("159.0.10.9", 0.99, 9), ("158.0.9.9", 1, 40))]}, file)
        for name, chromium, word in (("a Chromium most people have for long is new enough", "159.0.10.9", None),
                                     ("one that misses a public fix is not", "159.0.10.8", "159.0.10.9 for 9 days"), ("nor one a whole Chromium behind", "158.0.9.9", "159.0.10.9")):
            why = feed.behind(chromium, f"file://{work}/chrome.json")
            say(name, why is None if word is None else word in (why or ""), str(why))
        say("with no list nobody can tell", "can't tell" in (feed.behind("159.0.10.9", f"file://{work}/none") or ""))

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

        def update(name, was="1.0"):
            """What an installed one is after Sparkle has read the feed of this name, and what Sparkle said."""
            mine = app(f"{work}/{name}/installed", name, was, public)
            run = subprocess.run([f"{tools}/sparkle.app/Contents/MacOS/sparkle", mine, "--check-immediately", "--verbose", "--feed-url", f"{here}/{name}/feed/appcast.xml"],
                                 capture_output=True, text=True, timeout=120)
            with open(f"{mine}/Contents/Info.plist", "rb") as of:
                return plistlib.load(of)["CFBundleVersion"], f"{run.returncode} {run.stdout}{run.stderr}"

        cases = [("an installed 1.0 becomes 1.1", ("good", "1.1"), "1.1", ""),
                 ("a download changed on the way is refused", ("spoiled", "1.2", "15.0", True), "1.0", "improperly signed"),
                 ("an older version is not taken", ("older", "0.9"), "1.0", ""),
                 ("a version for a later macOS is not taken", ("newer-mac", "1.3", "99.0"), "1.0", ""),
                 ("nor any by an app of ./dev deploy (deploy.sh)", ("deployed", "1798999999"), "91798701220", "")]
        with concurrent.futures.ThreadPoolExecutor(len(cases)) as pool:
            # All feeds first: the Mac opens one disk image at a time, and Sparkle does not wait for its turn.
            list(pool.map(lambda case: publish(*case[1]), cases))
            for (name, _, wanted, word), (is_, said) in zip(cases, pool.map(lambda case: update(case[1][0], case[2] if case[1][0] == "deployed" else "1.0"), cases)):
                say(name, is_ == wanted and word in said, f"{is_} {said}")

        good = f"{work}/good/releases/download/v1.1/Intra-1.1.dmg"
        tries = [("no file for a version that does not rise", lambda: make(good, f"{work}/good/feed", f"{work}/key"), "is not higher"),
                 ("no file signed by a key the app does not know", lambda: make(shutil.copy(good, f"{work}/Intra-1.1.dmg"), f"{work}/x", f"{work}/other"), "SUPublicEDKey"),
                 ("no file for an app that could not update again", lambda: make(dmg(work, "keyless", "1.1", None), f"{work}/x", f"{work}/key"), "never update"),
                 ("no file for an app whose Chromium misses a public fix", lambda: make(dmg(work, "behind", "1.1", public, "15.0", "159.0.10.8"), f"{work}/x", f"{work}/key"), "what it mends is public"),
                 ("no file for an app that can't warn of dangerous sites", lambda: make(dmg(work, "warnless", "1.1", public, "15.0", "159.0.10.9", None), f"{work}/x", f"{work}/key"), "no Google key"),
                 ("no file for an app that is not counted", lambda: make(dmg(work, "ours", "1.1", public), f"{work}/x", f"{work}/key"), "INTRA_COUNT")]
        with concurrent.futures.ThreadPoolExecutor(len(tries)) as pool:
            for (name, _, word), (code, said) in zip(tries, pool.map(lambda one: one[1](), tries)):
                say(name, code and word in said and not os.path.exists(f"{work}/x"), said)
    finally:
        server.shutdown()
        shutil.rmtree(work)
        # What Sparkle kept under the made-up apps' own names.
        for name in ("good", "spoiled", "older", "newer-mac", "deployed"):
            subprocess.run(["defaults", "delete", f"{ID}.{name}"], capture_output=True)
            shutil.rmtree(os.path.expanduser(f"~/Library/Caches/{ID}.{name}"), ignore_errors=True)
            with contextlib.suppress(FileNotFoundError):
                os.remove(os.path.expanduser(f"~/Library/Preferences/{ID}.{name}.plist"))
    sys.exit(bool(bad))


if __name__ == "__main__":
    main()
