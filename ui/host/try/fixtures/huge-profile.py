#!/usr/bin/env python3
"""Generate a synthetic huge browser profile for the import-freeze drive flow.

Nothing here is captured from a real person's profile: it builds synthetic rows from measured
counts, field lengths and character sets (long titles, non-Latin scripts, deep bookmark folders).
Usage: huge-profile.py <Application Support dir> [--source aside|chrome] [--history 50000]
       [--bookmarks 5000] [--folders 60]
Writes either Aside/User Data/Default (what the import-freeze flow imports) or Google/Chrome/Default.
"""
import argparse
import json
import os
import random
import sqlite3
import sys

argp = argparse.ArgumentParser()
argp.add_argument("support")
argp.add_argument("--source", choices=["aside", "chrome"], default="aside")
argp.add_argument("--history", type=int, default=50000)
argp.add_argument("--bookmarks", type=int, default=5000)
argp.add_argument("--folders", type=int, default=60)
args = argp.parse_args()

rng = random.Random(20261216)
TITLE_SCRIPTS = [
    "A very long synthetic page title that keeps going with details about the page and its context ",
    "很长的中文标题用于测试导入历史和书签的渲染性能以及截断行为 ",
    "очень длинный русский заголовок для проверки импорта истории и закладок ",
    "título largo en español para probar la importación del historial y los marcadores ",
    "عنوان عربي طويل لاختبار استيراد السجل والإشارات المرجعية ",
    "日本語のとても長いタイトルでインポートの描画負荷を確認する ",
]
WORDS = [
    "docs", "design", "release", "roadmap", "notes", "issues", "pull", "review", "search",
    "dashboard", "settings", "profile", "history", "bookmarks", "project", "workspace",
]

def title_for(i: int) -> str:
    base = TITLE_SCRIPTS[i % len(TITLE_SCRIPTS)]
    return f"{base} {i} " + "-".join(rng.choice(WORDS) for _ in range(18))

def url_for(i: int, kind: str = "history") -> str:
    host = f"{(kind)}{i % 397}.synthetic.invalid"
    return f"https://{host}/section/{i % 41}/item/{i}?ref=fixture&lang={['en','pt','zh','ru','ar','ja'][i % 6]}&note=" + ("x" * (12 + i % 60))

def write_bookmarks(profile: str, count: int, folders: int) -> None:
    folder_nodes = []
    per_folder = max(1, count // max(1, folders))
    remaining = count
    for f in range(folders):
        n = per_folder if f < folders - 1 else remaining
        n = min(n, remaining)
        remaining -= n
        children = []
        for j in range(n):
            idx = f * per_folder + j
            children.append({
                "date_added": "13436493184840041",
                "guid": f"00000000-0000-4000-8000-{idx:012d}",
                "id": str(1000 + idx),
                "name": title_for(idx),
                "type": "url",
                "url": url_for(idx, "bookmark"),
            })
        folder_nodes.append({
            "children": children,
            "date_added": "13436493184840041",
            "date_modified": "13441650021854568",
            "guid": f"11111111-0000-4000-8000-{f:012d}",
            "id": str(100 + f),
            "name": f"Synthetic folder {f + 1} " + TITLE_SCRIPTS[f % len(TITLE_SCRIPTS)][:24],
            "type": "folder",
        })
    roots = {
        "bookmark_bar": {
            "children": folder_nodes,
            "date_added": "13436493184840041",
            "date_modified": "13441650021854568",
            "guid": "22222222-0000-4000-8000-000000000001",
            "id": "1",
            "name": "Bookmarks bar",
            "type": "folder",
        },
        "other": {
            "children": [],
            "date_added": "13436493184840041",
            "date_modified": "13441650021854568",
            "guid": "22222222-0000-4000-8000-000000000002",
            "id": "2",
            "name": "Other bookmarks",
            "type": "folder",
        },
        "synced": {
            "children": [],
            "date_added": "13436493184840041",
            "date_modified": "13441650021854568",
            "guid": "22222222-0000-4000-8000-000000000003",
            "id": "3",
            "name": "Mobile bookmarks",
            "type": "folder",
        },
    }
    with open(os.path.join(profile, "Bookmarks"), "w", encoding="utf-8") as fh:
        json.dump({"checksum": "00000000000000000000000000000000", "roots": roots, "version": 1}, fh, ensure_ascii=False)

def write_history(profile: str, count: int) -> None:
    path = os.path.join(profile, "History")
    try:
        os.unlink(path)
    except FileNotFoundError:
        pass
    db = sqlite3.connect(path)
    db.execute("CREATE TABLE urls (id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER DEFAULT 0, typed_count INTEGER DEFAULT 0, last_visit_time INTEGER, hidden INTEGER DEFAULT 0)")
    db.execute("CREATE TABLE visits (id INTEGER PRIMARY KEY, url INTEGER, visit_time INTEGER, from_visit INTEGER DEFAULT 0, transition INTEGER DEFAULT 0, segment_id INTEGER DEFAULT 0, visit_duration INTEGER DEFAULT 0, incremented_omnibox_typed_score INTEGER DEFAULT 0, opener_visit INTEGER DEFAULT 0)")
    # Chromium's WebKit epoch: microseconds since 1601-01-01.
    base = 13380000000000000
    rows = []
    for i in range(count):
        rows.append((
            1 + i,
            url_for(i),
            title_for(i),
            1 + (i % 7),
            1 if i % 11 == 0 else 0,
            base + i * 1000003,
            0,
        ))
    db.executemany("INSERT INTO urls VALUES (?,?,?,?,?,?,?)", rows)
    rows = []
    for i in range(count):
        rows.append((1 + i, 1 + i, base + i * 1000003, 0, 805306368, 0, 1000, 0, 0))
    db.executemany("INSERT INTO visits VALUES (?,?,?,?,?,?,?,?,?)", rows)
    db.commit()
    db.close()

def main() -> int:
    support = os.path.abspath(args.support)
    rel = "Aside/User Data" if args.source == "aside" else "Google/Chrome"
    user_data = os.path.join(support, rel)
    profile = os.path.join(user_data, "Default")
    os.makedirs(profile, exist_ok=True)
    write_bookmarks(profile, args.bookmarks, args.folders)
    write_history(profile, args.history)
    # Aside's named profile comes from Local State; no cookies, login data or keychain material.
    if args.source == "aside":
        with open(os.path.join(user_data, "Local State"), "w", encoding="utf-8") as fh:
            json.dump({"profile": {"info_cache": {"Default": {"name": "Aside Work"}}}}, fh)
    print(profile)
    return 0

if __name__ == "__main__":
    sys.exit(main())
