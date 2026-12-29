#!/usr/bin/env python3
"""web_real.py <run> <pid>: a walk for chromium.sh, by hand: it needs the net, and what it plays is other people's. Videos of real sites in
the real app, with the Mac's own name lookup, addresses and certificates and nothing in between. web.py plays what is refused and who is
asked, against a server of its own. The driver keeps every player muted. It needs ffmpeg."""
import os, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import ask, done, part, press, say, shot, until
from filmed import QUIET, apart, bare, chat, clock, dark, dots, ends_with, expect, go, heard, named, plays, sees, tap, word
PARTS = ("each site", "along", "large", "left")  # chromium.sh fails a walk of which one was never played

SITES = (  # its name, where it is, how many seconds, whether it has a sound, and what is its own about it
    ("Flower", "interactive-examples.mdn.mozilla.net/media/cc0-videos/flower.mp4", 5, True, "1 MB, in parts"),
    ("Rabbit", "raw.githubusercontent.com/mdn/learning-area/main/html/multimedia-and-embedding/video-and-audio-content/rabbit320.mp4", 7, True, "said to be application/octet-stream"),
    ("Sintel", "media.w3.org/2010/05/sintel/trailer.mp4", 52, True, "4 MB"),
    ("Ten", "test-videos.co.uk/vids/bigbuckbunny/mp4/h264/720/Big_Buck_Bunny_720_10s_10MB.mp4", 10, False, "10 MB for 10 s, so two pieces, and no sound in it"),
    ("Bunny", "archive.org/download/BigBuckBunny_124/Content/big_buck_bunny_720p_surround.mp4", 596, True, "62 MB, behind a redirect to another host"),
)
for name, at, *_ in reversed(SITES): chat(f"Watch {name}", f"/say From the web:\n\n![{name}](https://{at})")
dark()
def moves(name): a = dots(f"{name}-1", ends_with("-video")); time.sleep(0.7); b = dots(f"{name}-2", ends_with("-video")); return apart(a, b)

for name, at, secs, loud, what in SITES:
    print(f"---- {name}: {what}"); go(f"Watch {name}"); host = at.split("/")[0]
    expect(8, lambda: sees(host) and named(f"Play {name}") and not named(f"Seek {name}"), f"its card says {host}"); shot(f"{name}-card")
    from_ = time.time(); press(f"Play {name}"); shot(f"{name}-waits")
    if not until(40, lambda: clock()[0] >= 1): say(False, f"it plays: {'it is said to be unavailable' if sees('Video unavailable') else clock()}"); continue
    say(True, f"it plays, {time.time() - from_:.1f} s after the press"); say(abs(clock()[1] - secs) <= 1, f"it says how long it is: {clock()}")
    say(named(f"Mute {name}") == loud, "it has a sound" if loud else "it says nothing of a sound, and has none")
    if loud: heard(plays(True), "which is on")
    say(moves(name) > 100, "its picture moves")
    if name == "Ten": got = until(20, lambda: clock()[0] >= 9 and clock()); say(got, f"it plays to its end, past its first piece: {got or clock()}")
    if named(f"Pause {name}"): press(f"Pause {name}")
part("each site")

go("Watch Bunny"); press("Play Bunny"); expect(30, lambda: clock()[0] >= 1, "the long one, pressed once more"); tap("-seek", 0.5); from_ = time.time()
got = until(40, lambda: 290 <= clock()[0] <= 330 and clock()); say(got, f"it goes where the line is pressed: {got or clock()}"); was = clock()[0]
got = until(40, lambda: clock()[0] >= was + 2 and clock()); say(got, f"and plays on from there, at {got or clock()} {time.time() - from_:.1f} s after the press"); say(moves("along") > 100, "its picture moves"); shot("along")
press("Pause Bunny"); heard(QUIET, "paused"); was = clock()[0]; time.sleep(1.5); say(clock()[0] == was, f"it stands: {clock()}"); press("Play Bunny"); expect(20, lambda: clock()[0] > was, "and plays on"); part("along")

for on in (True, False):
    if named("Mute Bunny") != on: tap("-sound")
    was = clock()[0]; press("Open Bunny"); got = bare(1.5); say(named("Close preview") and not got and clock()[0] > was, f"at full size at once, and it goes on: {clock()} {got or ''}"); heard(plays(on), f"sound {word(on)}, as it was"); shot("large")
    was = clock()[0]; ask("key - esc"); got = bare(1.5); say(not named("Close preview") and not got and clock()[0] > was, f"closed, it goes on in the chat at once: {clock()} {got or ''}"); heard(plays(on), f"sound {word(on)}")
part("large")

go("Watch Flower"); heard(QUIET, "its chat was left: it stops"); go("Watch Bunny"); time.sleep(1); say(named("Play Bunny") and sees("archive.org"), "back in it, its card waits for a press"); heard(QUIET, "nothing plays"); part("left")
done()
