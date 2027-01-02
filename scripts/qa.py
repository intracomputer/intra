"""./dev qa: this checkout's real app, off screen, used like a person from the command line.
Each chat drives its own copy of it, with its own data: no other chat restarts it or ends it.

  up [--new] [--ships]       start it (once: a second call answers at once); applies what you edited,
                             which no other command does
                             (--new: as on a Mac that never had Intra, with no agent installed but
                             Claude, signed out, and made-up profiles of other browsers to bring over;
                             --ships: with the window an update takes. Without it the window is made
                             quick and draws slower: never tell a speed from it)
  see [--in PART]            what is on screen now, as text, and a picture
                             (PART: a key, or sidebar, header, page, right panel,
                             over the page)
  click WHAT [--right] [--mods cmd+shift] [--twice]
  hover WHAT                 (what the pointer turns into is in the answer, and it is in the pictures)
  type TEXT [--into WHAT]    a line break in TEXT presses nothing: use `key enter`
  paste PICTURE              a picture file, as one copied in another app and pasted with cmd+v
  key CHORD...               enter, esc, tab, up, cmd+k, cmd+shift+n ...
  drag WHAT TO [--rest]      TO is another WHAT, or +DX,+DY (--rest: stays there for a moment before
                             it lets go, as a hand does to put a row in another)
                             WHAT may be a link's address or a file's path, as from another app: --rest
                             lets it go there
  scroll WHAT DY [--mods cmd]   DY in lines: negative goes down the page
  swipe WHAT DX [--rest MS]  two fingers across the trackpad, DX points: negative is to the left; --rest: still there so long, then lifted
  pinch WHAT SCALE           two fingers on the trackpad: 2 makes it twice as large, 0.5 half
  resize W H                 the window's size (1440 900 at the start)
  window                     Intra's other window (`menu New Window` makes one)
  link URL                   a link pressed in another app, as when Intra is the Mac's browser
  menu WORDS                 an item of the open menu, or of the menu bar
  panel [cancel | choose PATH]   the open or save panel the app or a page asked for, which is never shown
  wait TEXT [--gone] [--secs N]   until something with TEXT is on screen (or gone)
  chat NAME                  what Claude answers from now on: a recording's name (plugins/agents/
                             test/recordings), `hangs` (never ends: for Stop) or `asks` (asks first)
  log                        errors since the last call
  down                       stop it and delete its data

WHAT is a visible label (`"New thread"`), a key, or a point (`700,450`). `"Open#2"` is the second
of several. Every action waits until the screen is still, then prints what changed. The app ends by
itself after 15 minutes with no command. Its home, hub, browser profile and data are throwaway;
Claude is a stand-in that replays recorded chats. Files: scripts/qa.py (these commands),
scripts/qa_app.py (starting, updating and stopping the app), ui/host/try/drive.m (the driver) and
ui/app/see.blood (what `see` tells).
"""
import json
import os
import re
import sys
import time

import qa_app

PARTS = ("sidebar", "header", "page", "right panel", "over the page")
KEYS = {"enter": 36, "return": 36, "esc": 53, "escape": 53, "tab": 48, "space": 49, "delete": 51, "backspace": 51,
        "left": 123, "right": 124, "down": 125, "up": 126, "home": 115, "end": 119, "pageup": 116, "pagedown": 121}
CHARS = {"return": "enter", "escape": "esc", "delete": "\x7f", "backspace": "\x7f", "left": "\uf702", "right": "\uf703",
         "down": "\uf701", "up": "\uf700", "home": "\uf729", "end": "\uf72b", "pageup": "\uf72c", "pagedown": "\uf72d"}
# The signs whose key the driver does not know: without its code it would press A.
SIGNS = {"]": 30, "[": 33, "=": 24, "'": 39, "\\": 42, ",": 43, ";": 41, "`": 50}
# An action's answer: the screen held still for QUIET ms after a change, or nothing changed for
# NONE ms; past MOST ms it is still moving (a reply being written), and the answer says so.
QUIET, NONE, MOST = 50, 120, 900


