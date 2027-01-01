#!/usr/bin/env python3
# Writes ui/assets/icons/fluent.json: the kit's icons from Microsoft's Fluent UI System Icons (MIT,
# credited in NOTICE.md beside it), read from @iconify-json/fluent: each kit name's native 16 px
# drawing (20 px where Fluent has no 16), Regular at rest and its own Filled twin for `filled`,
# plus the provider brand marks in brands.json. Fluent is drawn in fills only; every shape is
# moved from its 16 (or 20) box into the kit's 256 box, otherwise unchanged.
# Add an icon by adding a line to NAMES and running: python3 -I ui/assets/icons/fluent.py
import json, os, re, subprocess, sys, tempfile, xml.etree.ElementTree as ET

VERSION = "1.2.63"
here = os.path.dirname(os.path.abspath(__file__))


def fluent():
    tmp = tempfile.mkdtemp(prefix="fluent-")
    subprocess.run(["npm", "pack", f"@iconify-json/fluent@{VERSION}", "--silent"], cwd=tmp, check=True, stdout=subprocess.DEVNULL)
    tgz = [f for f in os.listdir(tmp) if f.endswith(".tgz")][0]
    subprocess.run(["tar", "xzf", tgz], cwd=tmp, check=True)
    return json.load(open(os.path.join(tmp, "package/icons.json")))


# kit name -> Fluent base name (the size and style are added: -16-regular, -16-filled).
NAMES = {
    "appWindow": "window", "archive": "archive", "arrowBendUpRight": "arrow-turn-right", "arrowDown": "arrow-down",
    "arrowLeft": "arrow-left", "arrowRight": "arrow-right", "arrowSquareOut": "open",
    "arrowUUpLeft": "arrow-hook-up-left", "arrowUUpRight": "arrow-hook-up-right", "arrowUp": "arrow-up",
    "arrowUpRight": "arrow-up-right", "arrowsClockwise": "arrow-sync",
    "arrowsLeftRight": "arrow-swap", "asterisk": "text-asterisk", "bell": "alert",
    "bookOpen": "book-open", "bookOpenText": "book-open-text", "bookmark": "bookmark", "brain": "brain",
    "calendarBlank": "calendar-empty", "canvas": "frame", "cards": "slide-multiple", "caret": "chevron-right",
    "caretDoubleLeft": "chevron-double-left", "caretDoubleRight": "chevron-double-right", "caretDown": "chevron-down",
    "caretLeft": "chevron-left", "caretUp": "chevron-up", "caretUpDown": "chevron-up-down",
    "chartBar": "data-bar-vertical", "chartPie": "data-pie", "chat": "chat-empty", "chatDots": "chat",
    "check": "checkmark", "checkCircle": "checkmark-circle", "checkRead": "checkmark-starburst",
    "checks": "checkmark-circle-square", "circle": "circle", "circleDashed": "circle-hint",
    "clipboard": "clipboard-text-ltr", "clock": "clock", "cloudArrowUp": "cloud-arrow-up", "code": "code",
    "collapse": "arrow-minimize", "command": "key-command", "copy": "copy", "creditCard": "payment",
    "cursor": "cursor", "dot": "circle-small", "dotOutline": "circle-small", "download": "arrow-download",
    "edit": "edit", "envelope": "mail", "envelopeOpen": "mail-read", "expand": "arrow-maximize", "eye": "eye",
    "eyeOff": "eye-off", "file": "document", "fileCode": "document-code", "fileCss": "document-css",
    "fileMagnifyingGlass": "document-search", "fileMd": "document-markdown", "filePlus": "document-add",
    "fileText": "document-text", "fileTs": "document-ts", "fileTsx": "document-ts", "fileX": "document-dismiss",
    "files": "document-multiple", "filter": "filter", "floppyDisk": "save", "folder": "folder",
    "folderAdd": "folder-add", "folderOpen": "folder-open", "folderSimple": "folder", "gear": "settings",
    "gitBranch": "branch", "gitDiff": "branch-compare", "gitFork": "branch-fork", "gitMerge": "merge",
    "gitPullRequest": "branch-request", "globe": "globe", "hash": "number-symbol", "home": "home", "image": "image",
    "info": "info", "kanban": "board", "key": "key", "keyboard": "keyboard", "laptop": "laptop", "lightning": "flash",
    "lineSegment": "slash-forward", "list": "text-bullet-list-ltr", "listChecks": "task-list-square-ltr",
    "loader": "arrow-sync", "lock": "lock-closed", "lockOpen": "lock-open", "mapTrifold": "map", "mathOperations": "math-symbols",
    "maximize": "maximize",
    "microphone": "mic", "minus": "subtract", "monitor": "desktop", "moon": "weather-moon", "more": "more-horizontal",
    "notePencil": "compose", "notebook": "notebook", "palette": "color", "pause": "pause",
    "pauseCircle": "pause-circle", "pen": "pen", "pencilSimpleLine": "edit-line-horizontal-3", "phone": "phone",
    "pin": "pin", "pinOff": "pin-off", "play": "play", "plus": "add", "puzzle": "puzzle-piece",
    "question": "question-circle", "reload": "arrow-clockwise", "restore": "square-multiple", "robot": "bot", "scissors": "cut", "search": "search",
    "share": "arrow-export-ltr", "shield": "shield", "shieldCheck": "shield-checkmark",
    "shieldSlash": "shield-dismiss", "shieldWarning": "shield-error", "sidebar": "panel-left",
    "sidebarRight": "panel-right", "signOut": "sign-out", "slidersHorizontal": "options", "sparkle": "sparkle",
    "speakerHigh": "speaker-2", "speakerSlash": "speaker-mute", "spinner": "spinner-ios", "spinnerGap": "spinner-ios",
    "splitPane": "layout-column-two", "squares": "apps", "stack": "layer-diagonal", "star": "star", "stop": "stop",
    "stopCircle": "record-stop", "sun": "weather-sunny", "sunHorizon": "weather-sunny-low", "table": "table",
    "tag": "tag", "terminal": "window-console", "terminalWindow": "window-console",
    "textAlignCenter": "text-align-center", "textAlignLeft": "text-align-left", "textAlignRight": "text-align-right",
    "textB": "text-bold", "textH": "text-header-1", "textItalic": "text-italic", "textUnderline": "text-underline",
    "thumbsDown": "thumb-dislike", "thumbsUp": "thumb-like", "trash": "delete", "tray": "mail-inbox",
    "treeStructure": "text-bullet-list-tree", "undo": "arrow-undo", "upload": "arrow-upload", "user": "person",
    "userPlus": "person-add", "users": "people", "usersThree": "people-team", "videoCamera": "video",
    "warn": "warning", "warningCircle": "error-circle", "waveform": "sound-wave-circle",
    "webhooksLogo": "plug-connected", "wifiSlash": "wifi-off", "wrapText": "text-wrap", "x": "dismiss",
    "xCircle": "dismiss-circle", "zoomIn": "zoom-in", "zoomOut": "zoom-out",
}

