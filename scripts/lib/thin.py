"""thin.py [--dry-run] [--unless-since <hours> <stamp>] <folder>...: what a drive leaves beside its pictures goes after a day.

Part of scripts/reap.sh, for runs/keep and the agents' scratch folders. A film or a picture is kept to be looked at; the home, the
profile, the hub's root and the app copy that made it are 300 MB each and nobody opens them again (51 GB in 400 folders,
2026-12-24). Both places also hold what people put there by hand, so only what our tools made is touched, known by its shape
(made): a drive's folder, a Blood store and a test copy of an app. In a drive's folder pictures, films, logs and notes stay (STAYS).
All of it stays while something in it is younger than a day or a process is in it, and when a real repository is in it, one whose
remote or main folder is elsewhere: that one is named.

With --unless-since nothing happens when the last time was fewer hours ago; <stamp> is that time. Prints what it took and how much
that was. Proof: scripts/thin-test.sh.
"""

import os
import re
import subprocess
import sys
import time

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from claim import runs_from  # noqa: E402

STAYS = re.compile(r"\.(png|jpe?g|gif|webp|heic|mp4|mov|webm|log|txt|md|tsv|csv|patch|diff)$", re.I)
APPS = ("Intra.app", "Chromium.app", "Intra Staging.app")
DAY = float(os.environ.get("INTRA_THIN_SECS") or 86400)
DEEP = 6  # how far down a drive's folder is looked for


def in_use():
    """Every command line and every process's folder, as one text."""
    said = subprocess.run(["ps", "-axww", "-o", "command="], capture_output=True, text=True, errors="replace").stdout
    return said + subprocess.run(["lsof", "-d", "cwd", "-Fn"], capture_output=True, text=True, errors="replace").stdout


def elsewhere(top, folder, names):
    """The repository here that is not of this folder's own making, or None."""
    if ".git" not in names:
        return None
    git = os.path.join(folder, ".git")
    try:
        if os.path.isfile(git):
            with open(git, errors="replace") as file:
                to = file.read().removeprefix("gitdir:").strip()
            return None if os.path.realpath(os.path.join(folder, to)).startswith(os.path.realpath(top) + "/") else to
        with open(f"{git}/config", errors="replace") as file:
            urls = re.findall(r"^\s*url = (.*)$", file.read(), re.M)
    except OSError as why:
        return f"{git}, which cannot be read ({why.strerror})"
    for url in urls:
        at = url.removeprefix("file://")
        # Only a plain path can lie in this folder: joined to it, `git@host:one/two` and `https://host` look as if they did.
        if ":" in at or not os.path.realpath(os.path.join(folder, at)).startswith(os.path.realpath(top) + "/"):
            return url
    return None


def thin(top, whole=False):
    """(files that go, their size), of one folder; None when something in it is younger than a day; a text when a real repository is
    in it. `whole`: nothing stays, as of an app or a store."""
    files, size, since = [], 0, time.time() - DAY
    for folder, inner, names in os.walk(top):
        real = elsewhere(top, folder, inner + names)
        if real:
            return f"a repository of {real}"
        app = whole or any(f"/{name}/" in f"{folder}/" for name in APPS)
        for name in names + [one for one in inner if os.path.islink(os.path.join(folder, one))]:
            path = os.path.join(folder, name)
            try:
                at = os.lstat(path)
            except OSError:
                continue
            # When it came here, not when it was written: a copy keeps the time of what it was copied from.
            if at.st_ctime > since:
                return None
            if app or not STAYS.search(name):
                files.append(path)
                size += at.st_blocks * 512
    return files, size


def made(root):
    """(folder, whether all of it goes), of what our tools made under `root`."""
    for folder, inner, names in os.walk(root):
        inner[:] = [one for one in inner if one != ".git" and not os.path.islink(os.path.join(folder, one))]
        # A drive's folder: its flows, the parts it was split into, or the run of an app with its home, profile and hub's root.
        run = os.path.basename(folder) == "run" and {"home", "prof", "root"} & set(inner)
        if folder != root and ("flows.zsh" in names or "shards" in inner or run):
            inner[:] = []
            yield folder, False
            continue
        for one in [one for one in inner if one in APPS or one == ".blood"]:
            inner.remove(one)
            yield os.path.join(folder, one), True
        if folder[len(root) :].count("/") >= DEEP:
            inner[:] = []


def main():
    words, dry = sys.argv[1:], "--dry-run" in sys.argv
    if dry:
        words.remove("--dry-run")
    if words[0] == "--unless-since":
        hours, stamp, words = float(words[1]), words[2], words[3:]
        if not dry:
            if os.path.exists(stamp) and time.time() - os.path.getmtime(stamp) < hours * 3600:
                return
            # First of all: another one that starts now does not walk the same folders.
            with open(stamp, "w"):
                pass
            os.utime(stamp)
    used, all_of = in_use(), 0
    for root in words:
        for at, whole in made(root):
            if at in used:
                continue
            found = thin(at, whole)
            if isinstance(found, str):
                print(f"reap: keeping {at} ({found})")
            if not isinstance(found, tuple) or not found[0]:
                continue
            if runs_from(at):  # asked again, there and then: one may have started since, or by a link to it
                print(f"reap: keeping {at} (a process runs from it)")
                continue
            files, size = found
            if not dry:
                for path in files:
                    try:
                        os.unlink(path)
                    except OSError as why:
                        print(f"reap: could not remove {path}: {why.strerror}")
                for folder, _, _ in os.walk(at, topdown=False):
                    try:
                        os.rmdir(folder)
                    except OSError:
                        pass  # something stays in it
            all_of += size
            print(f"reap: {'would take' if dry else 'took'} {size / 2**20:.0f} MB of {len(files)} files out of {at}", flush=True)
    print(f"reap: {'would take' if dry else 'took'} {all_of / 2**30:.1f} GB beside pictures, films, logs and notes")


if __name__ == "__main__":
    main()
