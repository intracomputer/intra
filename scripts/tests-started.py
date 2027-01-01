#!/usr/bin/env python3
"""tests-started: every test is started by a command. In a second; ./dev check runs it always.

It goes from ./dev to each file that a line of code there names, and on from those. A test, a proof or a walk of
the app that this does not reach is one that nobody runs: twelve of the hub's had not run for weeks behind a build tag,
and ten walks of the app were only ever started by hand (2026-12-24). What a command finds by its place needs no name (FOUND).
"""
import os
import re
import subprocess
import sys

REPO = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
# Where commands begin. `qa` is what ./dev hands over to.
ROOTS = re.compile(r"^(dev|scripts/qa\.py)$")
TEST = re.compile(r"([._-]tests?\.(sh|zsh|py|mjs|js|ts|tsx|c|m|mm|go|blood)|(^|/)(test|try)[^/]*\.(sh|zsh|py)|^ui/host/try/[^/]+\.(sh|py))$")
CODE = re.compile(r"(^dev|\.(sh|zsh|py|mjs|js|ts|c|m|h|go|blood))$")
WALK = re.compile(r"^ui/host/try/\w+\.py$")
# Started by where they lie, by the command named.
FOUND = {
    r"^hub/.*_test\.go$": "scripts/hub-tests.sh, which fails on a file that Go leaves out",
    r"^scripts/.*\.test\.ts$": "./dev check, scripts-tests",
    r"_tests\.blood$": "./dev check, the package's own tests; it has to lie in a package",
    r"^plugins/[^/]+/test/": "the hub's tests start a program's stand-ins by its folder",
    r"^(accounts|count|relay)/test/": "npm test in that folder",
    r"^ui/webline/test/": "scripts/line-road.sh",
    r"^web/test/": "scripts/web-road.sh",
}
# What no command may or need start, and why.
BY_HAND = {
    "plugins/computer/try/try.py": "it opens a window and macOS may ask: only by the person's word, with them at the Mac",
    "ui/host/try/chat.sh": "a tool: pictures of a long chat, and how long its frames take",
    "ui/host/try/real.sh": "a tool: pictures of the window over a real hub",
    "ui/host/try/run.sh": "a tool: pictures of the window, and its frames in a turn from dark to light (ui/README.md)",
    "ui/host/try/web_real.py": "it plays videos of other people's sites, so it needs the net: after a change of web_film_mac.m",
}


def files():
    return subprocess.run(["git", "-C", REPO, "ls-files", "-co", "--exclude-standard"], capture_output=True, text=True, check=True).stdout.splitlines()


def code(path):
    """Its text without the lines that are only a comment."""
    try:
        with open(f"{REPO}/{path}", encoding="utf-8") as file:
            return "\n".join(line for line in file if not re.match(r"\s*(#(?!\s*(import|include))|//|\*)", line))
    except (OSError, UnicodeDecodeError):
        return ""


def main():
    all_files = [f for f in files() if os.path.isfile(f"{REPO}/{f}")]
    packages = {os.path.dirname(f) for f in all_files if f.endswith("package.blood")}
    by_name = {}
    for f in all_files:
        if CODE.search(f):
            by_name.setdefault(os.path.basename(f), []).append(f)
    lost = []
    found = set()
    for f in all_files:
        if any(re.search(shape, f) for shape in FOUND):
            at = os.path.dirname(f)
            while at and at not in packages:
                at = os.path.dirname(at)
            if f.endswith("_tests.blood") and not at:
                lost.append((f, "it lies in no package, so no `scripts/blood.sh test` takes it. Mend: move it beside the package.blood of what it tests"))
            found.add(f)
    # A walk of the app says so itself, and scripts/ui-walks.sh plays each.
    found |= {f for f in all_files if WALK.match(f) and f"TRY={os.path.basename(f)}" in open(f"{REPO}/{f}", encoding="utf-8").read()}
    reached, left = set(), [f for f in all_files if ROOTS.match(f)] + sorted(found)
    imports = re.compile(r"^\s*(?:from|import) (\w+)", re.M)
    word = re.compile(r"\w[\w.-]*\.(?:sh|zsh|py|mjs|js|ts|c|m|h|go)\b")
    while left:
        f = left.pop()
        if f not in reached:
            reached.add(f)
            text = code(f)
            names = set(word.findall(text)) | ({f"{name}.py" for name in imports.findall(text)} if f.endswith(".py") else set())
            left += [one for name in names for one in by_name.get(name, []) if one not in reached]
    lost += [(f, "no command starts it. Mend: name it where ./dev check starts such tests, or delete it") for f in all_files if TEST.search(f) and f not in reached and f not in BY_HAND]
    gone = [f for f in BY_HAND if f not in all_files]
    for f, why in sorted(lost):
        print(f"  {f}: {why}", file=sys.stderr)
    for f in gone:
        print(f"  {f}: is no more. Mend: take it out of BY_HAND in scripts/tests-started.py", file=sys.stderr)
    return bool(lost or gone)


sys.exit(main())
