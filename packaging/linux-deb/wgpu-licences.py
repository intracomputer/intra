#!/usr/bin/env python3
"""wgpu-licences.py <libwgpu_native.so> <its release's tag>: writes wgpu-licences.json beside it: whose code is in the
copy of wgpu-native the Linux package holds, and each one's licence.

The release ships no such list. Its Cargo.lock at the tag pins the crates; each crate's own Cargo.toml says which of them
a Linux x86_64 library takes in (not what only builds it, and not what is another system's). It reads
raw.githubusercontent.com and static.crates.io. Run it whenever the library changes: `of` is the build ID of the library it was
made for, and scripts/lib/licences.py refuses any other.
"""

import concurrent.futures
import io
import json
import os
import re
import subprocess
import sys
import tarfile
import tomllib
import urllib.request

here = os.path.dirname(os.path.abspath(__file__))
TARGET = {"target_os": "linux", "target_arch": "x86_64", "target_family": "unix", "target_env": "gnu", "target_pointer_width": "64", "target_endian": "little", "target_vendor": "unknown"}


def get(url):
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "wgpu-licences"}), timeout=60) as got:
        return got.read()


def crate(name, version):
    """What a crate holds at its top, by name."""
    data = get(f"https://static.crates.io/crates/{name}/{name}-{version}.crate")
    with tarfile.open(fileobj=io.BytesIO(data)) as tar:
        return {m.name.split("/", 1)[1]: tar.extractfile(m).read() for m in tar if m.isfile()}


def holds(said):
    """Whether a `[target.'...']` key is true of the target."""
    if not said.startswith("cfg("):
        return said == "x86_64-unknown-linux-gnu"
    words = re.findall(r'"[^"]*"|\w+|[(),=]', said[3:])

    def read(at):
        word = words[at]
        if word == "(":
            value, at = read(at + 1)
            return value, at + 1
        if word in ("all", "any", "not"):
            values, at = [], at + 2
            while words[at] != ")":
                value, at = read(at)
                values.append(value)
                at += words[at] == ","
            return {"all": all(values), "any": any(values), "not": not any(values)}[word], at + 1
        if at + 1 < len(words) and words[at + 1] == "=":
            return TARGET.get(word) == words[at + 2].strip('"'), at + 3
        return word == "unix", at + 1

    return read(0)[0]


def takes_in(manifest):
    """The names of the packages a crate's library is built from, for the target."""
    tables = [manifest] + [table for said, table in manifest.get("target", {}).items() if holds(said)]
    return {(spec.get("package") if isinstance(spec, dict) else None) or name for table in tables for name, spec in table.get("dependencies", {}).items()}


def main():
    library, tag = sys.argv[1:] if len(sys.argv) == 3 else sys.exit("usage: wgpu-licences.py <libwgpu_native.so> <tag>")
    source = f"https://raw.githubusercontent.com/gfx-rs/wgpu-native/{tag}"
    locked = tomllib.loads(get(f"{source}/Cargo.lock").decode())["package"]
    versions = {}
    for one in locked:
        versions.setdefault(one["name"], []).append(one)

    def find(said):  # a lock's dependency is `name` or `name version`
        name, _, version = said.partition(" ")
        return next(p for p in versions[name] if not version or p["version"] == version.split()[0])

    seen, found = set(), []
    root = tomllib.loads(get(f"{source}/Cargo.toml").decode())
    shared = root.get("workspace", {}).get("dependencies", {})
    # The root alone takes a dependency's package from its workspace; a published crate's manifest says it itself.
    for table in [root, *root.get("target", {}).values()]:
        for name, spec in table.get("dependencies", {}).items():
            if isinstance(spec, dict) and spec.get("workspace"):
                table["dependencies"][name] = shared[name]
    todo = [(find("wgpu-native"), root, None)]
    with concurrent.futures.ThreadPoolExecutor(12) as pool:
        while todo:
            next_ones = []
            for pin, manifest, files in todo:
                wanted = takes_in(manifest)
                for said in pin.get("dependencies", []):
                    dep = find(said)
                    key = (dep["name"], dep["version"])
                    if dep["name"] in wanted and key not in seen:
                        seen.add(key)
                        next_ones.append((dep, pool.submit(crate, *key)))
            todo = []
            for dep, got in next_ones:
                files = got.result()
                manifest = tomllib.loads(files["Cargo.toml"].decode())
                if not manifest.get("lib", {}).get("proc-macro", manifest.get("lib", {}).get("proc_macro")):
                    todo.append((dep, manifest, files))
                    found.append((dep, manifest, files))

    own = {name: get(f"{source}/{name}").decode().strip() for name in ("LICENSE.MIT", "LICENSE.APACHE")}
    packages, bare = [], []
    for dep, manifest, files in sorted(found, key=lambda f: (f[0]["name"], f[0]["version"])):
        said = manifest["package"].get("license", "").replace("/", " OR ")
        texts = [files[f].decode().strip() for f in sorted(files) if re.match(r"(licen[cs]e|copying|copyright|notice|unlicense)", f, re.I) and "/" not in f]
        if not texts:
            by = ", ".join(manifest["package"].get("authors", [])) or "nobody it names"
            bare.append(f"{dep['name']} {dep['version']} ({said}, by {by})")
            texts = [f"The crate ships no licence text. Its manifest says {said}, by {by}."]
            texts += [own["LICENSE.APACHE"]] if said == "Apache-2.0" else []
        packages.append({"name": dep["name"], "version": dep["version"], "licence": said, "text": "\n\n".join(texts)})
    # The library's own, first.
    packages.insert(0, {"name": "wgpu-native", "version": tag.removeprefix("v"), "licence": "MIT OR Apache-2.0", "text": "\n\n".join(own.values())})
    notes = subprocess.run(["readelf", "-n", library], capture_output=True, text=True, check=True).stdout
    of = (re.search(r"Build ID: (\w+)", notes) or sys.exit(f"{library} has no build ID"))[1]
    with open(f"{here}/wgpu-licences.json", "w", encoding="utf-8") as to:
        json.dump({"of": of, "packages": packages}, to, indent=1, ensure_ascii=False)
        to.write("\n")
    print(f"{len(packages)} packages")
    for one in bare:
        print(f"no licence text in the crate: {one}")


main()