class Miss(Exception):
    pass


def short(text, most=110):
    text = " ".join(text.split())
    return text if len(text) <= most else text[: most - 1] + "…"


def line(e):
    out = f'{e["role"]} "{short(e["name"])}"' if e["name"] else f'{e["role"]} (no label)'
    if e.get("text"):
        out += f' = "{short(e["text"])}"'
    if e.get("state"):
        out += " [" + ", ".join(e["state"]) + "]"
    # Text is found by what it says; a control also by its key.
    if e.get("key") and e["role"] != "text" and len(e["key"]) < 70:
        out += f'  {e["key"]}'
    return out


def lines_of(seen):
    """(part, element, line) of all a person can read and use, without a caption that repeats the
    control before it. What lies under a menu or a sheet the app does not tell."""
    out = [(None, None, x) for x in [f'menu item "{m}"' for m in seen["menu"]] + [f'window "{w}"' for w in seen["windows"]]]
    said = None
    for e in seen["screen"]["els"]:
        if not (e["role"] == "text" and e["name"] == said):
            out.append((e["part"], e, line(e)))
        said = e["name"]
    return out


def look(app):
    return json.loads(app.ask("see"))


def near(seen, want):
    import difflib
    low = want.lower()
    names = list(dict.fromkeys(n for e in seen["screen"]["els"] for n in (e["name"], e.get("key") or "") if n and len(n) < 80))
    inside = [n for n in names if any(w in n.lower() for w in low.split() if len(w) > 2)]
    return list(dict.fromkeys(inside + difflib.get_close_matches(want, names, 6, 0.4)))[:8]


def find(seen, want):
    """The point and the element WHAT names: by exact label or key, then without case, then as a part."""
    at = re.fullmatch(r"(-?\d+),(-?\d+)", want)
    if at:
        return int(at[1]), int(at[2]), None
    nth = re.fullmatch(r"(.+)#(\d+)", want)
    name, nth = (nth[1], int(nth[2])) if nth else (want, 0)
    els = [e for e in seen["screen"]["els"]]
    low = name.lower()
    tries = (lambda e: e["name"] == name or e.get("key") == name,
             lambda e: e["name"].lower() == low,
             lambda e: low in e["name"].lower() or low in (e.get("text") or "").lower())
    for hit in tries:
        hits = [e for e in els if hit(e)]
        if not hits:
            continue
        # A person who reads a word that is both a control and a caption means the control.
        controls = [e for e in hits if e["role"] not in ("text", "group", "image", "icon")]
        hits = controls or hits
        if nth:
            if nth > len(hits):
                raise Miss(f'only {len(hits)} "{name}" on screen')
            hits = [hits[nth - 1]]
        if len(hits) > 1 and not all(inside(h["at"], hits[0]["at"]) for h in hits):
            raise Miss(f'"{name}" is {len(hits)} things; say which, "{name}#1" to "{name}#{len(hits)}", or by key:\n'
                       + "\n".join(f"  #{i + 1} {line(h)}  at {spot(h)[0]},{spot(h)[1]}" + f' in the {h["part"]}' for i, h in enumerate(hits[:12])))
        e = hits[-1]
        return (*spot(e), e)
    close = near(seen, name)
    raise Miss(f'nothing on screen is "{name}"' + (": closest are " + ", ".join(f'"{n}"' for n in close) if close else ""))


def inside(a, b):
    return a[0] >= b[0] - 1 and a[1] >= b[1] - 1 and a[0] + a[2] <= b[0] + b[2] + 1 and a[1] + a[3] <= b[1] + b[3] + 1


def spot(e):
    x, y, w, h = e["at"]
    return round(x + w / 2), round(y + h / 2)


