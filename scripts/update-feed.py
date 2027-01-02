#!/usr/bin/env python3
"""update-feed.py <Intra.dmg or Intra-…-Setup.exe> <folder> [--key-file <file>]: writes <folder>/appcast.xml, the file by which an Intra on a
person's Mac learns of this version, and signs the download in it. Publishes nothing.

Who reads it is Sparkle, the updater in the browser (chrome/browser/mac/sparkle_glue.mm): it takes a version whose
CFBundleVersion is higher than its own, checks the signature against SUPublicEDKey in the app that runs, and only then opens
the download. So all is read from the app in the DMG, never typed, and there is no file when that app could not be told
from the last one or could not update itself again, whose Chromium is behind, or that has no key for the list of dangerous sites.

The key: Sparkle's `generate_keys` makes it once and keeps it in the keychain; it prints the public half, which is the
browser's build flag sparkle_ed_key. --key-file is for a test's made-up key. The names on GitHub follow from the version:
the release is v<version>, and holds this DMG and this appcast.xml.

For Windows it writes appcast-windows.xml, which WinSparkle reads (scripts/windows/installer.nsi is what it runs). What the
app is, is read from <installer>.json, which scripts/windows/app.py writes beside the installer it makes."""

import contextlib
import fcntl
import argparse
import glob
import hashlib
import json
import os
import plistlib
import re
import subprocess
import sys
import tempfile
import time
import urllib.request
from datetime import datetime
from email.utils import formatdate
from xml.sax.saxutils import escape, quoteattr

# What Chrome gives out for the Mac, since when and to how many. What a version mends is public from then on.
CHROME = "https://versionhistory.googleapis.com/v1/chrome/platforms/mac_arm64/channels/stable/versions/all/releases?order_by=starttime%20desc&page_size=100"
BEHIND = 7  # days most people may have a newer one
RELEASES = "https://github.com/intracomputer/intra/releases"
# Where a public app counts itself (count/): one without it could not be counted, so scripts/build-app.sh is told to.
COUNT = "https://count.intra.computer/v1/day"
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


@contextlib.contextmanager
def one_image():
    """The Mac opens one disk image at a time. One it refuses stays held by a helper of its own, and with a few of those none opens."""
    with open(f"{tempfile.gettempdir()}/intra-one-image", "w") as file:
        fcntl.flock(file, fcntl.LOCK_EX)
        yield


def app_in(dmg, work):
    """Info.plist of the one app in the DMG, its Chromium's version, whether it has Google's key, and where it counts itself. No window opens."""
    at = f"{work}/dmg"
    os.mkdir(at)
    with one_image():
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
                app = plistlib.load(file)
            engines = glob.glob(f"{at}/{apps[0]}/Contents/Frameworks/*.framework/Versions/*.*.*.*")
            if len(engines) != 1:
                stop(f"the app holds {len(engines)} Chromiums, not one")
            with open(f"{engines[0]}/Resources/Info.plist", "rb") as file:
                warns = bool(plistlib.load(file).get("GOOGLE_API_KEY"))
            try:
                with open(f"{at}/{apps[0]}/Contents/Resources/intra/count") as file:
                    counts = file.read().strip()
            except FileNotFoundError:
                counts = ""
            return app, os.path.basename(engines[0]), warns, counts
        finally:
            subprocess.run(["hdiutil", "detach", "-quiet", "-force", at], check=True)


def number(version):
    return [int(part) for part in version.split(".")]


def behind(chromium, chrome):
    """Why an app with this Chromium may not go out, by the list of Chrome's releases at this address; or None."""
    try:
        with urllib.request.urlopen(chrome, timeout=30) as answer:
            most = [(number(one["version"]), (time.time() - datetime.fromisoformat(one["serving"]["startTime"]).timestamp()) / 86400)
                    for one in json.load(answer)["releases"] if one.get("fraction", 0) >= 0.5]
        if not most:
            raise ValueError("the list has no version most people get")
    except (OSError, ValueError, KeyError, TypeError) as error:
        return f"can't tell whether Chromium {chromium} is new enough: {error}"
    for version, days in sorted(most, reverse=True):
        if version > number(chromium) and days > BEHIND:
            return f"the app's Chromium is {chromium}, and most of Chrome's people have {'.'.join(map(str, version))} for {days:.0f} days: what it mends is public. Merge it first"
    return None


def signed_by(tools, file, key_file, key):
    """The download's signature, once it is seen to hold for the key the app carries (the Mac's SUPublicEDKey)."""
    sign = [f"{tools}/bin/sign_update", "-p", *(["--ed-key-file", key_file] if key_file else []), file]
    signed = subprocess.run(sign, check=True, capture_output=True, text=True).stdout.strip()
    with tempfile.TemporaryDirectory() as work:
        with open(f"{work}/verify.swift", "w") as to:
            to.write(VERIFY)
        if subprocess.run(["xcrun", "swift", f"{work}/verify.swift", key, signed, file]).returncode:
            stop("the key that signed is not the one the app knows (SUPublicEDKey, on Windows update.json): no app would take it")
    return signed


