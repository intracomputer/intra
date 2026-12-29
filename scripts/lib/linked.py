"""linked.py <program or library>...: names each library they ask for that is not the Mac's own, and each one that cannot be read, and
ends with 1 when there is one."""

import subprocess
import sys

wrong = []
for binary in sys.argv[1:]:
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
