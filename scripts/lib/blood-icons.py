"""blood-icons.py <repo> <kit> [--fonts]: the kit's icons as a font, and their names in Blood.

ui/assets/icons/fluent.json is the one source. Writes <kit>/Icons.ttf and <kit>/icons.blood. As text, an icon takes
the ink, the opacity and the reuse that words already have. A glyph fills a box as wide and tall as its size.
<kit>/Keys.ttf is the sans for `t.keys`, a menu's shortcuts, whose letters stand further apart, and <kit>/Heads.ttf the one
for headings, whose letters stand closer: the engine spaces no words itself.
Which picture a file's name has (ui/assets/icons/file-icons-map.js) goes to <kit>/file_icons.blood.
With --fonts only the fonts are written: an app has no use for the tables.
"""

import json
import math
import re
import struct
import sys

repo, kit = sys.argv[1:3]
fonts_only = sys.argv[3:] == ["--fonts"]
with open(f"{repo}/ui/assets/icons/fluent.json") as file:
    table = json.load(file)
# The brand's mark, beside "Intra" in the sidebar.
BLOOM = [{"d": "M135.2 150.25A82.48 82.48 0 0 0 128 12.8A82.48 82.48 0 0 0 120.8 150.25L128 105.25ZM128.51 163.64A82.48 82.48 0 0 0 251.17 226.13A82.48 82.48 0 0 0 135.73 151.16L171.11 179.92ZM120.27 151.16A82.48 82.48 0 0 0 4.83 226.13A82.48 82.48 0 0 0 127.49 163.64L84.89 179.92Z"}]
table["bloom"] = {"box": 16, "brand": True, "regular": BLOOM, "filled": BLOOM}

EM, SCALE, FIRST = 2048, 8, 0xE000
ARGS = {"m": 2, "l": 2, "h": 1, "v": 1, "c": 6, "s": 4, "q": 4, "t": 2, "a": 7, "z": 0}


def arc(p, rx, ry, turn, large, sweep, q):
    """An SVG arc as quadratic pieces of at most a sixteenth of a turn."""
    if p == q or not rx or not ry:
        return [(q, q)]
    cos, sin = math.cos(math.radians(turn)), math.sin(math.radians(turn))
    dx, dy = (p[0] - q[0]) / 2, (p[1] - q[1]) / 2
    x, y = cos * dx + sin * dy, cos * dy - sin * dx
    grow = math.sqrt(max(1, (x / rx) ** 2 + (y / ry) ** 2))
    rx, ry = abs(rx) * grow, abs(ry) * grow
    over = (rx * y) ** 2 + (ry * x) ** 2
    k = math.sqrt(max(0, ((rx * ry) ** 2 - over) / over)) * (-1 if large == sweep else 1)
    cx, cy = k * rx * y / ry, -k * ry * x / rx
    a = math.atan2((y - cy) / ry, (x - cx) / rx)
    b = math.atan2((-y - cy) / ry, (-x - cx) / rx) - a
    b += math.tau if sweep and b < 0 else -math.tau if not sweep and b > 0 else 0
    mx, my = (p[0] + q[0]) / 2, (p[1] + q[1]) / 2

    def at(t, r=1.0):
        u, v = cx + r * rx * math.cos(t), cy + r * ry * math.sin(t)
        return (cos * u - sin * v + mx, sin * u + cos * v + my)

    n = max(1, math.ceil(abs(b) / (math.pi / 8)))
    step = b / n
    out = [(at(a + (i + 0.5) * step, 1 / math.cos(step / 2)), at(a + (i + 1) * step)) for i in range(n)]
    return out[:-1] + [(out[-1][0], q)]


def cubic(p, a, b, q, n=4):
    """A cubic as `n` quadratics."""
    def at(t):
        s = 1 - t
        return tuple(s**3 * p[i] + 3 * s * s * t * a[i] + 3 * s * t * t * b[i] + t**3 * q[i] for i in (0, 1))

    def slope(t):
        s = 1 - t
        return tuple(3 * (s * s * (a[i] - p[i]) + 2 * s * t * (b[i] - a[i]) + t * t * (q[i] - b[i])) for i in (0, 1))

    out = []
    for i in range(n):
        t, u = i / n, (i + 1) / n
        x, y, dx, dy = at(t), at(u), slope(t), slope(u)
        out.append((tuple((x[j] + y[j]) / 2 + (dx[j] - dy[j]) / (4 * n) for j in (0, 1)), y))
    return out


