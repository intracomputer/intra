"""blood-ffi.py <workspace>: every package with `ffi` is still allowed to call C.

Blood allows it only to a package that one nobody depends on reaches over `allow_ffi: true` dependencies alone.
One new dependency without the word breaks the tests of the package it names, far from the line that is wrong."""
import re
import sys
from pathlib import Path

root = Path(sys.argv[1])
packages = {}
for file in root.glob("**/package.blood"):
    if ".blood" in file.relative_to(root).parts:
        continue
    text = re.sub(r"^\s*//.*$", "", file.read_text(), flags=re.M)
    name = re.search(r'^    name: "([^"]+)"', text, re.M)
    if name:
        packages[name[1]] = (file, text)

deps = {name: re.findall(r'Dep \{ name: "([^"]+)"([^}]*)\}', text) for name, (_, text) in packages.items()}
used = {dep for all_of in deps.values() for dep, _ in all_of}
reached = set()
walk = [name for name in packages if name not in used]
while walk:
    name = walk.pop()
    if name in packages and name not in reached:
        reached.add(name)
        walk += [dep for dep, rest in deps[name] if "allow_ffi: true" in rest]

wrong = [
    f'{file.relative_to(root)}: write Dep {{ name: "{dep}", allow_ffi: true }}, or {dep} may not call the window'
    for name, (_, text) in packages.items()
    if re.search(r"^    ffi:", text, re.M) and name not in reached
    for file, user in ((packages[user][0], user) for user in packages)
    for dep, rest in deps[user]
    if dep == name and "allow_ffi: true" not in rest
]
if wrong:
    sys.exit("\n".join(sorted(wrong)))
