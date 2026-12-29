#!/usr/bin/env python3
"""licences.py: writes licences.json beside it: whose code is in our copy of mermaid, and each one's licence.

mermaid's published bundle is hundreds of files of some sixty packages in one. Its source map says which, with their
versions; each one's licence is read from the package itself. Run it (it reads registry.npmjs.org) whenever the two
halves change: `of` is the sum of the halves it was made for, and scripts/lib/licences.py refuses any other.
"""

import concurrent.futures
import hashlib
import io
import json
import os
import re
import sys
import tarfile
import urllib.request

here = os.path.dirname(os.path.abspath(__file__))


def package(name, version):
    """What a package holds, by path."""
    url = f"https://registry.npmjs.org/{name}/-/{name.split('/')[-1]}-{version}.tgz"
    with urllib.request.urlopen(url, timeout=60) as got, tarfile.open(fileobj=io.BytesIO(got.read())) as tar:
        return {m.name.split("/", 1)[1]: tar.extractfile(m).read() for m in tar if m.isfile()}


def licence(name, version, files=None):
    files = files or package(name, version)
    texts = [files[f].decode() for f in sorted(files) if re.fullmatch(r"(licen[cs]e|copying|notice)(-\w+)?(\.(md|txt))?", f, re.I)]
    if not texts:  # some say it in their README alone
        readme = next((files[f].decode() for f in files if f.lower() == "readme.md"), "")
        at = re.search(r"^#+ Licen[cs]e\s*$(.*?permission notice.*)", readme, re.M | re.S | re.I)
        texts = [at[1]] if at else sys.exit(f"mermaid: no licence text in {name} {version}")
    said = json.loads(files["package.json"]).get("license") or ("MIT" if "The MIT License" in texts[0] else "")
    return {"name": name, "version": version, "licence": said or sys.exit(f"mermaid: {name} {version} names no licence"), "text": "\n\n".join(t.strip() for t in texts)}


ours = "".join(json.load(open(f"{here}/mermaid-bundle-{half}.json", encoding="utf-8")) for half in "ab").encode()
version = sys.argv[1] if len(sys.argv) > 1 else sys.exit("usage: licences.py <mermaid's version>")
mermaid = package("mermaid", version)
if mermaid["dist/mermaid.min.js"] != ours:
    sys.exit(f"mermaid: our copy is not dist/mermaid.min.js of {version}")
inside = set()
for source in json.loads(mermaid["dist/mermaid.min.js.map"])["sources"]:
    if "node_modules" in source:
        at = re.search(r".*/\.pnpm/([^/]+)/node_modules/((?:@[^/]+/)?[^/]+)/", source) or sys.exit(f"mermaid: whose is {source}?")
        inside.add((at[2], re.match(re.escape(at[2].replace("/", "+")) + r"@([^_(]+)", at[1])[1]))
with concurrent.futures.ThreadPoolExecutor(12) as pool:
    packages = [licence("mermaid", version, mermaid), *pool.map(lambda p: licence(*p), sorted(inside))]
with open(f"{here}/licences.json", "w", encoding="utf-8") as to:
    json.dump({"of": hashlib.sha256(ours).hexdigest(), "packages": packages}, to, indent=1, ensure_ascii=False)
    to.write("\n")
