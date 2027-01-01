"""blood-hub.py <repo> <folder>: the hub's records and routes for the screens in Blood, one file a set.

contract/routes and the plug-ins' routes.json are the source. A record is a struct with its JSON
names, `threads.follow` is `hub.threads_follow(input)`, and a stream's changes fold into its
snapshot as the contract's `change` says.

A choice in an answer is read by hand: a word it does not know is `.Unknown`. So one new word of a
provider, of git or of the page costs that word, never the answer it stands in.
"""

import glob
import json
import os
import re
import sys

repo, folder = sys.argv[1:]
ORDER = ["providers", "browser", "browser-native", "hub", "theme"]
WORDS = set("as break bind const continue defer derive else enum ensures errdefer extern fail fails false fn for from if impl in is layer let linear loop match move mut namespace needs package priv provide pub recur region requires return self service struct test trait true try type use view where while yield".split())
OWN = {"Option", "Result", "Vec", "Map", "Set", "Box", "Eq", "Hash", "Show", "Copy", "Default", "Ordering", "Nothing", "Change", "Live", "Keyed"}
SIGNED = {"delta", "ordinal", "code", "score", "place"}


def pascal(name):
    out = "".join(w[0].upper() + w[1:] for w in re.split(r"[^A-Za-z0-9]+", name) if w) or "Empty"
    return "N" + out if out[0].isdigit() else out


def snake(name):
    out = re.sub(r"([a-z0-9])([A-Z])", r"\1_\2", re.sub(r"[^A-Za-z0-9]+", "_", name)).lower()
    return f"r#{out}" if out in WORDS else out


def camel(name):
    head, *rest = name.removeprefix("r#").split("_")
    return head + "".join(w[:1].upper() + w[1:] for w in rest)


def doc(schema, pad=""):
    said = " ".join(schema.get("description", "").split())
    return [f"{pad}/// {said}"] if said else []


def bare(o):
    if isinstance(o, dict):
        return {k: bare(v) for k, v in o.items() if not (k in ("description", "example") and not (isinstance(v, dict) and "type" in v))}
    return [bare(x) for x in o] if isinstance(o, list) else o