def contours(d):
    """SVG path data as closed contours of (control, end) pieces; a line's control is its end."""
    out, at, start, last, bend, cmd, i = [], (0, 0), (0, 0), None, None, "", 0
    # An arc's two flags may stand against what follows them: "0 01.5" is 0, 0, 1, .5.
    parts = re.findall(r"[A-Za-z]|[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?", d)

    def numbers(n, is_arc):
        nonlocal i
        got = []
        while len(got) < n:
            word = parts[i]
            if is_arc and len(got) in (3, 4) and len(word) > 1:
                parts[i] = word[1:]
                word = word[0]
            else:
                i += 1
            got.append(float(word))
        return got

    while i < len(parts):
        if parts[i].isalpha():
            cmd = parts[i]
            i += 1
        low, base = cmd.lower(), at if cmd.islower() else (0, 0)
        n = numbers(ARGS[low], low == "a")
        pts = [(base[0] + n[k], base[1] + n[k + 1]) for k in range(0, len(n) - 1, 2)] if low in "mlcsqt" else []
        prev, last, turn, bend = last, None, bend, None
        if low == "m":
            at = start = pts[0]
            out.append((start, []))
            cmd = "l" if cmd == "m" else "L"
            continue
        if low == "z":
            at = start
            continue
        if not out or (out[-1][1] and at == start and out[-1][1][-1][1] == start and out[-1][0] != start):
            out.append((at, []))
        into = out[-1][1]
        if low in "lhv":
            to = pts[0] if low == "l" else (base[0] + n[0], at[1]) if low == "h" else (at[0], base[1] + n[0])
            into.append((to, to))
        elif low == "a":
            into.extend(arc(at, *n[:5], (base[0] + n[5], base[1] + n[6])))
        elif low in "qt":
            bend = pts[0] if low == "q" else (2 * at[0] - turn[0], 2 * at[1] - turn[1]) if turn else at
            into.append((bend, pts[-1]))
        else:
            first = pts[0] if low == "c" else (2 * at[0] - prev[0], 2 * at[1] - prev[1]) if prev else at
            into.extend(cubic(at, first, pts[-2], pts[-1]))
            last = pts[-2]
        at = into[-1][1]
    return [c for c in out if c[1]]


def flat(c):
    """A contour as a polygon, close enough to ask what is inside what."""
    out = [c[0]]
    for ctl, end in c[1]:
        p = out[-1]
        out += [tuple(p[j] * (1 - t) ** 2 + 2 * ctl[j] * t * (1 - t) + end[j] * t * t for j in (0, 1)) for t in (0.25, 0.5, 0.75, 1)]
    return out


def inside(p, poly):
    hit = False
    for (ax, ay), (bx, by) in zip(poly, poly[1:] + poly[:1]):
        if (ay > p[1]) != (by > p[1]) and p[0] < (bx - ax) * (p[1] - ay) / (by - ay) + ax:
            hit = not hit
    return hit


def alternate(cs):
    """Even-odd contours turned so that a font's rule, which counts direction, fills the same."""
    polys = [flat(c) for c in cs]
    out = []
    for i, c in enumerate(cs):
        poly = polys[i]
        area = sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(poly, poly[1:] + poly[:1]))
        depth = sum(inside(poly[0], o) for j, o in enumerate(polys) if j != i)
        if (area > 0) != (depth % 2 == 0):
            ends = [c[0]] + [e for _, e in c[1]]
            c = (ends[-1], [(ctl, ends[k]) for k, (ctl, _) in reversed(list(enumerate(c[1])))])
        out.append(c)
    return out


def glyph(pieces):
    """One glyph in the font's units, y up."""
    cs = []
    for p in pieces:
        own = contours(p["d"])
        cs += alternate(own) if p.get("evenodd") else own
    ends, flags, pts = [], bytearray(), []
    for start, segs in cs:
        def put(p, on):
            q = (round(p[0] * SCALE), EM - round(p[1] * SCALE))
            pts.append(q)
            flags.append(1 if on else 0)

        put(start, True)
        for k, (ctl, end) in enumerate(segs):
            if ctl != end:
                put(ctl, False)
            if k < len(segs) - 1 or end != start:
                put(end, True)
        ends.append(len(pts) - 1)
    xs, ys = [p[0] for p in pts], [p[1] for p in pts]
    box = (min(xs), min(ys), max(xs), max(ys))
    data = struct.pack(">5h", len(ends), *box) + struct.pack(f">{len(ends)}HH", *ends, 0) + bytes(flags)
    for v in (xs, ys):
        data += struct.pack(f">{len(v)}h", *(b - a for a, b in zip([0] + v, v)))
    return data + b"\0" * (-len(data) % 4), box, len(pts), len(ends)


def total(b):
    b += b"\0" * (-len(b) % 4)
    return sum(struct.unpack(f">{len(b) // 4}I", b)) & 0xFFFFFFFF