def write(out, version, build, needs, url, download, signed, releases):
    lines = [f"<sparkle:version>{escape(build)}</sparkle:version>", f"<sparkle:shortVersionString>{escape(version)}</sparkle:shortVersionString>",
             *([f"<sparkle:minimumSystemVersion>{escape(needs)}</sparkle:minimumSystemVersion>"] if needs else []),
             f"<sparkle:fullReleaseNotesLink>{escape(releases)}/tag/v{escape(version)}</sparkle:fullReleaseNotesLink>",
             f'<enclosure url={quoteattr(url)} length="{os.path.getsize(download)}" type="application/octet-stream" sparkle:edSignature={quoteattr(signed)}/>']
    inside = "".join(f"\n      {line}" for line in lines)
    feed = f"""<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
  <channel>
    <title>Intra</title>
    <item>
      <title>Intra {escape(version)}</title>
      <pubDate>{formatdate(time.time())}</pubDate>{inside}
    </item>
  </channel>
</rss>
"""
    os.makedirs(os.path.dirname(out) or ".", exist_ok=True)
    with open(f"{out}.{os.getpid()}", "w") as file:
        file.write(feed)
    os.replace(f"{out}.{os.getpid()}", out)


def higher(out, build):
    if os.path.exists(out):
        with open(out) as file:
            last = re.search(r"<sparkle:version>([\d.]+)<", file.read())
        if not last or number(build) <= number(last[1]):
            stop(f"the last version in {out} is {last and last[1]}, and {build} is not higher: no app would take it")


def windows(words):
    out = f"{words.folder}/appcast-windows.xml"
    with open(f"{words.download}.json") as file:
        app = json.load(file)
    build, version, key = str(app["build"]), app["version"], app["key"]
    if not re.fullmatch(r"\d+", build) or not re.fullmatch(r"\d+(\.\d+)*", version) or not key:
        stop(f"{words.download}.json does not say the app's version, build and key")
    with open(words.download, "rb") as file:
        if hashlib.file_digest(file, "sha256").hexdigest() != app["sha256"]:
            stop(f"{words.download} is not the installer {words.download}.json was written for")
    name = os.path.basename(words.download)
    if name != f"Intra-{version}-Setup.exe":
        stop(f"the installer is named {name}, not Intra-{version}-Setup.exe")
    higher(out, build)
    signed = signed_by(sparkle(), words.download, words.key_file, key)
    url = f"{words.releases}/download/v{version}/{name}"
    write(out, version, build, None, url, words.download, signed, words.releases)
    print(f"update-feed: {out}: Intra {version} ({build}) for Windows, {url}")


def main():
    words = argparse.ArgumentParser(usage=__doc__.split(": writes")[0])
    words.add_argument("download")
    words.add_argument("folder")
    words.add_argument("--key-file")
    words.add_argument("--releases", default=RELEASES, help="where the downloads lie; a test gives its own")
    words.add_argument("--chrome", default=CHROME, help="the list of Chrome's releases; a test gives its own")
    words = words.parse_args()
    if words.download.endswith(".exe"):
        return windows(words)
    words.dmg = words.download
    out = f"{words.folder}/appcast.xml"
    tools = sparkle()
    with tempfile.TemporaryDirectory() as work:
        app, chromium, warns, counts = app_in(words.dmg, work)
        if why := behind(chromium, words.chrome):
            stop(why)
        if not warns:
            stop("the app has no Google key (build-app.sh said so): it could not warn of dangerous sites")
        build, version = app.get("CFBundleVersion", ""), app.get("CFBundleShortVersionString", "")
        needs, key = app.get("LSMinimumSystemVersion", ""), app.get("SUPublicEDKey", "")
        for what, value in (("CFBundleVersion", build), ("CFBundleShortVersionString", version), ("LSMinimumSystemVersion", needs)):
            if not re.fullmatch(r"\d+(\.\d+)*", value):
                stop(f"the app's {what} is {value!r}, not a version")
        if counts != COUNT:
            stop(f"the app counts itself at {counts or 'no address'}: make it with INTRA_COUNT={COUNT}")
        if not key:
            stop("the app holds no SUPublicEDKey: whoever installs it could never update it")
        higher(out, build)
        name = os.path.basename(words.dmg)
        if name != f"Intra-{version}.dmg":
            stop(f"the DMG is named {name}, not Intra-{version}.dmg")
        signed = signed_by(tools, words.dmg, words.key_file, key)
    url = f"{words.releases}/download/v{version}/{name}"
    write(out, version, build, needs, url, words.dmg, signed, words.releases)
    print(f"update-feed: {out}: Intra {version} ({build}), macOS {needs} or later, {url}")


if __name__ == "__main__":
    main()