class Set:
    """One route set: the blocks its file is made of, and what a `$ref` in it is called here."""

    made = {}

    def __init__(self, name, types):
        self.name, self.types, self.blocks, self.asked = name, types, [], False
        self.names = {n: self.claim(n, t) for n, t in types.items()}
        for n, t in types.items():
            if Set.made[self.names[n]][1] is self:
                self.define(self.names[n], t)

    def claim(self, name, schema):
        same = json.dumps(bare(schema), sort_keys=True)
        while name in OWN or name in Set.made and Set.made[name][0] != same:
            name = pascal(self.name) + name
        Set.made.setdefault(name, (same, self))
        return name

    def inline(self, name, schema):
        """The name of a record or a choice written in place."""
        name = self.claim(name, schema)
        if Set.made[name][1] is self and not any(f" {name} {{" in line for b in self.blocks for line in b):
            self.define(name, schema)
        return name

    def type(self, schema, name, key=""):
        """A schema's Blood type, and whether it is any JSON, kept as text."""
        if "$ref" in schema:
            return self.names[schema["$ref"].split("/")[-1]], False
        kind = schema.get("type")
        if "enum" in schema and kind == "string":
            return self.inline(name, schema), False
        if kind == "array":
            inner, raw = self.type(schema["items"], name)
            return ("str", True) if raw else (f"Vec<{inner}>", False)
        if kind == "object" and schema.get("properties"):
            return self.inline(name, schema), False
        if kind == "object" and isinstance(schema.get("additionalProperties"), dict):
            inner, raw = self.type(schema["additionalProperties"], name)
            return ("str", True) if raw else (f"Map<str, {inner}>", False)
        plain = {"string": "str", "boolean": "bool", "number": "f64", "integer": "i64" if key in SIGNED else "u64"}
        return (plain[kind], False) if kind in plain else ("str", True)

    def define(self, name, schema, given=False):
        if "enum" in schema and not self.asked:
            self.blocks.append(self.heard(name, schema))
            return
        if "enum" in schema:
            lines = doc(schema) + ["@derive(std.Json, std.Default, Copy, Eq, Hash, Show)", f"pub enum {name} {{"]
            for i, word in enumerate(schema["enum"]):
                lines += ([f"    @std.Default(default)"] if i == 0 else []) + [f"    @std.Json(rename: {json.dumps(word)})", f"    {pascal(word)}"]
            self.blocks.append(lines + ["}"])
            return
        if schema.get("type") != "object":
            sys.exit(f"blood-hub: {self.name}: {name} is neither a record nor a choice")
        lines = doc(schema) + [f"@derive(std.Json, {'' if given else 'std.Default, '}Eq)", '@std.Json(rename_all: "camelCase")', f"pub struct {name} {{"]
        for key, prop in schema.get("properties", {}).items():
            field = snake(key)
            kind, raw = self.type(prop, name + pascal(key), key)
            required = key in schema.get("required", [])
            says = ["raw: true"] if raw else []
            if camel(field) != key:
                says.append(f"rename: {json.dumps(key)}")
            if raw and not required:
                says.append("omit_empty: true")
            elif not required and kind.startswith("Vec<") and not given:
                says += ["omit_empty: true"]
            elif not required:
                kind, says = f"Option<{kind}>", says + ["omit_empty: true"]
            elif prop.get("nullable"):
                kind = f"Option<{kind}>"
            elif not given and not raw:
                says.append("default: true")
            first = "" if required else ' = ""' if raw else " = .None" if kind.startswith("Option<") else " = []"
            lines += doc(prop, "    ") + ([f"    @std.Json({', '.join(says)})"] if says else []) + [f"    pub {field}: {kind}{first}"]
        self.blocks.append(lines + ["}"])

    def heard(self, name, schema):
        """A choice as answers carry it: with a place for a word that is none of its own."""
        words = [(json.dumps(w), pascal(w)) for w in schema["enum"]]
        own = [(w, v) for w, v in words if v != "Unknown"]
        spelled = next((w for w, v in words if v == "Unknown"), '""')
        lines = doc(schema) + ["@derive(std.Default, Copy, Eq, Hash, Show)", f"pub enum {name} {{"]
        for i, (_, variant) in enumerate(own):
            lines += (["    @std.Default(default)"] if i == 0 else []) + [f"    {variant}"]
        lines += ["    /// A word this app does not know.", "    Unknown", "}", "", f"impl std.Json for {name} {{"]
        lines += [f"    fn to_json(x: {name}, mut out: [u8], mut at: u64) {{", "        let word: str = match x {"]
        lines += [f"            .{v} => {w}," for w, v in own] + [f"            .Unknown => {spelled},", "        }", "        std.Json.to_json(word, mut out, mut at)", "    }"]
        lines += [f"    fn from_json(bytes: [u8], mut at: u64) -> {name} fails {{ std.json.Bad }} {{ std.Json.from_json_at<{name}>(bytes, mut at, 0)? }}"]
        lines += [f"    fn from_json_at(bytes: [u8], mut at: u64, depth: u64) -> {name} fails {{ std.json.Bad }} {{", "        match std.Json.from_json_at<str>(bytes, mut at, depth)? {"]
        lines += [f"            {w} => .{v}," for w, v in own] + ["            _ => .Unknown,", "        }", "    }"]
        return lines + [f"    fn absent() -> {name} fails {{ std.json.Bad }} {{ .{own[0][1]} }}", "}"]

    def route(self, route):
        call, at = snake(route["name"]), pascal(route["name"])
        asks = dict(route.get("input") or {})
        if route.get("events"):  # whoever follows a stream says so (`Reads.follow`), not its input
            asks["properties"] = {k: v for k, v in asks.get("properties", {}).items() if k != "watch"}
        self.asked = True
        if asks.get("properties"):
            name = self.claim(at + "Input", asks)
            self.define(name, asks, given=True)
            says = f"pub fn {call}(asked: {name}) -> kit.Route {{ kit.route({json.dumps(route['name'])}, asked) }}"
        else:
            says = f"pub fn {call}() -> kit.Route {{ kit.route({json.dumps(route['name'])}, Nothing {{}}) }}"
        self.asked = False
        gives = route.get("output") or {}
        if "$ref" not in gives and gives.get("properties"):
            self.inline(at + "Output", gives)
        self.blocks.append(doc(route) + [says])
        if "snapshot" in route.get("events", {}):
            self.stream(route, at)

    def stream(self, route, at):
        """How the changes of a stream fold into its snapshot."""
        whole = route["events"]["snapshot"]["data"]
        into = self.names[whole["$ref"].split("/")[-1]] if "$ref" in whole else self.inline(at + "Output", whole)
        if into in Set.live:
            return
        Set.live.add(into)
        shape = self.types[whole["$ref"].split("/")[-1]] if "$ref" in whole else whole
        arms = []
        for event, said in route["events"].items():
            data, how = said["data"], said.get("change") or {}
            fields = self.types[data["$ref"].split("/")[-1]] if "$ref" in data else data
            if event == "snapshot":
                continue
            if not how or how["op"] == "merge":
                if bare(fields) == bare(shape):
                    arms.append((event, f"s = std.json.decode<{into}>(json)?", ".Whole"))
                elif how:
                    sys.exit(f"blood-hub: {route['name']}: {event} is no whole {into}")
                continue
            if how["op"] == "count":
                arms.append((event, f"s.{snake(how['field'])} = .Some((s.{snake(how['field'])} ?? 0) + 1)", ".Whole"))
                continue
            name = self.names[data["$ref"].split("/")[-1]] if "$ref" in data else self.inline(at + pascal(event), data)
            got = f"let got = std.json.decode<{name}>(json)?"
            if how["op"] == "set":
                arms.append((event, f"{got}; s.{snake(how['field'])} = move got.{snake(how['value'])}", ".Whole"))
                continue
            rows = f"s.{snake(how['list'])}"
            if how["op"] == "upsert":
                item = self.names[shape["properties"][how["list"]]["items"]["$ref"].split("/")[-1]]
                if item not in Set.keyed:
                    Set.keyed.add(item)
                    self.blocks.append([f"impl Keyed for {item} {{ fn key(r: {item}) -> view str {{ r.{snake(how.get('key', 'id'))} }} }}"])
                arms.append((event, got, f"put(mut {rows}, move got.{snake(how['row'])})"))
            elif how["op"] == "remove":
                arms.append((event, got, f"drop(mut {rows}, got.{snake(how['id'])})"))
            else:
                text, more = f"{rows}[i].{snake(how['field'])}", f"push(got.{snake(how['value'])})"
                # Cut back first, it is another text and no longer one that only grew.
                cut = f"; if got.{snake(how['at'])} is .Some(at) {{ {text} = kept({text}, at); {text}.{more}; return .Put(got.{snake(how['id'])}.clone()) }}" if "at" in how else ""
                arms.append((event, f"{got}; let .Some(i) = place({rows}, got.{snake(how['id'])}) else {{ return .None }}{cut}; {text}.{more}", f".Grew(got.{snake(how['id'])}.clone())"))
        lines = [f"impl Live for {into} {{", f"    fn change(mut s: {into}, name: str, json: str) -> Change fails {{ std.json.Bad }} {{", "        match name {"]
        for event, does, gives in arms:
            lines += [f"            {json.dumps(event)} => {{"] + [f"                {step}" for step in (does + "; " + gives).split("; ")] + ["            }"]
        self.blocks.append(lines + ["            _ => .None", "        }", "    }", "}"])


