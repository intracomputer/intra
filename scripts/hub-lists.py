#!/usr/bin/env python3
"""hub-lists: the tests that go through every route, screen and manifest and only read files (hub/lists), in about a second.

  hub-lists.py    on this checkout as it lies; ./dev check --full runs it

It starts no program: a test that needs one belongs in hub/.
"""
import os
import re
import subprocess
import sys

ENV = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")} | {"PATH": os.environ["PATH"] + ":/opt/homebrew/bin:/usr/local/go/bin"}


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


def tell(found):
    for test, said in found:
        print(f"  {test}: {said}", file=sys.stderr)


found = faults(os.path.dirname(os.path.dirname(os.path.realpath(__file__))))
tell(found)
sys.exit(bool(found))
