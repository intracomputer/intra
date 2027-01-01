"""blood-served.py <repo> <plug-in> <out>: the route sets a Blood program is built to serve.

A plug-in with a routes.json has a set of its own, which the SDK reads as the program runs. One that
provides a set of the app's contract (plugins/agents: providers) has that set's version and names
compiled in, from contract/generated, so an older build is refused and never half works.
"""

import json
import os
import sys

repo, plugin, out = sys.argv[1:]


def served():
    if not plugin or os.path.exists(f"{plugin}/routes.json") or not os.path.exists(f"{plugin}/plugin.json"):
        return ""
    with open(f"{plugin}/plugin.json") as file:
        provides = [name.split("@")[0] for name in json.load(file).get("provides", [])]
    sets = []
    for name in provides:
        path = f"{repo}/contract/generated/{name}/catalogue.json"
        if not os.path.exists(path):
            sys.exit(f"blood: {path} is not there. Run: ./dev setup")
        with open(path) as file:
            made = json.load(file)
        sets.append({"set": made["set"], "version": made["version"], "routes": [r["name"] for r in made["routes"]]})
    return json.dumps({"sets": sets}, separators=(",", ":")) if sets else ""


text = f"""/// Written by scripts/lib/blood-served.py.
namespace intra

/// What `program.routes` answers; empty when the plug-in's routes.json says it.
const SERVED: str = {json.dumps(served())}
"""
with open(f"{out}.{os.getpid()}", "w") as file:
    file.write(text)
os.replace(f"{out}.{os.getpid()}", out)