def changed(before, after, still):
    """What appeared, went or changed between two looks, a line each."""
    out = []
    old, new = lines_of(before), lines_of(after)
    # A sheet or a menu opening hides what it covers and closing gives it back: one line says that.
    was, now = (any(p == "over the page" for p, *_ in rows) for rows in (old, new))
    if was != now:
        full, less = (old, new) if now else (new, old)
        there = {(e["key"], e["name"]) for _, e, _ in less if e}
        kept = [r for r in full if not r[1] or r[0] == "over the page" or (r[1]["key"], r[1]["name"]) in there]
        if len(kept) < len(full):
            out.append(f"{len(full) - len(kept)} things behind what opened are out of reach" if now else f"{len(full) - len(kept)} things behind it are back")
        old, new = (kept, new) if now else (old, kept)
    if [l for *_, l in old] != [l for *_, l in new]:
        from collections import Counter
        had, has = Counter(l for *_, l in old), Counter(l for *_, l in new)
        gone, came = had - has, has - had
        keyed = {e["key"]: l for _, e, l in old if e and e.get("key") and gone[l]}
        for _, e, l in new:
            if came[l] <= 0:
                continue
            came[l] -= 1
            was = keyed.pop(e["key"], None) if e and e.get("key") else None
            if was:
                gone[was] -= 1
                out.append(f"~ {l}   (was {was.split('  ' + e['key'])[0]})")
            else:
                out.append("+ " + l)
        for *_, l in old:
            if gone[l] > 0:
                gone[l] -= 1
                out.append("- " + l)
    if not out:
        # Same words in other places: a scroll, a drag, a panel's width.
        moved = [(p, q) for p, q in zip(before["screen"]["els"], after["screen"]["els"]) if p["at"] != q["at"]]
        out = [f"moved: {len(moved)} things, such as {line(moved[0][1])} from {spot(moved[0][0])} to {spot(moved[0][1])}"] if moved else []
    a, b = before["screen"]["focus"], after["screen"]["focus"]
    if a != b:
        out.append(f"focus: {b or 'nothing'}")
    if before["pointer"] != after["pointer"]:
        out.append(f"pointer: {after['pointer']} (was {before['pointer']})")
    out = out or ["nothing changed"]
    if len(out) > 60:
        out = out[:60] + [f"… {len(out) - 60} more (./dev qa see)"]
    if not still:
        out.append("still changing (./dev qa wait TEXT, or see)")
    return out


def rest(app, before, most=MOST):
    word, _, after = app.ask(f"rest {QUIET} {NONE} {most}", most / 1000 + 5).partition(" ")
    return changed(before, json.loads(after), word == "still")


def flag(args, name, value=True):
    """Takes `name` (and its value) out of args."""
    if name not in args:
        return None
    i = args.index(name)
    args.pop(i)
    if not value:
        return True
    if i >= len(args):
        raise Miss(f"{name} needs a value")
    return args.pop(i)


def chord(text):
    *mods, last = re.split(r"[+-](?=.)", text.lower()) if len(text) > 1 else [text]
    names = {"cmd": "cmd", "command": "cmd", "shift": "shift", "alt": "alt", "opt": "alt", "option": "alt", "ctrl": "ctrl", "control": "ctrl"}
    bad = [m for m in mods if m not in names]
    if bad or (len(last) > 1 and last not in KEYS):
        raise Miss(f"no key {text!r}: a character or one of {', '.join(KEYS)}, after cmd+ shift+ alt+ ctrl+")
    # On a named key or a sign the code says which it is; a letter or a digit finds its own.
    at = KEYS.get(last, SIGNS.get(last))
    code = "" if at is None else f" {at}"
    return f"key {'+'.join(names[m] for m in mods) or '-'} {CHARS.get(last, last)}{code}"


