#!/usr/bin/env python3
"""hub-lists: the tests that go through every route, screen and manifest and only read files (hub/lists), in about a second.

  hub-lists.py                  on this checkout as it lies; ./dev check runs it always
  hub-lists.py push <remote>    .vite-hooks/pre-push, with git's lines on stdin: on each commit that is pushed. It refuses
                                one that breaks a list, and says how to mend it. What its main has wrong already is said
                                and let through. wip/<anything> is let through, as for the stories.
It starts no program and takes no turn at a build: a test that needs one belongs in hub/, under "lists" in hub/tests.json.
"""
import os
import re
import subprocess
import sys
import tempfile

PATHS = ["hub/lists", "hub/go.mod", "hub/go.sum", "contract", ":(glob)plugins/**/*.json", "plugins/code/program/main.blood", ":(glob)ui/**/*.blood"]
ENV = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")} | {"PATH": os.environ["PATH"] + ":/opt/homebrew/bin:/usr/local/go/bin"}


def git(*args, ok=(0,)):
    run = subprocess.run(["git", *args], capture_output=True, text=True)
    if run.returncode not in ok:
        sys.exit(f"hub-lists: git {' '.join(args)}: {run.stderr}")
    return run.stdout.strip()


def faults(at):
    """What is wrong in the checkout `at`: each test with one thing it says."""
    if not os.path.isdir(f"{at}/hub/lists"):  # a branch from before them
        return []
    run = subprocess.run(["go", "test", "-count=1", "-buildvcs=false", "./lists"], cwd=f"{at}/hub", env=ENV, capture_output=True, text=True)
    if run.returncode == 0:
        return []
    found, test = [], ""
    for line in run.stdout.splitlines():
        if named := re.match(r"--- FAIL: (\w+)", line):
            test = named[1]
        elif said := re.match(r"    \w+\.go:\d+: (.*)", line):
            found.append([test, said[1]])
        elif found and line.startswith("        "):
            found[-1][1] += "\n" + line[8:]
    return [tuple(one) for one in found] or [("hub/lists", (run.stdout + run.stderr).strip())]


def faults_of(commit):
    """The same of a commit: in the checkout when that is what lies there, else in a copy of the files they read."""
    top = git("rev-parse", "--show-toplevel")
    if commit == git("rev-parse", "HEAD") and not git("status", "--porcelain", "--", *PATHS):
        return faults(top)
    with tempfile.TemporaryDirectory(prefix="hub-lists.") as at:
        files = subprocess.run(["git", "archive", commit, "--", *PATHS], cwd=top, capture_output=True)
        if files.returncode:  # one from before them
            return []
        subprocess.run(["tar", "-x", "-C", at], input=files.stdout, check=True)
        return faults(at)


def tell(found):
    for test, said in found:
        print(f"  {test}: {said}", file=sys.stderr)


if sys.argv[1:2] == ["push"]:
    rc = 0
    for line in sys.stdin:
        _, commit, to, _ = line.split()
        if set(commit) == {"0"} or to.startswith("refs/heads/wip/"):
            continue
        found = faults_of(commit)
        main = found and (git("rev-parse", "-q", "--verify", f"refs/remotes/{sys.argv[2]}/main", ok=(0, 1)) or git("rev-parse", "-q", "--verify", "refs/remotes/intra/main", ok=(0, 1)))
        base = main and git("merge-base", commit, main, ok=(0, 1))
        before = faults_of(base) if base else []
        if own := [one for one in found if one not in before]:
            print(f"pre-push: refused: {to.removeprefix('refs/heads/')} breaks a test that goes through every route or screen:", file=sys.stderr)
            tell(own)
            print("  To try again: scripts/hub-lists.py", file=sys.stderr)
            rc = 1
        elif found:
            print("pre-push: main had these wrong before; this push may go:", file=sys.stderr)
            tell(found)
    sys.exit(rc)
found = faults(os.path.dirname(os.path.dirname(os.path.realpath(__file__))))
tell(found)
sys.exit(bool(found))
