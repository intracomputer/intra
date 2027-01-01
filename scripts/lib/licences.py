"""licences.py <repo> <app's bundle> <blood's folder> <out.html>: the licences of all that is built into
the app, as the page it shows (Settings > About).

NOTICE is the one list, and says how it is written. The whole app goes out under GPL-3.0 (LICENSE). This looks at what the
build really takes in, and ends with the name of each thing that has no known licence in NOTICE, or one that GPL-3.0 cannot
take, by its name or by the words of its text:
  - the packages both package.lock files pin, by where they come from
  - every file under ui/assets, and every other file of a program or the window that is no text
  - every source file of theirs whose head says a copyright or a licence of its own
  - what the bundle holds beside our own programs, and the libraries those ask the system for (linked.py)
  - whose code is in mermaid's bundle (ui/assets/mermaid/licences.py) and, on Linux, in wgpu-native
    (packaging/linux-deb/wgpu-licences.py)
The browser is not here: it writes its own page, chrome://credits.

<app's bundle> is the Mac app's, or on Linux the folder packaging/linux-browser/pack.sh makes, where what the Mac's
bundle holds is in intra-bundle/.
"""

import glob
import hashlib
import html
import json
import os
import re
import subprocess
import sys

# What a work under GPL-3.0 can take. The first line asks for its words in the app, which is what this page is; the second for
# the source too, which goes out with ours. OFL-1.1 is for fonts, which stay under it.
# https://www.gnu.org/licenses/license-list.html, https://www.apache.org/licenses/GPL-compatibility.html
KNOWN = {"MIT", "Apache-2.0", "ISC", "BSD-2-Clause", "BSD-3-Clause", "OFL-1.1", "CC0-1.0", "Zlib", "Unicode-3.0", "BSL-1.0"} | {
    "GPL-3.0", "GPL-3.0-only", "GPL-3.0-or-later", "GPL-2.0-or-later", "LGPL-2.1-or-later", "LGPL-3.0-only", "LGPL-3.0-or-later", "MPL-2.0"}
# What it cannot, and why. Any other name is one nobody has held against GPL-3.0 yet.
CANNOT = {
    **dict.fromkeys(["GPL-2.0", "GPL-2.0-only", "LGPL-2.0-only", "LGPL-2.1-only"], "it is for that version alone"),
    **dict.fromkeys(["BSD-4-Clause", "OpenSSL", "Apache-1.1"], "it asks for a line in every advertisement or more of that kind"),
    **dict.fromkeys(["MPL-1.1", "CDDL-1.0", "CDDL-1.1", "EPL-1.0", "EPL-2.0", "APSL-2.0", "MS-PL"], "the FSF calls it incompatible"),
    **dict.fromkeys(["SSPL-1.0", "BUSL-1.1", "JSON", "UnRAR", "CC-BY-NC-4.0", "CC-BY-NC-SA-4.0", "CC-BY-ND-4.0", "Elastic-2.0", "PolyForm-Noncommercial-1.0.0"], "it forbids some uses"),
    **dict.fromkeys(["AGPL-3.0", "AGPL-3.0-only", "AGPL-3.0-or-later"], "it can stand beside GPL-3.0, but asks for the source of every hosted copy too: that is a decision, not a detail"),
}
# The same in the words of a licence that goes by a harmless name.
CANNOT_SAY = {
    r"all\s+advertising\s+materials\s+mentioning": "asks for a line in every advertisement",
    r"shall\s+be\s+used\s+for\s+good,?\s+not\s+evil|non-?commercial\s+(use|purposes)\s+only|commons\s+clause|cannot\s+be\s+used\s+to\s+develop": "forbids some uses",
}
OWN_PROGRAMS = r"hub|intra|plugins/([^/]+)/(?:[^/]+\.app/Contents/MacOS/)?\1-program"
OWN_DATA = r"(app-)?version|digests\.json|files\.sha256(\.gz)?|(contract|plugins)/.+\.json|plugins/[^/]+/[^/]+\.app/Contents/(Info\.plist|_CodeSignature/CodeResources)"
NOT_SHIPPED = ("ui/host/try", "ui/gallery")
SAYS_ITS_OWN = rb"Copyright\s+(\(c\)|\xc2\xa9|\d{4})|SPDX-License-Identifier:|@license\b|Licensed under"

repo, bundle, blood, out = sys.argv[1:]
places = {"<blood>": blood}
wrong = []


def on_disk(path):
    first, slash, rest = path.partition("/")
    return places[first] + slash + rest if first in places else f"{repo}/{path}"


def words(path):
    try:
        with open(on_disk(path), encoding="utf-8") as file:
            return file.read().strip()
    except OSError:
        return ""


def lines_of(entry, name):
    return [p.strip() for line in re.findall(rf"^  {name}: (.+)$", entry, re.M) for p in line.split(",") if p.strip()]