def do_see(app, args):
    part = flag(args, "--in")
    seen = look(app)
    rows, last = lines_of(seen), ""
    if part and part not in PARTS:
        x, y, e = find(seen, part)
        rows = [r for r in rows if r[1] is None or (e and inside(r[1]["at"], e["at"]))]
    elif part:
        rows = [r for r in rows if r[0] in (part, None) and (r[0] or r[1] is None)]
    for where, _, l in rows:
        where = where or "window"
        if where != last:
            print(f"{where}:")
            last = where
        print("  " + l)
    print(f"focus: {seen['screen'].get('focus') or 'nothing'}")
    print(f"pointer: {seen['pointer']}")
    print("picture: " + app.picture())


def press(app, x, y, mods=None, twice=False):
    """The pointer goes there, then down and up in frames of their own, as a hand's do."""
    app.ask(f"move {x} {y}")
    for _ in range(2 if twice else 1):
        for half in ("down", "up"):
            app.ask(f"{half} {x} {y}" + (f" {mods}" if mods else ""))


def act_with_no_window(app, args):
    """The menu bar with every window closed, and what is on screen once one is there."""
    print("no window is open:", app.ask("menu " + " ".join(args)))
    till = time.monotonic() + 10
    while time.monotonic() < till:
        try:
            print("\n".join(text for _, _, text in lines_of(look(app))))
            return
        except qa_app.Refused:
            time.sleep(0.2)
    print("still no window")


def act(app, args, verb):
    try:
        before = look(app)
    except qa_app.Refused:
        if verb != "menu":
            raise
        return act_with_no_window(app, args)
    most = MOST
    if verb in ("click", "hover"):
        right, twice = flag(args, "--right", False), flag(args, "--twice", False)
        mods = flag(args, "--mods")
        want = " ".join(args)
        x, y, e = find(before, want)
        if e and "disabled" in e.get("state", ()):
            print(f"note: {line(e)} is disabled")
        # An element the driver can find by its own key is looked up again as the press lands,
        # so one that moves while it opens (a split's ×) is pressed where it is then.
        key = ""
        if e and e.get("key") and not any(c.isspace() for c in e["key"]):
            if sum(1 for one in before["screen"]["els"] if one.get("key") == e["key"]) == 1:
                key = e["key"]
        if not key and e is not None:
            x, y, e = find(look(app), want)
        if verb == "hover":
            app.ask(f"move {key}" if key else f"move {x} {y}")
        elif right:
            app.ask(f"rclick {key}" if key and not mods else f"rclick {x} {y}")
        elif key:
            app.ask(f"move {key}")
            for _ in range(2 if twice else 1):
                app.ask(f"click {key}" + (f" {mods}" if mods else ""))
        else:
            press(app, x, y, mods, twice)
    elif verb == "type":
        into = flag(args, "--into")
        if into:
            x, y, _ = find(before, into)
            press(app, x, y)
        text = " ".join(args)
        # Every character on its own, as typed; a long text at once, as pasted.
        app.ask(("type " if len(text) < 200 and "\n" not in text else "paste ") + text.replace("\n", "\\n"))
    elif verb == "paste":
        app.ask(f"pb-picture {os.path.realpath(' '.join(args))}")
        app.ask(chord("cmd+v"))
    elif verb == "key":
        for k in args:
            app.ask(chord(k))
    elif verb == "drag":
        rests = flag(args, "--rest", False)
        if len(args) != 2:
            raise Miss('usage: ./dev qa drag WHAT TO (quote a label with spaces; TO is another WHAT or +DX,+DY)')
        if args[0].startswith("http") or os.path.isfile(args[0]):  # from another app, held there for a moment and let go
            tx, ty = find(before, args[1])[:2]
            for _ in range(6):
                said = app.ask(f"carry {tx} {ty} {args[0]}")
                time.sleep(0.1)
            print(said, app.ask("let-go") if rests else "held: drag it again with --rest to let it go")
            return
        x, y, _ = find(before, args[0])
        by = re.fullmatch(r"\+?(-?\d+),\+?(-?\d+)", args[1]) if args[1][0] in "+-" else None
        tx, ty = (x + int(by[1]), y + int(by[2])) if by else find(before, args[1])[:2]
        app.ask(f"hand {x} {y} {tx} {ty} 30 900" if rests else f"drag {x} {y} {tx} {ty} 12 12")
    elif verb == "scroll":
        mods = flag(args, "--mods")
        x, y, _ = find(before, " ".join(args[:-1]))
        app.ask(f"wheel {x} {y} {float(args[-1]):g}" + (f" {mods}" if mods else ""))
    elif verb == "swipe":
        still = flag(args, "--rest")
        x, y, _ = find(before, " ".join(args[:-1]))
        app.ask(f"swipe {x} {y} {float(args[-1]):g}" + (f" {int(still)}" if still else ""))
    elif verb == "pinch":
        x, y, _ = find(before, " ".join(args[:-1]))
        for part in ("begin", *["on"] * 10, "end"):
            app.ask(f"pinch {x} {y} {float(args[-1]) ** (1 / 12):.6f} 1 0 {part}")
            time.sleep(0.008)
    elif verb == "resize":
        app.ask(f"resize {int(args[0])} {int(args[1])}")
    elif verb == "window":
        app.ask("other-window")
    elif verb == "link":
        app.ask(f"link {args[0]}")
    elif verb == "menu":
        app.ask("menu " + " ".join(args))
    elif verb == "panel":
        print("panel:", app.panel(" ".join(args)))
    print("\n".join(rest(app, before, most)))