Set.live, Set.keyed = set(), set()


def files():
    for path in glob.glob(f"{repo}/contract/routes/*/set.json"):
        with open(path) as file:
            head = json.load(file)
        routes = []
        for one in sorted(glob.glob(f"{os.path.dirname(path)}/*.json")):
            if one != path:
                with open(one) as file:
                    routes.append(json.load(file))
        yield head["set"], head.get("types", {}), routes
    for plugin in ["code", "tasks"]:
        with open(f"{repo}/plugins/{plugin}/routes.json") as file:
            head = json.load(file)
        yield head["set"], head.get("types", {}), head["routes"]


# What two sets share by name and shape is one record; one that differs carries its set's name.
place = lambda s: (ORDER.index(s[0]) if s[0] in ORDER else len(ORDER), s[0])
os.makedirs(folder, exist_ok=True)
for name, types, routes in sorted(files(), key=place):
    for route in routes:
        for said in route.get("events", {}).values():
            if (said.get("change") or {}).get("op") == "count":
                whole = types[route["events"]["snapshot"]["data"]["$ref"].split("/")[-1]]
                whole["properties"][said["change"]["field"]] = {"type": "integer", "description": "How many changes came since the snapshot; counted here."}
    made = Set(name, types)
    for route in routes:
        made.route(route)
    head = f"/// The \"{name}\" routes and their records. Written by scripts/lib/blood-hub.py from the contract."
    path = f"{folder}/{name.replace('-', '_')}.blood"
    with open(f"{path}.{os.getpid()}", "w") as file:
        file.write("\n\n".join([head + "\nnamespace hub"] + ["\n".join(b) for b in made.blocks]) + "\n")
    os.replace(f"{path}.{os.getpid()}", path)
