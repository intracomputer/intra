"""blood-lock.py <plugins/blood-sdk/package.lock> <workspace copy> [all]: the workspace's own package.lock.

The SDK's lock pins every package any program uses. Blood refuses one that holds a package the
program doesn't name, so the copy gets those its package.blood files name and what these need. `all`
makes program/package.blood name every one first, for the download.
"""

import os
import re
import sys

lock, folder, *every = sys.argv[1:]
with open(lock) as file:
    head, *blocks = file.read().removesuffix("  ]\n}\n").split("    LockedDep {\n")


def listed(block, field):
    found = re.search(rf"^      {field}: \[(.*)\]$", block, re.M)
    return re.findall(r'[\w.]+', found[1]) if found else []


pins = {re.search(r'name: "(.+)"', block)[1]: block for block in blocks}


def write(path, text):
    with open(f"{path}.{os.getpid()}", "w") as file:
        file.write(text)
    os.replace(f"{path}.{os.getpid()}", path)


if every:
    deps = []
    for name, block in pins.items():
        if "\n      ref: " in block:  # One a program names; the others come with it.
            ffi = ", allow_ffi: true" if "allow_ffi: true" in block else ""
            deps.append(f'Dep {{ name: "{name}", source: .Blood{ffi}, caps: [{", ".join(listed(block, "caps"))}] }}')
    write(f"{folder}/program/package.blood", f'Package {{ name: "program", deps: [{", ".join(deps)}] }}\n')

wanted = set()
for at, folders, files in os.walk(folder):
    folders[:] = [name for name in folders if name != ".blood"]
    if "package.blood" in files:
        with open(f"{at}/package.blood") as file:
            wanted |= set(re.findall(r'Dep \{ name: "([\w.]+)", source: \.Blood', file.read()))
unpinned = wanted - pins.keys()
if unpinned:
    sys.exit(f"blood: not pinned in plugins/blood-sdk/package.lock: {', '.join(sorted(unpinned))}")
left = list(wanted)
while left:
    for name in listed(pins[left.pop()], "deps"):
        if name not in wanted:
            wanted.add(name)
            left.append(name)
write(f"{folder}/package.lock", head + "".join("    LockedDep {\n" + pins[name] for name in pins if name in wanted) + "  ]\n}\n")
