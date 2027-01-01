"""blood-theme.py <repo> <out> [hub|purple]: the theme's defaults in Blood, for the kit, or the base values alone for the
hub, or the agents' purple alone for computer use.

hub/theme-defaults.json is the one source, for the hub and the kit in Blood.
"""

import json
import os
import sys

repo, out, *hub = sys.argv[1:]
with open(f"{repo}/hub/theme-defaults.json") as file:
    d = json.load(file)


def write(text):
    with open(f"{out}.{os.getpid()}", "w") as file:
        file.write(text)
    os.replace(f"{out}.{os.getpid()}", out)


if hub == ["purple"]:
    write("\n".join([
        "/// Written by scripts/lib/blood-theme.py from hub/theme-defaults.json: what an agent's pointer is drawn in.",
        "namespace main",
        "",
        *(f"const PURPLE_{side.upper()}: str = {json.dumps(d['base'][f'iris.{side}'])}" for side in ("light", "dark")),
    ]) + "\n")
    sys.exit()

if hub:
    arms = [f"        {json.dumps(k)} => {json.dumps(json.dumps(v))}," for k, v in d["base"].items()]
    write("\n".join([
        "/// Written by scripts/lib/blood-theme.py from hub/theme-defaults.json.",
        "namespace state",
        "",
        "/// The version a saved theme's base values are read under.",
        f"const SCHEMA: u64 = {d['schemaVersion']}",
        "",
        "/// A base value's default, as JSON.",
        "fn default_of(key: str) -> str {",
        "    match key {",
        *arms,
        '        _ => "",',
        "    }",
        "}",
    ]) + "\n")
    sys.exit()

name = lambda k: k.replace(".", "_").replace("-", "_")


def number(v):
    return repr(float(v))


def struct(title, doc, fields):
    lines = [f"/// {doc}", "@derive(Copy, Eq)", f"pub struct {title} {{"]
    return "\n".join(lines + [f"    pub {k}: {t} = {v}" for k, t, v in fields] + ["}"])


base = []
for k, v in d["base"].items():
    hue = f"0x{v[1:]}" if isinstance(v, str) and v != "ink" else None
    # The accent alone may have no hue: it is the ink then.
    base.append((name(k), "Option<u32>", f".Some({hue})" if hue else ".None") if k == "accent" else (name(k), "u32", hue) if hue else (name(k), "f64", number(v)))


def setter(fn, doc, kind, value):
    arms = [f'        "{k}" => b.{name(k)} = {".Some(v)" if k == "accent" else "v"}' for k, v in d["base"].items() if isinstance(v, kind)]
    return "\n".join([f"/// {doc}", f"fn Base.{fn}(mut b: Base, key: str, v: {value}) {{", "    match key {", *arms, "        _ => ()", "    }", "}"])


sizes = [(name(k), "f32", number(v)) for part in ("sizes", "marks", "controls") for k, v in d[part].items()]
roles = []
for k, r in d["type"].items():
    said = f"TypeRole {{ size: {number(r['size'])}, line: {number(r['line'])}, weight: {int(r['weight'])}, mono: {str(r['mono']).lower()}, caps: {str(r['caps']).lower()}, tracking: {number(r['tracking'])} }}"
    roles.append((name(k), "TypeRole", said))

text = "\n\n".join([
    "/// Written by scripts/lib/blood-theme.py from hub/theme-defaults.json.\nnamespace kit",
    f"pub const FONT_UI: str = {json.dumps(d['fonts']['ui'])}\npub const FONT_MONO: str = {json.dumps(d['fonts']['mono'])}",
    f"/// The version a saved theme's base values are read under.\npub const SCHEMA: u64 = {d['schemaVersion']}",
    struct("Base", "The base values every token is derived from.", base),
    setter("number", "Sets the number `key` names, or nothing.", (int, float), "f64"),
    setter("colour", "Sets the colour `key` names, or nothing.", str, "u32"),
    struct("Sizes", "The fixed sizes: `s_icon`, `c_md`.", sizes),
    struct("Types", "The type roles.", roles),
]) + "\n"
write(text)
