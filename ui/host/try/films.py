#!/usr/bin/env python3
"""films.py <run> <pid>: a walk for chromium.sh (TRY=films.py). A film and a sound where they stand, in the real app: played, paused, moved
along, silenced, left and come back to, and one that can't be played. The driver keeps every player muted and says what the
app asked for (`sound`); the films carry a silent sound besides. It needs ffmpeg."""
import base64, os, subprocess, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, at, call, done, els, middle, part, press, say, shot, until
from filmed import apart, chat, clock, dots, ends_with, expect, film, go, heard, key, named, sees, silent, spot, tap, work
PARTS = ("reply", "two", "sent", "trouble", "sound", "light")  # chromium.sh fails a walk of which one was never played

film("gauge.mp4", "-f", "lavfi", "-i", "testsrc=s=360x640:r=30:d=8")
subprocess.run(["ffmpeg", "-loglevel", "error", "-y", *silent, "-t", "8", "-c:a", "aac", f"{work}/bell.m4a"], check=True)
open(f"{work}/torn.mp4", "w").write("no film")
subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:d=1", "-frames:v", "1", f"{work}/map.png"], check=True)
chat("Film the tide", f"/say The tide, filmed this morning:\n\n![The tide]({work}/tide.mp4)\n\nHigh water at six.")
chat("Two films", f"/say The tide:\n\n![The tide]({work}/tide.mp4)\n\nThe gauge beside it:\n\n![The gauge]({work}/gauge.mp4)\n\nBoth.")
chat("A torn film", f"/say It broke:\n\n![Torn]({work}/torn.mp4)\n\nThat is all.")
chat("A map and a bell", f"/say The map:\n\n![Map]({work}/map.png)\n\nAnd [the bell]({work}/bell.m4a).")
sent = lambda name, kind: {"name": name, "type": kind, "data": base64.b64encode(open(f"{work}/{name}", "rb").read()).decode()}
chat("Look at my film", "/say I see it.", attachments=[sent("tide.mp4", "video/mp4")])

call("theme.set", {"theme": None, "mode": "dark"}); key("ctrl 2")

# ---- a film in a reply ----
go("Film the tide"); expect(8, lambda: clock() == (0, 12), "a film in a reply stands at its start and says how long it is")
heard("0 playing, 0 with sound, 0 heard", "nothing plays before the press")
rest = dots("reply-rest", spot_at := until(8, lambda: ends_with("-video"))); say(len(set(rest)) > 8, f"its first frame is painted: {len(set(rest))} colours")
x, y = spot("-video", 0.2); ask(f"move {x} {y}"); time.sleep(0.4); say(ask("pointer")[3:].startswith("hand"), f"the pointer on it: {ask('pointer')[3:]}"); dots("reply-over", spot_at)
press("Play The tide"); expect(4, lambda: named("Pause The tide"), "Play turns to Pause")
heard("1 playing, 1 with sound, 0 heard", "it plays with its sound, and the driver keeps it silent")
expect(4, lambda: clock()[0] >= 1, "its time goes on"); ask("move 150 700"); a = dots("reply-plays", spot_at); time.sleep(0.4); b = dots("reply-plays-on", spot_at); say(apart(a, b) > 200, f"its picture moves: {apart(a, b)} dots are others")
tap("-seek", 0.02); press("Mute The tide"); heard("1 playing, 0 with sound, 0 heard", "Mute"); dots("reply-muted", spot_at)
tap("-seek", 0.02); press("Unmute The tide"); heard("1 playing, 1 with sound, 0 heard", "Unmute")
tap("-seek", 0.1); tap("-video"); expect(4, lambda: named("Play The tide"), "a press on the picture pauses it"); heard("0 playing, 0 with sound, 0 heard", "paused")
was = clock(); a = dots("reply-paused", spot_at); time.sleep(0.8); say(clock() == was and apart(a, dots("reply-paused-on", spot_at)) < 40, f"paused, it stands at {was}")
tap("-seek", 0.5); expect(3, lambda: 5 <= clock()[0] <= 6, f"a press in the middle of its line: {clock()}"); time.sleep(0.4); say(apart(a, dots("reply-sought", spot_at)) > 200, "and its picture is another")
(x, y), (far, _) = spot("-seek", 0.5), spot("-seek", 0.95); ask(f"down {x} {y}")
for i in range(1, 9): ask(f"move {x + (far - x) * i / 8} {y}"); time.sleep(0.03)
ask(f"up {far} {y}"); expect(3, lambda: clock()[0] >= 11, f"its line is dragged near the end: {clock()}")
press("Play The tide"); expect(6, lambda: named("Play The tide") and clock()[0] == 12, "at its end the button plays again"); dots("reply-ended", spot_at)
press("Play The tide"); expect(4, lambda: named("Pause The tide") and clock()[0] <= 2, f"and it starts over: {clock()}")
time.sleep(1.4); go("Two films"); heard("0 playing, 0 with sound, 0 heard", "another chat is open: it stopped")
go("Film the tide"); expect(4, lambda: named("Play The tide") and clock()[0] >= 1, f"back in its chat it stands where it was: {clock()}"); dots("reply-back", spot_at)
part("reply")