def sealed(out, head):
    """The file with the sum its `head` table, which stands at `head`, says of the whole."""
    out[head + 8 : head + 12] = b"\0" * 4
    out[head + 8 : head + 12] = struct.pack(">I", (0xB1B0AFBA - total(bytes(out))) & 0xFFFFFFFF)
    return bytes(out)


def spaced(source, by, name):
    """A font whose every glyph takes `by` em more room after it, under `name`, as long as its own."""
    out = bytearray(source.replace(b"HostGrotesk", f"Host{name}".encode()).replace("Host Grotesk".encode("utf-16-be"), f"Host {name}".encode("utf-16-be")).replace("HostGrotesk".encode("utf-16-be"), f"Host{name}".encode("utf-16-be")))
    rows = range(12, 12 + 16 * struct.unpack_from(">H", out, 4)[0], 16)
    at = {bytes(out[r : r + 4]): struct.unpack_from(">II", out, r + 8) for r in rows}
    more = round(struct.unpack_from(">H", out, at[b"head"][0] + 18)[0] * by)
    widest, wide = at[b"hhea"][0] + 10, struct.unpack_from(">H", out, at[b"hhea"][0] + 34)[0]
    for place in [widest] + [at[b"hmtx"][0] + 4 * i for i in range(wide)]:
        was = struct.unpack_from(">H", out, place)[0]
        # A mark that stands on a letter takes no room, and goes on taking none.
        struct.pack_into(">H", out, place, was and max(0, was + more))
    struct.pack_into(">I", out, at[b"head"][0] + 8, 0)
    for r in rows:
        begin, size = at[bytes(out[r : r + 4])]
        struct.pack_into(">I", out, r + 4, total(bytes(out[begin : begin + size])))
    return sealed(out, at[b"head"][0])


def font(glyphs):
    empty = (b"", (0, 0, 0, 0), 0, 0)
    all_ = [empty] + glyphs
    loca, glyf = [0], b""
    for g in all_:
        glyf += g[0]
        loca.append(len(glyf))
    n = len(all_)
    box = (min(g[1][0] for g in glyphs), min(g[1][1] for g in glyphs), max(g[1][2] for g in glyphs), max(g[1][3] for g in glyphs))
    last = FIRST + len(glyphs) - 1
    seg = struct.pack(">HHHHHHH", 4, 32, 0, 4, 4, 1, 0) + struct.pack(">HHHHHhhHH", last, 0xFFFF, 0, FIRST, 0xFFFF, (1 - FIRST + 0x8000) % 0x10000 - 0x8000, 1, 0, 0)
    names = {1: "Intra Icons", 2: "Regular", 3: "Intra Icons", 4: "Intra Icons", 6: "IntraIcons"}
    blob, records = b"", b""
    for k, v in names.items():
        raw = v.encode("utf-16-be")
        records += struct.pack(">6H", 3, 1, 0x409, k, len(raw), len(blob))
        blob += raw
    tables = {
        "OS/2": struct.pack(">HhHHHhhhhhhhhhhh10s4I4sHHHhhhHHII", 4, EM, 400, 5, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, b"\0" * 10, 0, 1 << 28, 0, 0, b"INTR", 0x40, FIRST, last, EM, 0, 0, EM, 0, 0, 0)
        + struct.pack(">hhHHH", 0, EM, 0, 32, 1),
        "cmap": struct.pack(">HHHHI", 0, 1, 3, 1, 12) + seg,
        "glyf": glyf,
        "head": struct.pack(">IIIIHHqqhhhhHHhhh", 0x10000, 0x10000, 0, 0x5F0F3CF5, 3, EM, 0, 0, *box, 0, 8, 2, 1, 0),
        "hhea": struct.pack(">IhhhHhhhhhhhhhhhH", 0x10000, EM, 0, 0, EM, box[0], 0, box[2], 1, 0, 0, 0, 0, 0, 0, 0, n),
        "hmtx": b"".join(struct.pack(">Hh", EM, g[1][0]) for g in all_),
        "loca": struct.pack(f">{n + 1}I", *loca),
        "maxp": struct.pack(">IHHHHHHHHHHHHHH", 0x10000, n, max(g[2] for g in glyphs), max(g[3] for g in glyphs), 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0),
        "name": struct.pack(">HHH", 0, len(names), 6 + len(records)) + records + blob,
        "post": struct.pack(">IIhhIIIII", 0x30000, 0, 0, 0, 1, 0, 0, 0, 0),
    }

    k = len(tables)
    top = 2 ** int(math.log2(k)) * 16
    head = struct.pack(">IHHHH", 0x10000, k, top, int(math.log2(k)), k * 16 - top)
    at, body = 12 + 16 * k, b""
    for tag, b in sorted(tables.items()):
        head += struct.pack(">4sIII", tag.encode(), total(b), at + len(body), len(b))
        if tag == "head":
            fix = at + len(body)
        body += b + b"\0" * (-len(b) % 4)
    return sealed(bytearray(head + body), fix)


