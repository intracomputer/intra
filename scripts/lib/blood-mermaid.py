"""blood-mermaid.py <repo> <fonts>: the library that draws diagrams, as <fonts>/mermaid.js.

ui/assets/mermaid holds it as two halves, each a JSON string. ui/host/mac/webs.m puts it into a diagram's page.
"""

import json
import os
import sys

repo, fonts = sys.argv[1:3]
half = f"{repo}/ui/assets/mermaid/mermaid-bundle-%s.json"
whole = "".join(json.load(open(half % part, encoding="utf-8")) for part in "ab")
out = f"{fonts}/mermaid.js"
with open(f"{out}.{os.getpid()}", "w", encoding="utf-8") as to:
    to.write(whole)
os.replace(f"{out}.{os.getpid()}", out)
