#!/usr/bin/env python3
"""Proves a hub answers: hub-probe.py <root>/hub [route ...]

Reads the hub's address file ({"url", "token"}), fetches /catalogue, then calls each named read
route (default: browser.tabs, threads.list) over POST /rpc with empty params, and prints one
line per route with its time. Exits 1 at the first thing that does not answer, naming it.
Used by `./dev serve --check` (the hub alone).
"""
import json
import sys
import time
import urllib.request

DEFAULT_ROUTES = ("browser.tabs", "threads.list")


def main(argv):
    if len(argv) < 2:
        print(__doc__, file=sys.stderr)
        return 2
    try:
        address = json.load(open(argv[1], encoding="utf-8"))
        url, token = address["url"], address["token"]
    except (OSError, ValueError, KeyError) as e:
        print(f"address file {argv[1]}: {e}")
        return 1

    def call(path, body=None):
        req = urllib.request.Request(
            url + path,
            data=body,
            headers={"Authorization": "Bearer " + token, "content-type": "application/json"},
        )
        with urllib.request.urlopen(req, timeout=10) as r:
            return json.loads(r.read())

    try:
        sets = call("/catalogue")
    except Exception as e:  # noqa: BLE001 - the failure is the report
        print(f"catalogue: {e}")
        return 1
    routes = {r["name"] for s in sets for r in s.get("routes", [])}
    if not routes:
        print("catalogue lists no routes")
        return 1
    for name in argv[2:] or DEFAULT_ROUTES:
        if name not in routes:
            print(f"{name} is not in the catalogue")
            return 1
        t = time.time()
        # -32004 "no program serves it": the program that serves the route has not registered
        # yet (a caller probes while the shell is still coming up), so wait for it, briefly.
        while True:
            try:
                r = call("/rpc", json.dumps({"id": 1, "method": name, "params": {}}).encode())
            except Exception as e:  # noqa: BLE001
                print(f"{name}: {e}")
                return 1
            if r.get("error", {}).get("code") != -32004 or time.time() - t > 10:
                break
            time.sleep(0.1)
        if "result" not in r:
            print(f"{name} answered {json.dumps(r)[:200]}")
            return 1
        print(f"{name} {time.time() - t:.1f}s")
    print(f"{len(sets)} sets, {len(routes)} routes at {url}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
