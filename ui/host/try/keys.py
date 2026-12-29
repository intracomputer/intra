#!/usr/bin/env python3
"""keys.py <run> <pid>: a walk for chromium.sh (TRY=keys.py). Whoever the person last used gets every plain key: Space, and "k" beside it,
typed as a keyboard sends them (the owner's Space reached neither the message box nor a video, 2026-12-24). The pages and what a
walk does with a key are keyboard.py's. The ways back to a page are picked.py's, videos and the private window players.py's."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, call, done, els, gone, part, press, say, shot, until
from keyboard import browser, chat, code, field, heard, key, opens, page, pressed, row, tabs, who, wipe
PARTS = ("our own fields", "the page", "started again")  # chromium.sh fails a walk of which one was never played

if "WALK_AGAIN" in os.environ:  # the second start on the same data: a page opened before the app was restarted
    old = until(20, lambda: [t for t in call("browser.tabs")["tabs"] if "tide.test" in t["url"]])
    if not old: sys.exit(f"the page opened before the restart is gone: {call('browser.tabs')}")
    tabs["tide"] = old[0]["id"]
    if not until(20, lambda: at(f"tab-{tabs['tide']}")): browser()
    time.sleep(2); say("Render" in who(), f"the page that was open is in front again and has the keys: {who()}"); page("r1, opened before the restart, not touched since")
    row("tide"); page("r2, the same by its row"); pressed(); page("r3, the same after a press")
    code(); press("Read the gauge"); press("composer-input"); browser(); page("r4, the same, back from the message box")
    part("started again")
    done()

# Before any other Escape: Chromium's window has one of its own, and took the first after a start.
def menu_up(): return any(e["role"] == "menu item" for e in els())
first = until(20, lambda: next((e["key"] for e in els() if e["key"].startswith("tab-") and e["role"] == "button"), None))
press(first, how="rclick"); opened = until(3, menu_up); key("- esc")
say(opened and until(3, lambda: not menu_up()), "a0, the first menu after a start: one Escape closes it")
opens("tide", "harbour")

# a) our own fields
chat()
press("composer-input"); field("a1, the message box", "composer-input", wipe)
key("cmd t", 0.8); press("new-tab-kind-ask"); time.sleep(0.4); field("a1b, Ask in the New tab box", "ask-input", wipe); key("- esc", 0.6); field("a1c, the message box, that one shut", "composer-input", wipe)
press("side-find-input-box"); field("a2, the search of the sidebar", "side-find-input", wipe); key("- esc", 0.4)
browser(); key("cmd l", 0.6)
where = next((e["key"] for e in els() if e["role"].lower().replace(" ", "") in ("textfield", "combobox") and "side-find" not in e["key"]), "address-input")
field("a3, the address", where, wipe); key("- esc", 0.4)
part("our own fields")
# b) to f) the page
pressed(); page("b, after a press on the page")
row("tide"); page("c, opened by its row, with no press on it")
row("harbour"); row("tide"); page("c2, by its row a second time")
code(); press("composer-input"); ask("type sail"); time.sleep(0.3); browser(); page("d, back from the message box")
pressed(); page("d2, and after a press")
code(); press("composer-input"); wipe(); browser()
key("cmd l", 0.5); ask("type http://tide.test/again"); heard.clear(); key("- enter"); until(10, lambda: "drawn-tide" in heard); time.sleep(0.6); page("e, after an address and Return")
pressed(); press("More"); time.sleep(0.4); key("- esc", 0.6); page("f1, after a menu closed by Escape")
pressed(); press("More"); time.sleep(0.4); pressed(); page("f2, after a menu closed by a press on the page")
press("More"); press("Picture-in-Picture"); time.sleep(1.5); shot("toast")
say(any("no video to float" in e["name"] + e["text"] for e in els()), "the toast is up"); page("f3, with a toast up, after a menu's item")
pressed(); page("f4, with a toast up, after a press")
press("Reload"); time.sleep(1.5); page("g, after a button of the header")
key("cmd f", 0.5); ask("type tide"); key("- esc", 0.5); page("h, after the find bar")
key("cmd b", 0.8); page("i, with the sidebar closed"); key("cmd b", 0.8)
part("the page")
time.sleep(3)  # the browser saves what is open a little after it changed
try: key("cmd q")
except OSError: pass  # it is gone before it answers
say(bool(until(20, gone)), "Command Q ends the app")
done()
