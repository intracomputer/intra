"""app-fonts.py <repo> <folder>: fills <folder> with all the window reads beside its library (scripts/app-fonts.sh,
scripts/windows/app.py): the kit's fonts, the icons as two fonts, the file icons, the art of empty pages and the library
that draws diagrams."""

import os
import subprocess
import sys
from pathlib import Path

lib = Path(__file__).resolve().parent
sys.path.insert(0, str(lib))
sync = __import__("blood-sync").main

repo, out = sys.argv[1:]
os.makedirs(out, exist_ok=True)
sync(f"{repo}/ui/assets/fonts", out)
for one in ("file-icons", "empty-art"):
    os.makedirs(f"{out}/{one}", exist_ok=True)
    sync(f"{repo}/ui/assets/{one}", f"{out}/{one}", "--delete")
for words in ((str(lib / "blood-icons.py"), repo, out, "--fonts"), (str(lib / "blood-mermaid.py"), repo, out)):
    subprocess.run([sys.executable, "-I", "-X", "utf8", *words], check=True)
