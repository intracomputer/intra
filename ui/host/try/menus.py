#!/usr/bin/env python3
"""menus.py <run> <pid>: a walk for chromium.sh (TRY=menus.py). Every key the Mac's menu bar tells of does what its item says, and an item
picked there does what its key does, from a page, a chat and Settings. With the developer tools open, what opens over the page has the keys."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, done, els, part, press, say, shot, until
from keyboard import browser, chat, code, key, opens, page, row, text, who, wipe
PARTS = ("the menu bar", "the developer tools")  # chromium.sh fails a walk of which one was never played

opens("tide"); chat(); press("composer-input"); browser()
# Every key the Mac's menu bar tells of there does what its item says (ui/app/menu_bar.blood): what is not the window's is told by its number.
THEIRS = {"33003", "33006", "34012", "35004", "35007", "40005", "40023"}
def offered():
    """The keys the menu bar tells of, by Chromium's number of the command: (key, whether it can be picked)."""
    items = [i.split("|") for i in ask("menu-chords")[3:].split(";;")]
    return {i[3]: (i[0], i[1] == "1") for i in items if len(i) > 4 and (i[2].startswith("commandDispatch") or i[2] == "showPreferences:")}, {i[0] for i in items if len(i) > 4 and i[1] == "1"}
def bar(place): open(f"{os.environ['TRY_OUT']}/bar-{place}.txt", "w").write("\n".join(ask("menu-chords all")[3:].split(";;")))
row("tide"); there, all_keys = offered(); bar("page")
told = [tag for tag, (k, _) in there.items() if k == "cmd-j"]
say(told in ([], ["90006"]) and "40009" not in there, f"no item tells of Command J but Ask, and there is no bookmarks bar: {told}")
ours = {"34057", "34014", "34000", "34001", "34028", "34015", "39001", "40000", "39002", "40013", "35003", "37000", "37001", "37002", "34061", "33002", "33007", "38001", "38002", "38003", "35002", "40004", "33000", "33001", "40010", "40011", "35000", "34062", "34063", "40012", "40015", "52500", "90003", "90004", "90005", "90006"}
say(ours <= set(there) and set(there) <= ours | THEIRS, f"each item with a key is one that is known: {sorted(set(there) - ours - THEIRS)} are not, {sorted(ours - set(there))} have none")
code(); press("composer-input"); there, _ = offered(); bar("chat")
say(all(there[t][1] for t in ("34014", "34000", "39001", "40010", "40000", "40012", "37000", "90007", "90009", "40011")) and not any(there[t][1] for t in ("33002", "33007", "38001", "38002", "38003", "35002")), f"in a chat an item can be picked where its key works: {there}")
words = {i[3]: i[4] for i in (i.split("|") for i in ask("menu-chords")[3:].split(";;")) if len(i) > 4}
stands = lambda: {i[3]: (i[0], i[1] == "1", i[4], i[5]) for i in (i.split("|") for i in ask("menu-chords all")[3:].split(";;")) if len(i) > 5 and i[3] != "0"}
now = stands(); say(now["90007"] == ("cmd-p", True, "Go to File…", "File") and now["90009"] == ("cmd-shift-i", True, "Show Changes", "View") and now["90010"] == ("cmd-d", True, "Bookmark Thread", "Bookmarks"), f"each key stands in the menu of what it does there: {now['90007']}, {now['90009']}")
say(now["35003"][:2] == ("", False) and now["35000"][:2] == ("", False), f"and not beside what it does on a page: {now['35003']}, {now['35000']}"); shot("chat")
browser(); row("tide"); now = stands(); say(now["35003"] == ("cmd-p", True, "Print…", "File") and now["35000"] == ("cmd-d", True, "Bookmark This Tab…", "Bookmarks") and now["90007"][:2] == ("", False) and now["90009"][:2] == ("", False), f"on a page it is the other way round: {now['35003']}, {now['35000']}, {now['90007']}, {now['90009']}")
code(); press("composer-input"); ask("menu show changes"); say(bool(until(4, lambda: any((e["text"] or e["name"] or "").startswith("Diff") for e in els()))), "Show Changes, picked, shows them"); shot("changes"); ask("menu show changes"); time.sleep(0.6); press("composer-input")
# The layout names Delete and the arrows by other codes than AppKit: a chord with one went past the window, and into the message box.
ask("type low"); key("cmd+shift \x7f 51", 1.5); say(bool(until(5, lambda: at("clear-go") and "Clear browsing data, dialog" in who() and not at("composer-input"))), "Command Shift Delete, in a message box, opens what clears the browser's data"); code(); say(text("composer-input") == "low", f"and leaves what was written: {text('composer-input')!r}")
key("cmd+alt left", 0.8); say(bool(until(3, lambda: not at("composer-input"))), "Command Option Left, in a chat, goes to the tab over it"); code(); press("composer-input"); wipe()
ask("menu open location"); say(bool(until(3, lambda: at("new-tab-kind-ask"))), "Open Location, picked in a chat, opens the box of New tab"); key("- esc", 0.6)
# The box Open File shows is the Mac's own: the driver answers it, with nothing and then with a file.
opened = os.path.join(sys.argv[1], "opened.html"); open(opened, "w").write("<title>Opened here</title><p>from the disk</p>")
for how in (lambda: key("cmd o", 0.4), lambda: ask("menu open file")):
    how(); say(bool(until(3, lambda: ask("panel").startswith("ok open, files"))), f"Command O and Open File, in a chat, ask for a file: {ask('panel')}"); ask("panel cancel"); time.sleep(0.4); say(at("composer-input") is not None, "with none chosen the chat stays")