ARITY = {"M": 2, "L": 2, "H": 1, "V": 1, "C": 6, "S": 4, "Q": 4, "T": 2, "A": 7, "Z": 0}
NUM = re.compile(r"[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?")


def parse(d):
    """`d` as [(cmd, [args])], one entry per command letter or implicit repeat; arc flags are
    single characters, so SVGO's packed `a1 1 0 011 1` reads right."""
    out, i, cmd, n = [], 0, None, len(d)
    while True:
        while i < n and (d[i].isspace() or d[i] == ","):
            i += 1
        if i >= n:
            return out
        if d[i].isalpha():
            cmd = d[i]; i += 1
            if cmd in "Zz":
                out.append((cmd, []))
                continue
        elif cmd is None:
            sys.exit(f"fluent.py: path starts with a number: {d[:40]}")
        args = []
        for k in range(ARITY[cmd.upper()]):
            while i < n and (d[i].isspace() or d[i] == ","):
                i += 1
            if cmd.upper() == "A" and k in (3, 4):
                args.append(float(d[i])); i += 1
                continue
            m = NUM.match(d, i)
            if not m:
                sys.exit(f"fluent.py: bad path near {d[i:i + 20]!r}")
            args.append(float(m.group())); i = m.end()
        out.append((cmd, args))
        if cmd == "M":
            cmd = "L"
        elif cmd == "m":
            cmd = "l"


def num(v):
    return f"{v:.2f}".rstrip("0").rstrip(".") if v % 1 else str(int(v))


def scale(d, k):
    """`d` with every coordinate times `k` (relative or absolute, the box's origin is 0,0)."""
    res = []
    for cmd, a in parse(d):
        # A path's first moveto is absolute even when written `m`.
        if not res and cmd == "m":
            cmd = "M"
        if cmd.upper() == "A":
            a = [a[0] * k, a[1] * k, a[2], a[3], a[4], a[5] * k, a[6] * k]
        else:
            a = [v * k for v in a]
        res.append(cmd + " ".join(num(v) for v in a))
    return "".join(res)


def pieces(body, box):
    """A Fluent SVG body (all fills) as the kit's pieces in the 256 box: {"d", "evenodd"?}."""
    root = ET.fromstring(f'<svg xmlns="http://www.w3.org/2000/svg">{body}</svg>')
    out = []
    for el in root.iter():
        if el.tag.split("}")[-1] != "path":
            continue
        if el.get("stroke") not in (None, "none") or el.get("fill") == "none":
            sys.exit(f"fluent.py: a stroke or an unfilled path in {body[:60]}: Fluent is fills only")
        p = {"d": scale(el.get("d"), 256 / box)}
        if el.get("fill-rule") == "evenodd":
            p["evenodd"] = True
        out.append(p)
    if not out:
        sys.exit(f"fluent.py: no path in {body[:60]}")
    return out


