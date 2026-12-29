#!/usr/bin/env python3
"""update-feed.py <Intra.dmg> <folder> [--key-file <file>]: writes <folder>/appcast.xml, the file by which an Intra on a
person's Mac learns of this version, and signs the download in it. Publishes nothing.

Who reads it is Sparkle, the updater in the browser (chrome/browser/mac/sparkle_glue.mm): it takes a version whose
CFBundleVersion is higher than its own, checks the signature against SUPublicEDKey in the app that runs, and only then opens
the download. So all is read from the app in the DMG, never typed, and there is no file when that app could not be told
from the last one or could not update itself again.

The key: Sparkle's `generate_keys` makes it once and keeps it in the keychain; it prints the public half, which is the
browser's build flag sparkle_ed_key. --key-file is for a test's made-up key. The names on GitHub follow from the version:
the release is v<version>, and holds this DMG and this appcast.xml."""

import argparse
import hashlib
import os
import plistlib
import re
import subprocess
import sys
import tempfile
import time
import urllib.request
from email.utils import formatdate
from xml.sax.saxutils import escape, quoteattr

RELEASES = "https://github.com/intracomputer/intra/releases"
# Sparkle's own tools: the last version that came with an updater to run by itself, which update-feed-test.py needs. Keys,
# signatures and the feed are as the browser's newer Sparkle has them (third_party/sparkle/README.chromium).
SPARKLE = "https://github.com/sparkle-project/Sparkle/releases/download/2.7.1/Sparkle-2.7.1.tar.xz"
SPARKLE_SUM = "f7385c3e8c70c37e5928939e6246ac9070757b4b37a5cb558afa1b0d5ef189de"
# CryptoKit answers whether the signature holds for the public key the app carries: sign_update asks only its own key.
VERIFY = """import CryptoKit
import Foundation
let a = CommandLine.arguments
guard let key = Data(base64Encoded: a[1]), let sign = Data(base64Encoded: a[2]),
  let of = try? Curve25519.Signing.PublicKey(rawRepresentation: key),
  let file = try? Data(contentsOf: URL(fileURLWithPath: a[3]), options: .alwaysMapped),
  of.isValidSignature(sign, for: file) else { exit(1) }
"""


def stop(why):
    sys.exit(f"update-feed: STOP: {why}")


def sparkle():
    """The folder of Sparkle's tools, fetched once."""
    at = os.path.expanduser(f"~/Library/Caches/intra-build/sparkle-{SPARKLE_SUM[:12]}")
    if os.path.isdir(at):
        return at
    os.makedirs(os.path.dirname(at), exist_ok=True)
    with tempfile.TemporaryDirectory(dir=os.path.dirname(at)) as work:
        with urllib.request.urlopen(SPARKLE, timeout=60) as answer:
            data = answer.read()
        if hashlib.sha256(data).hexdigest() != SPARKLE_SUM:
            stop("Sparkle's tools are not the ones this script knows")
        with open(f"{work}/s.tar.xz", "wb") as file:
            file.write(data)
        os.mkdir(f"{work}/s")
        subprocess.run(["tar", "-xf", f"{work}/s.tar.xz", "-C", f"{work}/s"], check=True)
        try:
            os.rename(f"{work}/s", at)
        except OSError:  # another run was first
            if not os.path.isdir(at):
                raise
    return at


def app_in(dmg, work):
    """Info.plist of the one app in the DMG, which is looked into without a window."""
    at = f"{work}/dmg"
    os.mkdir(at)
    until = time.monotonic() + 60
    while True:
        run = subprocess.run(["hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", at, dmg], capture_output=True, text=True)
        if run.returncode == 0:
            break
        # The Mac opens one image at a time and says so.
        if "temporarily unavailable" not in run.stderr or time.monotonic() > until:
            stop(f"{dmg} does not open: {run.stderr.strip().splitlines()[-1:]}")
        time.sleep(0.5)
    try:
        apps = [name for name in os.listdir(at) if name.endswith(".app")]
        if len(apps) != 1:
            stop(f"{dmg} holds {len(apps)} apps, not one")
        with open(f"{at}/{apps[0]}/Contents/Info.plist", "rb") as file:
            return plistlib.load(file)
    finally:
        subprocess.run(["hdiutil", "detach", "-quiet", "-force", at], check=True)


def number(version):
    return [int(part) for part in version.split(".")]


def main():
    words = argparse.ArgumentParser(usage=__doc__.split(": writes")[0])
    words.add_argument("dmg")
    words.add_argument("folder")
    words.add_argument("--key-file")
    words.add_argument("--releases", default=RELEASES, help="where the downloads lie; a test gives its own")
    words = words.parse_args()
    out = f"{words.folder}/appcast.xml"
    tools = sparkle()
    with tempfile.TemporaryDirectory() as work:
        app = app_in(words.dmg, work)
        build, version = app.get("CFBundleVersion", ""), app.get("CFBundleShortVersionString", "")
        needs, key = app.get("LSMinimumSystemVersion", ""), app.get("SUPublicEDKey", "")
        for what, value in (("CFBundleVersion", build), ("CFBundleShortVersionString", version), ("LSMinimumSystemVersion", needs)):
            if not re.fullmatch(r"\d+(\.\d+)*", value):
                stop(f"the app's {what} is {value!r}, not a version")
        if not key:
            stop("the app holds no SUPublicEDKey: whoever installs it could never update it")
        if os.path.exists(out):
            with open(out) as file:
                last = re.search(r"<sparkle:version>([\d.]+)<", file.read())
            if not last or number(build) <= number(last[1]):
                stop(f"the last version in {out} is {last and last[1]}, and {build} is not higher: no app would take it")
        name = os.path.basename(words.dmg)
        if name != f"Intra-{version}.dmg":
            stop(f"the DMG is named {name}, not Intra-{version}.dmg")
        sign = [f"{tools}/bin/sign_update", "-p", *(["--ed-key-file", words.key_file] if words.key_file else []), words.dmg]
        signed = subprocess.run(sign, check=True, capture_output=True, text=True).stdout.strip()
        with open(f"{work}/verify.swift", "w") as file:
            file.write(VERIFY)
        if subprocess.run(["xcrun", "swift", f"{work}/verify.swift", key, signed, words.dmg]).returncode:
            stop("the key that signed is not the one the app knows (SUPublicEDKey): no app would take it")
    url = f"{words.releases}/download/v{version}/{name}"
    feed = f"""<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
  <channel>
    <title>Intra</title>
    <item>
      <title>Intra {escape(version)}</title>
      <pubDate>{formatdate(time.time())}</pubDate>
      <sparkle:version>{escape(build)}</sparkle:version>
      <sparkle:shortVersionString>{escape(version)}</sparkle:shortVersionString>
      <sparkle:minimumSystemVersion>{escape(needs)}</sparkle:minimumSystemVersion>
      <sparkle:fullReleaseNotesLink>{escape(words.releases)}/tag/v{escape(version)}</sparkle:fullReleaseNotesLink>
      <enclosure url={quoteattr(url)} length="{os.path.getsize(words.dmg)}" type="application/octet-stream" sparkle:edSignature={quoteattr(signed)}/>
    </item>
  </channel>
</rss>
"""
    os.makedirs(words.folder, exist_ok=True)
    with open(f"{out}.{os.getpid()}", "w") as file:
        file.write(feed)
    os.replace(f"{out}.{os.getpid()}", out)
    print(f"update-feed: {out}: Intra {version} ({build}), macOS {needs} or later, {url}")


if __name__ == "__main__":
    main()