def do_wait(app, args):
    gone, secs = flag(args, "--gone", False), float(flag(args, "--secs") or 15)
    want = " ".join(args).lower()
    until = time.time() + secs
    while True:
        seen = look(app)
        hits = [l for *_, l in lines_of(seen) if want in l.lower()]
        if bool(hits) != bool(gone):
            print("gone" if gone else "\n".join(hits[:5]))
            return
        if time.time() > until:
            raise Miss(f'"{want}" is still there after {secs:g}s' if gone else f'no "{want}" after {secs:g}s: closest are {near(seen, want)}')
        time.sleep(0.03)


ACTS = ("click", "hover", "type", "paste", "key", "window", "drag", "scroll", "swipe", "pinch", "resize", "link", "menu", "panel")


def main(argv):
    verb, args = (argv[0] if argv else "help"), list(argv[1:])
    if verb in ("help", "-h", "--help") or verb not in (*ACTS, "up", "see", "wait", "chat", "log", "down"):
        print(__doc__.strip(), file=sys.stdout if verb in ("help", "-h", "--help") else sys.stderr)
        return 0 if verb in ("help", "-h", "--help") else 2
    app = qa_app.App()
    if verb == "down":
        print(app.down())
        return 0
    # It reads and starts nothing (INT-70).
    if verb == "log" and not app.running():
        print("no app is up: ./dev qa up starts one" + (f" (the last one ended: {why})" if (why := app.ended()) else ""))
        return 0
    # Two at once in one chat made its folder twice (INT-53): the second waits, then finds the app up.
    with app.starting():
        if verb == "up":
            app.up("--new" in args, "--ships" in args)
        else:
            app.need()
    rc = 0
    try:
        if verb in ACTS:
            if not args and verb not in ("window", "panel"):
                raise Miss(f"{verb} what? (./dev qa help)")
            act(app, args, verb)
        elif verb == "see":
            do_see(app, args)
        elif verb == "wait":
            do_wait(app, args)
        elif verb == "chat":
            app.chat(" ".join(args))
    except (Miss, qa_app.Refused) as why:
        print(f"qa: {why}")
        rc = 1
    errors = app.errors()
    if errors:
        print("errors:\n" + "\n".join("  " + e for e in errors))
    elif verb == "log":
        print("no new errors")
    return rc


def run(argv):
    try:
        return main(argv)
    except qa_app.Refused as why:
        print(f"qa: {why}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 130
