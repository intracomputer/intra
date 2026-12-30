#!/usr/bin/env python3
"""picks.py: every icon a person can mark a folder, a group or a project with: Phosphor's whole Regular set (MIT, NOTICE.md beside it).

Writes ui/assets/fonts/Phosphor.ttf, the family's own font, and ui/kit/picks.blood: each icon's name, its letter in that font, and the
words that find it, which are Phosphor's own. The icons the interface itself draws are Fluent's, by fluent.py.
Run it for a newer Phosphor or other categories: python3 -I ui/assets/icons/picks.py
"""

import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

CORE, WEB = "2.1.1", "2.1.2"
# The categories of the picker, each with the icon it stands under. First what is asked for most, by what it is about, as T3 Code's
# picker has it; then every icon once, in the first of these that Phosphor's own categories put it in.
POPULAR = """
    briefcase kanban list-checks clipboard-text calendar-blank target flag trophy presentation-chart chart-line chart-pie-slice users-three chat-circle envelope-simple tray megaphone
    code terminal-window brackets-curly bug git-branch git-pull-request git-merge git-commit hard-drives database cpu robot sparkle flow-arrow puzzle-piece cloud
    folder folder-star file file-text file-code files archive book-open notebook bookmark-simple image paperclip package newspaper stack tag
    check-circle warning-circle clock hourglass timer eye shield-check lock-simple flame lightning star heart push-pin bell seal-check infinity
    rocket wrench gear lightbulb flask key palette pen-nib camera music-notes game-controller gift coffee shopping-bag brain headphones
    globe house map-trifold compass airplane tree leaf plant sun moon mountains waves buildings car fork-knife paw-print
"""
CATEGORIES = [
    ("Work", "briefcase", "finances office"),
    ("Code", "code", "technology & development"),
    ("Messages", "chat-circle", "communications"),
    ("People and health", "user", "people health & wellness"),
    ("Nature and weather", "leaf", "nature weather"),
    ("Places and travel", "map-pin", "maps & travel"),
    ("Shopping and food", "shopping-bag", "commerce"),
    ("Media and games", "game-controller", "media games"),
    ("Design and text", "palette", "design editor"),
    ("Arrows", "arrow-right", "arrows"),
    ("Brands", "github-logo", "brands"),
    ("Things and system", "gear", "system objects"),
]
# Who has the say when an icon is in several.
FIRST = ["brands", "arrows", "weather", "games", "technology & development", "nature", "people", "health & wellness", "communications",
         "finances", "maps & travel", "media", "office", "design", "editor", "commerce", "system", "objects"]

ui = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))


def package(name, version):
    into = tempfile.mkdtemp(prefix="phosphor-")
    subprocess.run(["npm", "pack", f"@phosphor-icons/{name}@{version}", "--silent"], cwd=into, check=True, stdout=subprocess.DEVNULL)
    subprocess.run(["tar", "xzf", next(f for f in os.listdir(into) if f.endswith(".tgz"))], cwd=into, check=True)
    return os.path.join(into, "package")


core, web = package("core", CORE), package("web", WEB)
read = "import(process.argv[1]).then(m => console.log(JSON.stringify(m.icons.map(i => [i.name, [...i.tags, ...i.categories], i.categories]))))"
said = {name: (words, kinds) for name, words, kinds in json.loads(subprocess.run(["node", "-e", read, os.path.join(core, "dist/index.mjs")], check=True, capture_output=True, text=True).stdout)}
with open(os.path.join(web, "src/regular/style.css")) as file:
    letters = dict(re.findall(r'\.ph\.ph-([a-z0-9-]+):before \{\s*content: "\\([0-9a-f]+)"', file.read()))
names = sorted(n for n in letters if n in said)
at = {n: i for i, n in enumerate(names)}
rows = []
for n in names:
    # "*new*" is a note of theirs, and what the name says already finds it.
    words = dict.fromkeys(w.lower() for tag in said[n][0] if "*" not in tag for w in re.findall(r"[A-Za-z0-9]+", tag))
    rows.append(f'    ("{n}", "\\u{{{letters[n]}}}", "{" ".join(w for w in words if w not in n.split("-"))}")')
lost = {k for _, kinds in said.values() for k in kinds} ^ set(FIRST)
if lost or sorted(FIRST) != sorted(k for k in FIRST if any(k in of for _, _, of in CATEGORIES)):
    sys.exit(f"picks.py: Phosphor has other categories now: {', '.join(sorted(lost))}")
# Phosphor has what is eaten and drunk among the places that serve it.
EATEN = {"food", "drinks", "beverages", "groceries"}
home = {n: "commerce" if EATEN & {t.lower() for t in said[n][0]} else next(k for k in FIRST if k in said[n][1]) for n in names}
shown, parts = [], []
for title, mark, of in [("Popular", "star", None), *CATEGORIES]:
    ids = POPULAR.split() if of is None else [n for n in names if home[n] in of]
    if missing := [i for i in [mark, *ids] if i not in at]:
        sys.exit(f"picks.py: Phosphor has no {', '.join(missing)}")
    parts.append(f'("{title}", {at[mark]}, {len(shown)}, {len(shown) + len(ids)})')
    shown += [at[i] for i in ids]
with open(os.path.join(ui, "kit/picks.blood"), "w") as file:
    file.write("/// Written by ui/assets/icons/picks.py, with ui/assets/fonts/Phosphor.ttf: what a person can mark a thing with, in the order of the names.\nnamespace kit\n\n")
    file.write("/// An icon's name, its letter, and what else finds it.\n")
    file.write(f"const PICKS: [(str, str, str); {len(rows)}] = [\n" + "\n".join(rows) + "\n]\n\n")
    file.write("/// The categories of the picker: the title, the icon of `PICKS` it stands under, and which of `PICKS_SHOWN` are in it.\n")
    file.write(f"const PICK_SECTIONS: [(str, u64, u64, u64); {len(parts)}] = [{', '.join(parts)}]\n\n")
    file.write(f"const PICKS_SHOWN: [u64; {len(shown)}] = [{', '.join(map(str, shown))}]\n")
shutil.copyfile(os.path.join(web, "src/regular/Phosphor.ttf"), os.path.join(ui, "assets/fonts/Phosphor.ttf"))
print(f"{len(rows)} icons, in {len(parts)} categories")
