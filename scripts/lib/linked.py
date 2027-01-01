"""linked.py <program or library>...: names each library they ask for that is not the system's own, and each one that cannot be
read, and ends with 1 when there is one. The Mac is asked with otool, Linux with ldd, where a library beside the program
is the app's own, and licences.py holds it to NOTICE with the rest of the folder."""

import os
import re
import subprocess
import sys


def on_linux(binary):
    # Without this machine's own search path, which the person's does not have.
    env = {k: v for k, v in os.environ.items() if not k.startswith("LD_")}
    asked = subprocess.run(["ldd", binary], capture_output=True, text=True, env=env)
    if asked.returncode or "=>" not in asked.stdout:
        wrong.append(f"{binary}: the libraries it asks for cannot be read")
        return
    # `name => where (address)`, or a path alone for one that was linked by its path.
    for line in asked.stdout.splitlines():
        name, arrow, path = re.sub(r" \(0x[0-9a-f]+\)$", "", line.strip()).partition(" => ")
        path = path if arrow else name
        if path == "not found":
            wrong.append(f"{name}: a program of ours needs it and it is not there")
        elif path.startswith("/") and not os.path.realpath(path).startswith(("/usr/lib/", "/usr/lib64/")) and os.path.dirname(os.path.realpath(path)) != os.path.dirname(os.path.realpath(binary)):
            wrong.append(f"{path}: a program of ours needs it and it is not the system's")


wrong = []
for binary in sys.argv[1:]:
    if sys.platform == "linux":
        on_linux(binary)
        continue
    asked = lambda what: subprocess.run(["otool", what, binary], capture_output=True, text=True).stdout.splitlines()
    itself, lines = asked("-D"), asked("-L")
    if not lines or not lines[0].endswith(":"):
        wrong.append(f"{binary}: the libraries it asks for cannot be read")
    for line in lines:
        library = line.strip().split(" (compat")[0]
        if line.startswith("\t") and library not in itself and not library.startswith(("/usr/lib/", "/System/Library/")):
            wrong.append(f"{library}: a program of ours needs it and it is not the Mac's")
if wrong:
    sys.exit("\n".join(dict.fromkeys(wrong)))
