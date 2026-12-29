"""bundle-programs.py <bundle>/plugins: every program a manifest starts from its folder is in it."""

import glob
import json
import os
import sys

lost = []
for manifest in sorted(glob.glob(f"{sys.argv[1]}/*/plugin.json")):
    folder = os.path.dirname(manifest)
    with open(manifest) as file:
        programs = json.load(file).get("programs", {})
    for program in programs.values():
        for word in program.get("command", []):
            if word.startswith("./") and not os.access(os.path.join(folder, word), os.X_OK):
                lost.append(f"{os.path.basename(folder)}: {word}")
if lost:
    sys.exit(f"build-intra-bundle: programs named by a manifest and not built into the bundle: {', '.join(lost)}")