key("cmd o", 0.4); until(3, lambda: ask("panel") != "ok none"); ask(f"panel choose {opened}"); say(bool(until(6, lambda: at("Opened here") and not at("composer-input"))), "and the file chosen opens in a tab in front"); shot("opened"); code(); press("composer-input")
key("cmd ,", 1.0); ask("menu show full history"); say(bool(until(3, lambda: at("Search history") and not at("Providers"))), "Show Full History, picked in Settings, leaves it and opens History"); shot("menu-history")
# The words and the things of the menu bar are Intra's, and nothing in it opens a box of the browser underneath.
code(); press("composer-input"); every = {i[3]: i[4] for i in (i.split("|") for i in ask("menu-chords all")[3:].split(";;")) if len(i) > 4 and i[3] != "0"}
gone = {"40009", "40250", "40014", "34002", "34058", "35011", "40253", "34049", "40288", "40020", "40008", "35001"}
say(not gone & set(every) and not [t for t in every.values() if any(w in t for w in ("Incognito", "Vertical", "Chrome", "Help", "Delete Browsing"))], f"nothing of the browser underneath is in the menu bar: {every}")
lines = [i.split("|") for i in ask("menu-chords all")[3:].split(";;")]; bars = {i[5].split("/")[0] for i in lines}; runs = [(i[5], i[3]) for i in lines if i[2] == "commandDispatch:"]
say(bars - {""} <= {"Intra", "File", "Edit", "View", "History", "Bookmarks", "Tab", "Window"} and len(runs) == len(set(runs)), f"no menu of the browser's profiles, and no command twice in a menu: {bars}, {[r for r in runs if runs.count(r) > 1]}")
helps = [i for i in lines if i[2] == "helpMenu"]; say(len(helps) == 1 and helps[0][4:] == ["Help", ""], f"the last menu is Help, which macOS gives its search field: {helps}")
twice = [i[5] for i, n in zip(lines, lines[1:]) if i[2] == n[2] == "separator" and i[5] == n[5]]
say(not twice, f"no two lines of a menu stand together: {twice}")
say({every.get(t) for t in ("34001", "40013", "34061", "90001", "90002", "90006")} == {"New Private Window", "Clear Browsing Data…", "Toggle Sidebar", "New Thread", "Add Project…", "Ask About This Page"}, "private, Clear, chats, projects and Ask are in it")
for words, where in (("about intra", "About"), ("settings", "Appearance")):
    browser(); row("tide"); ask(f"menu {words}"); say(bool(until(3, lambda: any(where in (e["text"] or e["name"] or "") for e in els()) and "Embedded" in who())), f"{words}, picked over a page, opens our Settings: {who()}"); shot("menu-" + words.split(" ")[0]); key("- esc", 0.8)
def named(words): return any(words in (e["name"] or "") for e in els())
browser(); row("tide"); ask("menu duplicate tab"); time.sleep(1.5); key("cmd+alt n", 1.0); say(bool(until(5, lambda: named("Close split view"))), "Command Option N puts the page and another beside each other"); shot("split")
ask("menu split view"); say(bool(until(5, lambda: not named("Close split view"))), "Split View, picked, takes them apart"); key("cmd w", 1.2); row("tide")
ask("menu new thread"); say(bool(until(3, lambda: at("new-tab-kind-ask"))), "New Thread, picked over a page, opens the box of New tab"); key("- esc", 0.6); browser(); row("tide")
part("the menu bar")
# The developer tools have the keys until something of ours opens: what is typed is in it, and Escape closes it.
key("alt+cmd i", 3.0); ask("click 1090 610"); time.sleep(0.4)
for keys in ("cmd l", "cmd t"):
    key(keys, 0.8); ask("type river"); time.sleep(0.4); say(any((e["text"] or "") == "river" for e in els()) and "ours" in who(), f"{keys}, with the developer tools open, has what is typed: {who()}"); shot("tools-" + keys.replace(" ", "-"))
    key("- esc", 0.4); key("- esc", 0.6); say(not any((e["text"] or "") == "river" for e in els()) and "ours" not in who(), f"Escape closes it and the page's side has the keys: {who()}"); ask("click 1090 610"); time.sleep(0.4)
key("alt+cmd i", 1.5); page("w, after the developer tools closed")
part("the developer tools")
done()