data = fluent()
icons, aliases = data["icons"], data.get("aliases", {})


def body(name):
    seen = 0
    while name in aliases and seen < 8:
        name = aliases[name]["parent"]; seen += 1
    return icons.get(name, {}).get("body")


out = {}
for kit, base in NAMES.items():
    for box in (16, 20):
        reg, fil = body(f"{base}-{box}-regular"), body(f"{base}-{box}-filled")
        if reg and fil:
            break
    else:
        sys.exit(f"fluent.py: Fluent has no {base} at 16 or 20 in both styles")
    out[kit] = {"box": box, "regular": pieces(reg, box), "filled": pieces(fil, box)}


# Fluent has no bot-off: its bot under the stroke of its own eye-off.
STROKE = [{"d": "M237.66 226.33l-208 -208a8 8 0 1 0 -11.33 11.33l208 208a8 8 0 0 0 11.33 -11.33z"}]
out["robotOff"] = {"box": 16, **{look: out["robot"][look] + STROKE for look in ("regular", "filled")}}


# Fluent has one sign for a pull request and none for how it ended. Ours stand on its own drawing: its dots, its 16 line and its places,
# in the shapes Git's signs have everywhere (T3 Code's are Lucide's).
def dot(x, y, solid):
    ring = f"M{x - 40} {y}a40 40 0 1 0 80 0a40 40 0 1 0 -80 0z"
    return ring if solid else ring + f"M{x - 24} {y}a24 24 0 1 1 48 0a24 24 0 1 1 -48 0z"


LEFT = "M48 95V161H64V95z"
ENDED = {
    # The way it came along stands under the dot it left, and bends into the one it joined.
    "gitMerged": ([(56, 56), (200, 200)], "M48 95V236a8 8 0 0 0 16 0V153.69A112 112 0 0 0 160.5 208V192A96 96 0 0 1 64 96V95z"),
    "gitPullClosed": ([(56, 56), (56, 200), (200, 200)], LEFT + "M208 161V132a8 8 0 0 0 -16 0V161z"
                      + "M164.34 33.66L224.34 93.66a8 8 0 0 0 11.32 -11.32L175.66 22.34a8 8 0 0 0 -11.32 11.32z"
                      + "M224.34 22.34L164.34 82.34a8 8 0 0 0 11.32 11.32L235.66 33.66a8 8 0 0 0 -11.32 -11.32z"),
    "gitPullDraft": ([(56, 56), (56, 200), (200, 200)], LEFT + "M186 54a14 14 0 1 0 28 0a14 14 0 1 0 -28 0zM186 110a14 14 0 1 0 28 0a14 14 0 1 0 -28 0z"),
}
for name, (dots, lines) in ENDED.items():
    out[name] = {"box": 16, **{look: [{"d": "".join(dot(x, y, look == "filled") for x, y in dots) + lines}] for look in ("regular", "filled")}}


def fit(d, box):
    """`d` from its viewBox `box` [x, y, w, h] into the 256 box, centred, aspect kept."""
    bx, by, bw, bh = box
    k = 256.0 / max(bw, bh)
    ox, oy = (256.0 - bw * k) / 2 - bx * k, (256.0 - bh * k) / 2 - by * k
    res, first = [], True
    for cmd, a in parse(d):
        rel, up = cmd.islower(), cmd.upper()
        if first and cmd == "m":
            cmd, rel = "M", False
        first = False
        if up == "H":
            a = [a[0] * k + (0 if rel else ox)]
        elif up == "V":
            a = [a[0] * k + (0 if rel else oy)]
        elif up == "A":
            a = [a[0] * k, a[1] * k, a[2], a[3], a[4], a[5] * k + (0 if rel else ox), a[6] * k + (0 if rel else oy)]
        else:
            a = [v * k + (0 if rel else (ox if j % 2 == 0 else oy)) for j, v in enumerate(a)]
        res.append(cmd + " ".join(f"{v:.2f}".rstrip("0").rstrip(".") for v in a))
    return "".join(res)


# Brand marks (brands.json: each source's own path and viewBox, never redrawn): one fill, both
# styles; `evenodd` keeps their holes. `signIn` is the name of one a person signs in with (accounts/look.mjs has it too).
for name, b in json.load(open(os.path.join(here, "brands.json"))).items():
    p = {"d": fit(b["d"], b["viewBox"]), **({"evenodd": True} if b.get("evenodd") else {})}
    ps = [p]
    if "shade" in b:
        ps.append({"d": fit(b["shade"]["d"], b["viewBox"]), "alpha": b["shade"]["alpha"]})
    out[name] = {"box": 16, "brand": True, "regular": ps, "filled": ps, **({"signIn": b["signIn"]} if "signIn" in b else {})}

path = os.path.join(here, "fluent.json")
with open(path, "w") as f:
    json.dump(out, f, indent=2, sort_keys=True)
    f.write("\n")
print(f"{len(out)} icons -> {path}")
