#!/usr/bin/env python3
"""words.py <run> <pid>: a walk for chromium.sh (TRY=words.py). Words picked in a chat or in the Shell hold the keys, and leaving them by the
keyboard alone gives the page its own; and é, ã and ç are written with their dead keys in every field."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, at, done, els, part, press, say, shot, until
from keyboard import browser, chat, code, heard, key, opens, page, row, text, who, wipe
PARTS = ("words picked elsewhere", "accents")  # chromium.sh fails a walk of which one was never played

opens("tide"); work = chat()
# Words picked in a chat or in the Shell hold the keys while they have the focus: leaving them by the keyboard alone gives the page its own.
def held_in(what):
    code(); press("composer-input"); time.sleep(0.2); what(); time.sleep(0.3)
    if "ours" not in who(): say(False, f"what is picked has the keys: {who()}")
def reply():
    e = next((e for e in reversed(els()) if "low water at six" in (e["text"] or "") + (e["name"] or "") and e["at"][2] > 0), None)
    if not e: sys.exit(f"the reply is not on screen: {[x['text'] or x['name'] for x in els()]}")
    x, y, w, h = e["at"]; ask(f"drag {x + 2} {y + h / 2} {x + w - 3} {y + h / 2} 8 15")
def shell():
    if not at("rp-tabs-add"): press("rp-toggle"); time.sleep(0.8)
    if not at("shell"): press("rp-tabs-add"); time.sleep(0.4); press("Shell"); time.sleep(2)
    press("grid")
def leaves(name, pick):
    row("tide"); held_in(pick); key("ctrl 1", 0.8); page(f"k1 {name}, then Control 1")
    key("- down", 0.2); say(bool(until(2, lambda: "keydown-ArrowDown" in heard)), f"k1 {name}: an arrow is the page's too")
    ask("pb nothing"); heard.clear(); key("cmd c", 0.4); say("keydown-c" in heard and ask("pb")[3:] == "nothing", f"k1 {name}: Command C is the page's, not the chat's: {heard}")
    # A chat is a tab as a page is: this one stands under the first page.
    row("tide"); held_in(pick); key("ctrl+shift tab", 0.8); page(f"k2 {name}, then Control Shift Tab to the page over it")
    held_in(pick); browser(); key("cmd l", 0.6); ask("type http://tide.test/left"); heard.clear(); key("- enter"); until(10, lambda: "drawn-tide" in heard); time.sleep(0.6); page(f"k3 {name}, then an address and Return")
    held_in(pick); key("cmd t", 1.0); ask("type http://tide.test/left-new"); heard.clear(); key("- enter"); until(10, lambda: "drawn-tide" in heard); time.sleep(0.6); page(f"k4 {name}, then a new tab")
leaves("words picked in a reply", reply); leaves("the Shell", shell); row("tide")
part("words picked elsewhere")
# What a person writes in Portuguese: a dead key and then its letter, which the Mac's input method puts together.
HAND = "é ã ç"
def by_hand(row, got, want=HAND):
    said = ask(f"strokes {HAND}"); ok = said.startswith("ok") and until(3, lambda: want in (got() or ""))
    say(bool(ok), f"{row}: {HAND} is written with its dead keys, {got()!r}, {said}")
    if not ok: shot("accents-" + row.split(",")[0])
code(); press("composer-input"); wipe(); by_hand("the message box", lambda: text("composer-input")); wipe()
browser(); key("cmd l", 0.6); wipe(); by_hand("the address", lambda: text("address-bar")); key("- esc", 0.4); key("- esc", 0.4)
code(); press("Read the gauge"); time.sleep(0.6); shell(); ask("type touch "); ask("strokes é-ã-ç"); key("- enter"); made = f"{work}/é-ã-ç"
say(bool(until(5, lambda: os.path.exists(made))), f"the Shell: a file is made with é, ã and ç in its name: {os.listdir(work)}"); shot("accents-shell")
if not at("Files"): press("rp-tabs-add"); time.sleep(0.4)
press("Files"); time.sleep(1.2); press("gauge.md"); time.sleep(1.2); press("source"); time.sleep(0.8); press("file-editor"); by_hand("the file editor", lambda: text("file-editor")); shot("accents-editor")
part("accents")
done()