# NOTICE: {name: {url, licences, texts, own, none}}, the entries of one project together.
notice = words("NOTICE")
projects = {}
for entry in re.split(r"^- ", notice, flags=re.M)[1:]:
    head = re.split(r":\s", entry, maxsplit=1)[0]
    one = projects.setdefault(re.split(r"\s\(|,", head, maxsplit=1)[0].strip(), {"urls": [], "licences": [], "texts": [], "own": [], "none": False})
    one["urls"] += re.findall(r"https?://[^\s,)]+", head)
    one["licences"] += [w for w in re.findall(r"[\w.+-]+", re.sub(r"https?://\S+", "", head)) if w in KNOWN or w in CANNOT or re.match(r"(A|L)?GPL|MPL|EPL|SSPL|BUSL|CC-BY", w)]
    one["own"] += lines_of(entry, "In")
    said = lines_of(entry, "Licence")
    if said and said[0] == "none":
        one["none"] = True
    else:
        one["texts"] += said


def known(name, licences):
    """`A OR B` is known when one of them is."""
    if not licences:
        wrong.append(f"{name}: no licence is named")
    for said in licences:
        if not any(all(p.strip(" ()") in KNOWN for p in way.split(" AND ")) for way in said.split(" OR ")):
            why = next((CANNOT[w] for w in re.split(r"[ ()]+", said) if w in CANNOT), "nobody has held it against GPL-3.0")
            wrong.append(f"{name}: GPL-3.0 cannot take {said}: {why}")


def says(name, text):
    for words_of, what in CANNOT_SAY.items():
        if re.search(words_of, text, re.I):
            wrong.append(f"{name}: GPL-3.0 cannot take it: its licence {what}")


own_licence = words("LICENSE")
if not re.match(r"GNU GENERAL PUBLIC LICENSE\s+Version 3, 29 June 2007", own_licence) or "END OF TERMS AND CONDITIONS" not in own_licence:
    wrong.append("LICENSE is not the text of GPL-3.0")
holder = (re.search(r"^Copyright .+$", notice, re.M) or [""])[0]
if not holder:
    wrong.append("NOTICE has no line of who holds the copyright of Intra")

folder = os.path.isdir(f"{bundle}/intra-bundle")
held = [os.path.relpath(f"{at}/{file}", bundle) for at, _, files in os.walk(bundle) for file in sorted(files)]
holds = lambda own: any(f"<app>/{h}" == own or f"<app>/{h}".startswith(own + "/") for h in held)

shown = []  # (name, where, licences, text)
for name, one in projects.items():
    if one["none"]:
        continue
    # What only one system's app holds is on that app's page alone.
    of_app = [p for p in one["own"] if p.startswith("<app>/")]
    only_app = of_app if len(of_app) == len(one["own"]) else []
    if only_app and not any(holds(p) for p in only_app):
        continue
    known(name, one["licences"])
    if not one["texts"]:
        wrong.append(f"{name}: its entry in NOTICE has no `Licence:` line")
    texts = []
    for path in one["texts"]:
        text = words(path)
        if not text:
            wrong.append(f"{name}: no licence text at {path}")
        elif path.endswith("licences.json"):
            packages = json.loads(text)
            # `of`: what the list was written for, by the sum of mermaid's bundle in the tree, or by the build ID of the
            # library in the app, which stripping it leaves.
            if only_app:
                notes = subprocess.run(["readelf", "-n", f"{bundle}/{only_app[0].removeprefix('<app>/')}"], capture_output=True, text=True).stdout
                of = (re.search(r"Build ID: (\w+)", notes) or [None, ""])[1]
            else:
                whole = "".join(json.loads(words(f"{os.path.dirname(path)}/mermaid-bundle-{half}.json")) for half in "ab")
                of = hashlib.sha256(whole.encode()).hexdigest()
            if of != packages["of"]:
                wrong.append(f"{name}: {path} was written for another copy of it; run {path.removesuffix('.json')}.py")
            for p in packages["packages"]:
                known(f"{p['name']} (in {name})", [p["licence"]] if p["licence"] else [])
                says(f"{p['name']} (in {name})", p["text"])
                if not p["text"].strip():
                    wrong.append(f"{p['name']} (in {name}): no licence text")
                shown.append((p["name"], f"{p['version']}, in {name}", p["licence"], p["text"]))
        else:
            says(name, text)
            texts.append(text)
    if texts:
        shown.append((name, one["urls"][0] if one["urls"] else "", ", ".join(dict.fromkeys(one["licences"])), "\n\n\n".join(texts)))

own = [p for one in projects.values() for p in one["own"]]
in_notice = lambda path: any(path == p or path.startswith(p + "/") for p in own)