glyphs, arms, faint = [], {"regular": [], "filled": []}, []
names = []
for key in sorted(table):
    name = "".join(word[0].upper() + word[1:] for word in key.split("-"))
    names.append(name)
    for look in ("regular", "filled"):
        pieces = table[key][look]
        code = lambda: f"\\u{{{FIRST + len(glyphs) - 1:x}}}"
        glyphs.append(glyph([p for p in pieces if "alpha" not in p]))
        arms[look].append(f'        .{name} => "{code()}"')
        for p in pieces:
            if "alpha" in p:
                glyphs.append(glyph([p]))
                if look == "regular":
                    faint.append(f'        .{name} => .Some(("{code()}", {float(p["alpha"])}))')

rows = lambda xs: "\n".join(xs)
listed = rows("    " + ", ".join(names[i : i + 8]) + "," for i in range(0, len(names), 8))
names_table = f"""/// Written by scripts/lib/blood-icons.py from ui/assets/icons/fluent.json, with Icons.ttf.
namespace kit

@derive(Copy, Eq, Hash, Show)
pub enum Icon {{
{listed}
}}

/// Its letter in Icons.ttf: the outline, or its solid twin.
fn Icon.letter(i: Icon, filled: bool) -> str {{
    if filled {{ return i.solid() }}
    match i {{
{rows(arms["regular"])}
    }}
}}

priv fn Icon.solid(i: Icon) -> str {{
    match i {{
{rows(arms["filled"])}
    }}
}}

/// The icon saved under this name, as `folderAdd`.
pub fn Icon.named(name: str) -> Option<Icon> {{
    match name {{
{rows(f'        "{key}" => .Some(.{name})' for key, name in zip(sorted(table), names))}
        _ => .None
    }}
}}

/// Whose sign-in opens an account of ours, by the word the hub says it in: its name and its mark, as the sign-in page has them.
pub fn sign_in_with(id: str) -> Option<(str, Icon)> {{
    match id {{
{rows(f'        "{key}" => .Some(("{table[key]["signIn"]}", .{name}))' for key, name in zip(sorted(table), names) if "signIn" in table[key])}
        _ => .None
    }}
}}

/// A brand mark's second tone, and how much of the ink it takes.
fn Icon.faint(i: Icon) -> Option<(str, f32)> {{
    match i {{
{rows(faint)}
        _ => .None
    }}
}}
"""
with open(f"{kit}/Icons.ttf", "wb") as file:
    file.write(font(glyphs))
with open(f"{repo}/hub/theme-defaults.json") as file:
    apart = json.load(file)["type"]["t.keys"]["tracking"]
with open(f"{repo}/ui/assets/fonts/HostGrotesk.ttf", "rb") as file:
    sans = file.read()
# arene's `tracking.tight`.
for name, by, called in (("Keys", apart, "KeyWide"), ("Heads", -0.025, "Heading")):
    with open(f"{kit}/{name}.ttf", "wb") as file:
        file.write(spaced(sans, by, called))

if fonts_only:
    sys.exit()
with open(f"{kit}/icons.blood", "w") as file:
    file.write(names_table)
with open(f"{repo}/ui/assets/icons/file-icons-map.js") as file:
    source = file.read()
tables = []
for part, name in (("names", "NAME_ICONS"), ("extensions", "ENDING_ICONS"), ("folders", "FOLDER_ICONS")):
    body = re.search(rf"^  {part}: \{{\n(.*?)^  \}}", source, re.S | re.M)[1]
    pairs = sorted(re.findall(r'^    "?([^"\n]+?)"?: "([^"]+)",$', body, re.M), key=lambda p: p[0].encode())
    if len(pairs) != body.count("\n"):
        sys.exit(f"blood-icons.py: a line of {part} in file-icons-map.js is not read")
    tables.append(f"const {name}: [(str, str); {len(pairs)}] = [\n" + "".join(f'    ("{k}", "{v}")\n' for k, v in pairs) + "]\n")
with open(f"{kit}/file_icons.blood", "w") as file:
    file.write("/// Written by scripts/lib/blood-icons.py from ui/assets/icons/file-icons-map.js: the picture a name has, in order.\nnamespace kit\n\n" + "\n".join(tables))
