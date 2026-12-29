"""Fixture profiles for journey import (#216): python3 import-profiles.py <Application Support> [suffix].

Writes a Chrome Default profile (a bookmark, a history visit, a plaintext login), an Arc profile
(a space with one pin, an extension, a plaintext cookie: importing it never asks the Keychain)
and an Aside named profile with an extension, where the hub's importers look for them.

[suffix] (#528): appended to the Aside profile folder name (Default<suffix>) and the Arc
space id (space-work<suffix>), so a journey running on a populated root (the twin) cannot
collide with a real space already held under (source, id) and be skipped as already there.
The journey passes a per-run suffix and imports that Aside profile by its suffixed name.
"""
import json, os, sqlite3, sys
support = sys.argv[1]
suffix = sys.argv[2] if len(sys.argv) > 2 else ""
aside_profile = "Default" + suffix
arc_space = "space-work" + suffix
def chrome(d):
    bookmarks = {"roots": {"bookmark_bar": {"type": "folder", "name": "Bookmarks bar", "children": [
        {"type": "url", "name": "Fixture Bookmark", "url": "https://fixture.example/imported", "date_added": "13380000000000000"}]},
      "other": {"type": "folder", "name": "Other bookmarks", "children": []}, "synced": {"type": "folder", "name": "Mobile bookmarks", "children": []}}}
    open(d + "/Bookmarks", "w").write(json.dumps(bookmarks))
    h = sqlite3.connect(d + "/History")
    h.execute("CREATE TABLE urls (id INTEGER PRIMARY KEY, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER DEFAULT 0, typed_count INTEGER DEFAULT 0, last_visit_time INTEGER, hidden INTEGER DEFAULT 0)")
    h.execute("CREATE TABLE visits (id INTEGER PRIMARY KEY, url INTEGER, visit_time INTEGER, transition INTEGER DEFAULT 0)")
    h.execute("INSERT INTO urls VALUES (1, 'https://fixture.example/imported', 'Fixture Bookmark', 1, 1, 13380000000000000, 0)")
    h.execute("INSERT INTO visits VALUES (1, 1, 13380000000000000, 536870913)")  # PAGE_TRANSITION_LINK | CHAIN_END
    h.commit(); h.close()
    login = sqlite3.connect(d + "/Login Data")
    login.execute("CREATE TABLE logins (origin_url VARCHAR NOT NULL, action_url VARCHAR, username_element VARCHAR, username_value VARCHAR, password_element VARCHAR, password_value BLOB, signon_realm VARCHAR NOT NULL, date_created INTEGER)")
    login.execute("INSERT INTO logins VALUES ('https://fixture.example/', '', '', 'fixture-user', '', 'fixture-pass', 'https://fixture.example/', 13380000000000000)")
    login.commit(); login.close()
chrome(support + "/Google/Chrome/Default")
# Arc and Aside (#50)
def bookmarks(url, title):
    return {"roots": {"bookmark_bar": {"type": "folder", "name": "Bookmarks bar", "children": [
        {"type": "url", "name": title, "url": url, "date_added": "13380000000000000"}]},
      "other": {"type": "folder", "name": "Other bookmarks", "children": []},
      "synced": {"type": "folder", "name": "Mobile bookmarks", "children": []}}}
arc = support + "/Arc/User Data/Default"
aside = support + "/Aside/User Data/" + aside_profile
open(arc + "/Bookmarks", "w").write(json.dumps(bookmarks("https://arc-fixture.example/home", "Arc Fixture")))
open(aside + "/Bookmarks", "w").write(json.dumps(bookmarks("https://aside-fixture.example/home", "Aside Fixture")))
# Arc sidebar: standalone pair first (as real files have), then the global main container.
sidebar = {"version": 1, "sidebar": {"containers": [
    {"standalone": {"_0": "little-arc"}}, {"spaces": [], "items": []},
    {"global": {}}, {
        "topAppsContainerIDs": [],
        "spaces": [arc_space, {
            "id": arc_space, "title": "Work", "profile": {"default": True},
            "containerIDs": ["unpinned", arc_space + "-today", "pinned", arc_space + "-pinned"]}],
        "items": [arc_space + "-pinned",
            {"id": arc_space + "-pinned", "parentID": "", "childrenIds": ["pin-work"], "data": {"itemContainer": {}}},
            "pin-work",
            {"id": "pin-work", "parentID": arc_space + "-pinned", "title": "Pinned Work", "data": {"tab": {"savedURL": "https://pinned-work.example/arc", "savedTitle": ""}}}],
    },
]}}
open(support + "/Arc/StorableSidebar.json", "w").write(json.dumps(sidebar))
# Aside's named profile lives in Local State's profile.info_cache, keyed by folder name.
open(support + "/Aside/User Data/Local State", "w").write(
    json.dumps({"profile": {"info_cache": {aside_profile: {"name": "Aside Work"}}}}))
# One plaintext cookie (no encrypted_value): importing it never asks the Keychain.
cookies = sqlite3.connect(arc + "/Network/Cookies")
cookies.execute("CREATE TABLE cookies(creation_utc INTEGER, host_key TEXT, name TEXT, value TEXT, encrypted_value BLOB, path TEXT, expires_utc INTEGER, is_secure INTEGER, is_httponly INTEGER, samesite INTEGER)")
cookies.execute("INSERT INTO cookies VALUES (13380000000000000, 'arc-fixture.example', 'session', 'fixture-cookie', '', '/', 0, 1, 1, -1)")
cookies.commit(); cookies.close()
# One installed extension per profile: listed for reinstall, installed nowhere.
open(arc + "/Extensions/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/1.0/manifest.json", "w").write(
    json.dumps({"name": "Arc Fixture Tool", "version": "1.0"}))
open(aside + "/Extensions/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/2.0/manifest.json", "w").write(
    json.dumps({"name": "Aside Fixture Tool", "version": "2.0"}))
