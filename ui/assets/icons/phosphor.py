#!/usr/bin/env python3
# Writes ui/assets/icons/phosphor.json: the kit's icons from Phosphor Icons (MIT, credited in
# NOTICE.md beside it), read from @phosphor-icons/core: each kit name's Regular drawing at rest and
# its own Fill twin for `filled`, plus the provider brand marks in brands.json. Phosphor is drawn in
# fills only, in the kit's own 256 box, so its paths are taken unchanged.
# Add an icon by adding a line to NAMES and running: python3 -I ui/assets/icons/phosphor.py
import json, os, re, subprocess, sys, tempfile, xml.etree.ElementTree as ET

VERSION = "2.1.1"
here = os.path.dirname(os.path.abspath(__file__))


def phosphor():
    """The package's assets folder."""
    tmp = tempfile.mkdtemp(prefix="phosphor-")
    subprocess.run(["npm", "pack", f"@phosphor-icons/core@{VERSION}", "--silent"], cwd=tmp, check=True, stdout=subprocess.DEVNULL)
    tgz = [f for f in os.listdir(tmp) if f.endswith(".tgz")][0]
    subprocess.run(["tar", "xzf", tgz], cwd=tmp, check=True)
    return os.path.join(tmp, "package/assets")


# kit name -> Phosphor name: the one arene uses for the same job, else the nearest.
NAMES = {
    "appWindow": "app-window", "archive": "archive", "arrowBendUpRight": "arrow-bend-up-right",
    "arrowDown": "arrow-down", "arrowLeft": "arrow-left", "arrowRight": "arrow-right",
    "arrowSquareOut": "arrow-square-out", "arrowUUpLeft": "arrow-u-up-left", "arrowUUpRight": "arrow-u-up-right",
    "arrowUp": "arrow-up", "arrowUpRight": "arrow-up-right", "arrowsClockwise": "arrows-clockwise",
    "arrowsLeftRight": "arrows-left-right", "asterisk": "asterisk", "bell": "bell", "bookOpen": "book-open",
    "bookOpenText": "book-open-text", "bookmark": "bookmark-simple", "brain": "brain",
    "calendarBlank": "calendar-blank", "canvas": "frame-corners", "cards": "cards", "caret": "caret-right",
    "caretDoubleLeft": "caret-double-left", "caretDoubleRight": "caret-double-right", "caretDown": "caret-down",
    "caretLeft": "caret-left", "caretUp": "caret-up", "caretUpDown": "caret-up-down", "chartBar": "chart-bar",
    "chartPie": "chart-pie", "chat": "chat", "chatDots": "chat-dots", "check": "check",
    "checkCircle": "check-circle", "checkRead": "seal-check", "checks": "checks", "circle": "circle",
    "circleDashed": "circle-dashed", "clipboard": "clipboard-text", "clock": "clock",
    "cloudArrowUp": "cloud-arrow-up", "code": "code", "collapse": "arrows-in", "command": "command", "copy": "copy",
    "creditCard": "credit-card", "cursor": "cursor", "dot": "dot", "dotOutline": "dot-outline",
    "download": "download-simple", "edit": "pencil-simple", "envelope": "envelope", "envelopeOpen": "envelope-open",
    "expand": "arrows-out", "eye": "eye", "eyeOff": "eye-slash", "file": "file", "fileCode": "file-code",
    "fileCss": "file-css", "fileMagnifyingGlass": "file-magnifying-glass", "fileMd": "file-md",
    "filePlus": "file-plus", "fileText": "file-text", "fileTs": "file-ts", "fileTsx": "file-tsx", "fileX": "file-x",
    "files": "files", "filter": "funnel-simple", "floppyDisk": "floppy-disk", "folder": "folder",
    "folderAdd": "folder-plus", "folderOpen": "folder-open", "folderSimple": "folder-simple", "gear": "gear",
    "gitBranch": "git-branch", "gitDiff": "git-diff", "gitFork": "git-fork", "gitMerge": "git-merge", "gitPullRequest": "git-pull-request", "globe": "globe",
    "hash": "hash", "home": "house", "image": "image", "info": "info", "kanban": "kanban", "key": "key",
    "keyboard": "keyboard", "laptop": "laptop", "lightning": "lightning", "lineSegment": "line-segment",
    "list": "list", "listChecks": "list-checks", "loader": "circle-notch", "lock": "lock-simple",
    "mapTrifold": "map-trifold", "mathOperations": "math-operations", "microphone": "microphone", "minus": "minus",
    "monitor": "monitor", "moon": "moon", "more": "dots-three", "notePencil": "note-pencil",
    "notebook": "notebook", "palette": "palette", "pause": "pause", "pauseCircle": "pause-circle",
    "pencilSimpleLine": "pencil-simple-line", "pen": "pen", "phone": "device-mobile", "pin": "push-pin",
    "pinOff": "push-pin-slash", "play": "play", "plus": "plus", "puzzle": "puzzle-piece", "question": "question",
    "reload": "arrow-clockwise", "robot": "robot", "scissors": "scissors", "search": "magnifying-glass",
    "share": "share-network", "shield": "shield", "shieldCheck": "shield-check", "shieldSlash": "shield-slash",
    "shieldWarning": "shield-warning", "sidebar": "sidebar-simple", "signOut": "sign-out",
    "slidersHorizontal": "sliders-horizontal", "sparkle": "sparkle", "spinner": "spinner",
    "speakerHigh": "speaker-high", "speakerSlash": "speaker-slash",
    "spinnerGap": "spinner-gap", "splitPane": "square-split-horizontal", "squares": "squares-four", "stack": "stack", "star": "star",
    "stop": "stop", "stopCircle": "stop-circle", "sun": "sun", "sunHorizon": "sun-horizon", "table": "table",
    "tag": "tag", "terminal": "terminal", "terminalWindow": "terminal-window", "textAlignCenter": "text-align-center",
    "textAlignLeft": "text-align-left", "textAlignRight": "text-align-right", "textB": "text-b", "textH": "text-h",
    "textItalic": "text-italic", "textUnderline": "text-underline", "thumbsDown": "thumbs-down",
    "thumbsUp": "thumbs-up", "trash": "trash", "tray": "tray", "treeStructure": "tree-view",
    "undo": "arrow-counter-clockwise", "upload": "upload-simple", "user": "user", "userPlus": "user-plus",
    "users": "users", "usersThree": "users-three", "videoCamera": "video-camera", "warn": "warning", "warningCircle": "warning-circle",
    "waveform": "waveform", "webhooksLogo": "webhooks-logo", "wifiSlash": "wifi-slash", "wrapText": "text-align-left", "x": "x",
    "xCircle": "x-circle", "zoomIn": "magnifying-glass-plus", "zoomOut": "magnifying-glass-minus",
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
            sys.exit(f"phosphor.py: path starts with a number: {d[:40]}")
        args = []
        for k in range(ARITY[cmd.upper()]):
            while i < n and (d[i].isspace() or d[i] == ","):
                i += 1
            if cmd.upper() == "A" and k in (3, 4):
                args.append(float(d[i])); i += 1
                continue
            m = NUM.match(d, i)
            if not m:
                sys.exit(f"phosphor.py: bad path near {d[i:i + 20]!r}")
            args.append(float(m.group())); i = m.end()
        out.append((cmd, args))
        if cmd == "M":
            cmd = "L"
        elif cmd == "m":
            cmd = "l"


def num(v):
    return f"{v:.2f}".rstrip("0").rstrip(".") if v % 1 else str(int(v))


def pieces(assets, look, name):
    """One Phosphor drawing (all fills) as the kit's pieces: {"d", "evenodd"?}."""
    file = f"{name}.svg" if look == "regular" else f"{name}-{look}.svg"
    root = ET.parse(os.path.join(assets, look, file)).getroot()
    out = []
    for el in root:
        if el.tag.split("}")[-1] != "path" or set(el.attrib) != {"d"}:
            sys.exit(f"phosphor.py: more than plain paths in {file}: the script reads fills only")
        out.append({"d": el.get("d")})
    return out


def mirror(d):
    """`d` flipped left to right in the 256 box."""
    res = []
    for cmd, a in parse(d):
        rel, up = cmd.islower() and bool(res), cmd.upper()
        if not res:
            cmd = "M"
        flip = lambda x: -x if rel else 256 - x
        if up == "H":
            a = [flip(a[0])]
        elif up == "V":
            pass
        elif up == "A":
            a = [a[0], a[1], -a[2], a[3], 1 - a[4], flip(a[5]), a[6]]
        else:
            a = [flip(v) if j % 2 == 0 else v for j, v in enumerate(a)]
        res.append(cmd + " ".join(num(v) for v in a))
    return "".join(res)


assets = phosphor()
out = {kit: {"box": 256, "regular": pieces(assets, "regular", base), "filled": pieces(assets, "fill", base)} for kit, base in NAMES.items()}

# Phosphor has no right-hand sidebar: its left one, mirrored.
out["sidebarRight"] = {"box": 256, **{look: [{"d": mirror(p["d"])} for p in out["sidebar"][look]] for look in ("regular", "filled")}}
# Nor a robot-off: its robot under the stroke of its own eye-slash.
STROKE = [{"d": "M237.66 226.33l-208 -208a8 8 0 1 0 -11.33 11.33l208 208a8 8 0 0 0 11.33 -11.33z"}]
out["robotOff"] = {"box": 256, **{look: out["robot"][look] + STROKE for look in ("regular", "filled")}}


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
# styles; `evenodd` keeps their holes.
for name, b in json.load(open(os.path.join(here, "brands.json"))).items():
    if name in out:
        sys.exit(f"phosphor.py: {name} is an icon already")
    p = {"d": fit(b["d"], b["viewBox"]), **({"evenodd": True} if b.get("evenodd") else {})}
    ps = [p]
    if "shade" in b:
        ps.append({"d": fit(b["shade"]["d"], b["viewBox"]), "alpha": b["shade"]["alpha"]})
    out[name] = {"box": 16, "brand": True, "regular": ps, "filled": ps}

path = os.path.join(here, "phosphor.json")
with open(path, "w") as f:
    json.dump(out, f, indent=2, sort_keys=True)
    f.write("\n")
print(f"{len(out)} icons -> {path}")