# ---- one at a time ----
go("Two films"); press("Play The tide"); expect(4, lambda: named("Pause The tide"), "the first of two plays")
expect(4, lambda: at("Play The gauge"), "the other is in view")
press("Play The gauge"); heard("1 playing, 1 with sound, 0 heard", "one plays at a time"); say(not named("Mute The gauge"), "one without a sound has no button for it")
shot("two"); part("two")

# ---- sent with a message ----
go("Look at my film"); expect(8, lambda: named("Play tide.mp4"), "a film that was sent has its own button"); shot("sent-rest")
press("Play tide.mp4"); heard("1 playing, 1 with sound, 0 heard", "it plays in place"); expect(4, lambda: clock()[0] >= 1, "and goes on"); shot("sent-plays"); press("Pause tide.mp4")
part("sent")

# ---- one that can't be played ----
go("A torn film"); expect(8, lambda: sees("Video unavailable · Torn"), "one that can't be played says so"); shot("torn")
press("Retry"); time.sleep(0.8); say(sees("Video unavailable · Torn"), "tried again, it still can't")
press("Open in browser"); expect(10, lambda: any("torn.mp4" in t["url"] for t in call("browser.tabs", {})["tabs"]), f"it opens in the browser: {[t['url'].split('/')[-1] for t in call('browser.tabs', {})['tabs']]}"); time.sleep(0.8); shot("torn-in-browser")
key("ctrl 2"); expect(6, lambda: named("Retry"), "back in its chat, it still says so"); os.replace(f"{work}/gauge.mp4", f"{work}/torn.mp4")
press("Retry"); expect(6, lambda: named("Play Torn") and clock() == (0, 8), "mended, it is there after Retry"); shot("torn-mended")
part("trouble")

# ---- a sound, and a picture that opens ----
go("A map and a bell"); place = until(8, lambda: at("Preview Map")); ask("move 150 700"); time.sleep(0.3); rest = dots("map-rest", place)
x, y = middle("Preview Map"); ask(f"move {x - 1} {y}"); ask(f"move {x} {y}"); time.sleep(0.4); over = dots("map-over", place); hand = ask("pointer")[3:]
ask(f"down {x} {y}"); time.sleep(0.4); down = dots("map-down", place); ask("move 150 700"); ask("up 150 700"); time.sleep(0.3)
say(hand.startswith("zoom in") and apart(rest, over) == 0 and apart(over, down) > 20, f"a picture that opens: {hand.split(' (')[0]} over it, its own colours, and {apart(over, down)} dots answer the press")
press("the bell"); expect(8, lambda: named("Play bell.m4a") and clock() == (0, 8), "a sound opens, and waits for the press"); heard("0 playing, 0 with sound, 0 heard", "it is silent until then"); shot("sound-rest")
press("Play bell.m4a"); heard("1 playing, 1 with sound, 0 heard", "pressed, it is heard"); expect(4, lambda: clock()[0] >= 2, "its time goes on, though it has no picture"); shot("sound-plays"); key("- esc", 0.8)
heard("0 playing, 0 with sound, 0 heard", "closed, it stops"); part("sound")

call("theme.set", {"theme": None, "mode": "light"}); time.sleep(0.8)
for turn in range(6):
    go("Two films", 0.5); go("Film the tide", 0.5)
    if not until(3, lambda: clock()[1] == 12 and named("Mute The tide")): break
say(clock()[1] == 12 and named("Mute The tide"), f"come back to {turn + 1} times, it knows how long it is and that it has a sound: {clock()}"); shot("light-rest"); press("Play The tide"); time.sleep(1); shot("light-plays"); press("Open The tide"); time.sleep(1); shot("light-large"); key("- esc", 0.8)
go("A torn film"); shot("light-mended")
go("Look at my film"); press("Play tide.mp4"); heard("1 playing, 1 with sound, 0 heard", "a film that was sent plays in light too"); time.sleep(0.6); shot("light-sent"); press("Pause tide.mp4")
go("A map and a bell"); press("the bell"); expect(8, lambda: named("Play bell.m4a"), "the sound opens in light"); shot("light-sound"); press("Play bell.m4a"); expect(6, lambda: clock()[0] >= 2, "and plays"); key("- esc", 0.8); was = 2
press("the bell"); expect(8, lambda: named("Play bell.m4a") and clock()[0] >= was, f"left and come back to, the sound stands where it was, and waits: {clock()}"); heard("0 playing, 0 with sound, 0 heard", "silent until pressed again"); key("- esc", 0.8); part("light")
done()
