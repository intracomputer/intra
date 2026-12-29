#!/usr/bin/env python3
"""picked.py <run> <pid>: a walk for chromium.sh (TRY=picked.py). A page has every plain key however the person came back to it, as in keys.py;
and the window's own chords are the window's while a page has the keys."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, part, press, say, shot, until
from keyboard import browser, chat, code, heard, key, opens, page, row, tabs, who
PARTS = ("the page picked", "the window's chords")  # chromium.sh fails a walk of which one was never played

opens("tide", "harbour"); chat(); browser()
# The keyboard leaves its light on our buttons: after each of these the page is what the person sees and last chose.
row("harbour"); key("cmd k", 0.8); ask("type tide"); time.sleep(0.8); key("- enter", 1.0); page("j, picked from the palette with Return")
row("harbour"); row("tide"); key("cmd k", 0.8); key("- esc", 0.8); page("k, opened by its row, then the palette opened and closed")
row("tide"); press("More"); time.sleep(0.4); key("- esc", 0.8); page("l, opened by its row, then a menu closed by Escape")
row("tide"); press("More"); time.sleep(0.4); key("- down", 0.2); key("- esc", 0.8); page("m, the same, with an arrow in the menu")
press("side-settings"); time.sleep(1); key("- esc", 1.0); page("n, after Settings closed by Escape")
press("side-find-input-box"); press("side-find-input"); ask("type tide"); time.sleep(0.8); key("- enter", 1.0); page("p, found in the sidebar's search, with Return")
press(f"tab-{tabs['harbour']}", "cmd"); row("tide"); page("q, after several rows were picked and one opened")
code(); press("composer-input"); key("cmd k", 0.8); ask("type tide"); time.sleep(0.8); key("- enter", 1.0); page("r, from the message box to the page by the palette")
key("cmd t", 1.0); ask("type http://tide.test/new"); heard.clear(); key("- enter"); until(10, lambda: "drawn-tide" in heard); time.sleep(0.8); page("s, from a new tab's own field")
key("cmd l", 0.5); key("- esc", 0.3); key("- esc", 0.5); page("t, after the address was left by Escape")
press(f"tab-{tabs['tide']}", how="rclick"); time.sleep(0.4); key("- esc", 0.8); page("u, after a row's own menu")
was = tabs["harbour"]; slept = call("browser.freeze", {"tab": was})["tab"]
say(bool(until(3, lambda: at(f"tab-{slept['id']}"))) and slept.get("frozen") and (slept["id"] == was or not at(f"tab-{was}")), f"a page put to sleep keeps its one row: tab {was}, asleep {slept['id']}")
heard.clear(); row("harbour"); until(10, lambda: "drawn-harbour" in heard); time.sleep(0.6); page("u1, a page that slept, opened by its row"); row("tide")
row("harbour"); press(f"tab-{tabs['harbour']}", how="rclick"); time.sleep(0.4); press("pin"); time.sleep(1); page("u2, after something done from a row's menu"); row("tide")
ask("away"); time.sleep(0.5); ask("back"); time.sleep(0.5); page("v, after the person was in another app")
row("tide"); ask("away"); time.sleep(0.5); ask("back"); time.sleep(0.5); page("w, the same, opened by its row")
key("- tab", 0.4); key("shift tab", 0.4); page("x, after Tab out of the page and back into it")
part("the page picked")
# The window's own chords, with a page that has the keys: the window takes each, and neither the page nor Chromium's menu does.
def chord(what, keys, did, undo):
    row("tide"); before = len(call("browser.tabs")["tabs"]); heard.clear(); key(keys, 0.3)
    ok = until(3, did); time.sleep(0.4); now = len(call("browser.tabs")["tabs"])
    say(bool(ok) and (now == before or keys == "cmd t") and not [h for h in heard if h.startswith("key")], f"{what}, on a page: {'done' if ok else 'not done'}, {now - before} more tabs, the page heard {[h for h in heard if h.startswith('key')]}")
    if not ok: shot("chord-" + keys.replace(" ", "-"))
    undo()
chord("Command K", "cmd k", lambda: "ours" in who(), lambda: key("- esc", 0.6))
chord("Command L", "cmd l", lambda: "Search or enter address" in who(), lambda: key("- esc", 0.6))
chord("Command B", "cmd b", lambda: not at("side-settings"), lambda: key("cmd b", 0.8))
chord("Control 2", "ctrl 2", lambda: at("composer-input"), browser)
chord("Control 1, from Code", "ctrl 1", lambda: not at("composer-input"), browser)
chord("Command comma", "cmd ,", lambda: "Embedded" in who() and not at(f"tab-{tabs['tide']}"), lambda: key("cmd ,", 1.0))
page("o, after Settings opened and closed by its keys")
row("tide"); key("cmd ,", 1.0); key("- esc", 1.0); page("o2, after Settings opened by its keys and closed by Escape")
chord("Command T", "cmd t", lambda: "Search or enter address" in who(), lambda: key("- esc", 0.5))
more = call("browser.open", {"url": "http://harbour.test/close", "newTab": True})["tab"]["id"]; until(10, lambda: at(f"tab-{more}")); press(f"tab-{more}"); time.sleep(0.5); key("cmd w", 0.5)
say(bool(until(3, lambda: not any(t["id"] == more for t in call("browser.tabs")["tabs"]))) and any(t["id"] == tabs["tide"] for t in call("browser.tabs")["tabs"]), "Command W, on a page: closes that page and no other")
part("the window's chords")
done()
