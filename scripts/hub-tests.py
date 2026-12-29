#!/usr/bin/env python3
"""hub-tests: which of the hub's tests a change runs, as a `go test -run` pattern (nothing when none).

hub/tests.json says which test files belong to a plug-in and which paths are that plug-in's. Every
test file it does not name is the hub's own: those run for the hub's code, and every
manifest or contract, which the hub reads. A changed test file runs its own group. A changed plugin.json
runs every group with a test that loads that plug-in: one more need there and the hub refuses it wherever
a test does not bring what it needs. A change outside hub/ and the manifests runs no group.

Its "lists" are the tests that ask a hub for every route or field, each with the paths it goes through:
one of those changed runs it, whatever else did. Those that only read files are in hub/lists, and always run.
Usage: hub-tests.py <touched path>...
"""
import json
import re
import sys
from fnmatch import fnmatch
from pathlib import Path

HUB = Path(__file__).resolve().parent.parent / "hub"
READ = re.compile(r"^(contract/|plugins/.*(plugin|routes)\.json$)")
MANIFEST = re.compile(r"^plugins/([^/]+)/plugin\.json$")
# What a test calls to go through all of them.
LISTING = re.compile(r'lists\.(Routes|Uses)\(|browserReads\(t|"\.\./ui')

groups = json.loads((HUB / "tests.json").read_text())
lists = groups.pop("lists")


def owner(test):
    name = test.name.removesuffix("_test.go")
    return next((g for g, one in groups.items() if any(fnmatch(name, t) for t in one["tests"])), "hub")


def loading(plugin):
    """The groups with a test that loads the plug-in; all of them for one the tests' helper always loads."""
    if f'"{plugin}"' in (HUB / "helpers_test.go").read_text():
        return {"hub", *groups}
    return {owner(t) for t in HUB.glob("*_test.go") if f'plugins/{plugin}"' in t.read_text()}


def of(path):
    if "/house/" in path:
        return set()
    if path.startswith("hub/") and path.endswith("_test.go"):
        return {owner(Path(path))}
    found = {g for g, one in groups.items() if path.startswith(tuple(one["of"]))}
    if READ.match(path) or (path.startswith("hub/") and not found):
        found.add("hub")
    if manifest := MANIFEST.match(path):
        found |= loading(manifest[1])
    return found


tests = {t: re.findall(r"^func (Test\w+)\(\w+ \*testing\.T\)", t.read_text(), re.M) for t in sorted(HUB.glob("*_test.go"))}
every = {n for names in tests.values() for n in names}
if gone := [n for n in lists if n not in every]:
    sys.exit(f"hub-tests: hub/tests.json lists {', '.join(gone)}, which no test in hub/ is named: take the line out, or write its new name")

for file in tests:
    for name, body in re.findall(r"^func (Test\w+)\((.*?)(?=^func |\Z)", file.read_text(), re.M | re.S):
        if LISTING.search(body) and name not in lists:
            sys.exit(f"hub-tests: {name} ({file.name}) goes through every route or screen: add it to \"lists\" in hub/tests.json with the paths it goes through, or move it to hub/lists if it only reads files")

touched = sys.argv[1:]
names = {n for n, paths in lists.items() if any(fnmatch(t, p) for t in touched for p in paths)}
if any(t.startswith("hub/") or MANIFEST.match(t) for t in touched):
    run = set().union(*map(of, touched))
    names |= {n for t, its in tests.items() if owner(t) in run for n in its}
if names:
    print("^(" + "|".join(sorted(names)) + ")$")