# The packages of Blood.
urls = {u.removesuffix(".git") for one in projects.values() for u in one["urls"]}
for lock in ("ui/package.lock", "plugins/blood-sdk/package.lock"):
    pins = words(lock).split("LockedDep {")[1:]
    if not pins:
        wrong.append(f"{lock}: no package can be read from it")
    for pin in pins:
        field = lambda name: (re.search(rf'\b{name}: "([^"]*)"', pin) or [None, ""])[1]
        if "test_only: true" not in pin and field("url").removesuffix(".git") not in urls:
            wrong.append(f"{field('name')} ({lock}): from {field('url') or 'nowhere it says'}, which NOTICE does not name")

# The files of the window and the programs.
for top in ["ui", "hub/blood", "plugins/blood-sdk", "plugins/blood-git", *(os.path.relpath(p, repo) for p in glob.glob(f"{repo}/plugins/*/program") + glob.glob(f"{repo}/plugins/*/blood"))]:
    for at, folders, files in os.walk(f"{repo}/{top}"):
        inside = os.path.relpath(at, repo)
        folders[:] = sorted(f for f in folders if not f.startswith(".") and f != "__pycache__" and f"{inside}/{f}" not in NOT_SHIPPED)
        for file in sorted(files):
            path = f"{inside}/{file}"
            if file.startswith(".") or in_notice(path) or file.endswith(".dylib") and inside == "ui" or path in notice:
                continue
            with open(f"{repo}/{path}", "rb") as f:
                head = f.read(8192)
            if inside.startswith("ui/assets") or b"\0" in head:
                wrong.append(f"{path}: no entry of NOTICE says whose it is")
            elif re.search(SAYS_ITS_OWN, head, re.I):
                wrong.append(f"{path}: it says a copyright or a licence of its own, and no entry of NOTICE has it")

# A licence that came with something is somebody's.
for path in subprocess.run(["git", "-C", repo, "ls-files"], capture_output=True, text=True, check=True).stdout.splitlines():
    if "/" in path and re.match(r"(LICEN[CS]E|COPYING|OFL|NOTICE)\b(?!.*\.svg$)", os.path.basename(path)) and path not in notice:
        wrong.append(f"{path}: a licence NOTICE does not name")

# What is in the bundle, and what our programs ask for.
programs = []
for path in held:
    inner = path.removeprefix("intra-bundle/") if folder else path
    ours = not folder or inner != path
    if ours and re.fullmatch(OWN_PROGRAMS, inner) or folder and path == "librune_window.so":
        programs.append(f"{bundle}/{path}")
    elif not (ours and re.fullmatch(OWN_DATA, inner)) and not in_notice(f"<app>/{path}"):
        wrong.append(f"{path} (in the app's bundle): no entry of NOTICE says whose it is")
if programs:
    linked = subprocess.run([sys.executable, "-I", f"{os.path.dirname(os.path.abspath(__file__))}/linked.py", *programs], stderr=subprocess.PIPE, text=True)
    if linked.returncode:
        wrong += linked.stderr.splitlines()

if wrong:
    sys.exit("licences: the app would hold what has no known licence in NOTICE, or one it cannot go out with:\n  " + "\n  ".join(dict.fromkeys(wrong)))

rows = "\n".join(
    f"<details><summary><b>{html.escape(name)}</b> <span>{html.escape(licence)}</span></summary><p>{html.escape(where)}</p><pre>{html.escape(text)}</pre></details>"
    for name, where, licence, text in sorted(shown, key=lambda s: s[0].lower())
)
with open(f"{out}.{os.getpid()}", "w", encoding="utf-8") as to:
    to.write(f"""<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Open-source licences</title>
<style>
:root {{ color-scheme: light dark }}
body {{ font: 14px/1.5 system-ui; max-width: 720px; margin: 48px auto; padding: 0 24px }}
h1 {{ font-size: 22px; font-weight: 600 }}
details {{ border-top: 1px solid color-mix(in srgb, currentColor 15%, transparent) }}
summary {{ padding: 10px 0; cursor: default }}
b {{ font-weight: 500 }}
span, p {{ opacity: .6 }}
pre {{ font: 12px/1.5 ui-monospace, monospace; white-space: pre-wrap; overflow-wrap: anywhere }}
</style>
<h1>Open-source licences</h1>
<p>{html.escape(holder)}. Intra is free software under the GNU General Public License, version 3: you may use it, study it, change
it and pass it on under that licence. It comes with no warranty, to the extent the law permits. The source code of Intra and
of its changed browser is offered beside every public download.</p>
<details><summary><b>Intra</b> <span>GPL-3.0</span></summary><pre>{html.escape(own_licence)}</pre></details>
<p>What Intra is built with. The browser's own list is at chrome://credits.</p>
{rows}
</html>
""")
os.replace(f"{out}.{os.getpid()}", out)
print(f"licences: {len(shown)} projects")
