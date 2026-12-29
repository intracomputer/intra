#!/usr/bin/env python3
"""web.py <run> <pid>: a walk for chromium.sh (TRY=web.py). A film of the web in the real app: nobody is asked before the person's press on
Play, by a look, a pointer, an agent or a reply; then it plays as a file does, says nothing of the person and leaves nothing behind; and
one that leads home is refused. Its web is a server of the walk's own (web_film_server.py), put under the app by web.m, so nothing leaves
this Mac. The driver keeps every player muted. It needs ffmpeg."""
import os, sys, time
sys.path[:0] = [os.path.dirname(os.path.abspath(__file__)), os.path.join(os.path.dirname(os.path.abspath(__file__)), "../../blood-ui/mac")]
import app, web_film_server as web
from app import ask, call, done, els, part, press, say, shot, until
from filmed import QUIET, bare, chat, clock, dark, expect, film, go, heard, key, named, opens, plays, sees, shuts, spot, start, tap, tap_last, word, work
PARTS = ("still", "plays", "large", "long", "others", "trouble", "left behind", "light")  # chromium.sh fails a walk of which one was never played

web.film = open(f"{work}/tide.mp4", "rb").read(); os.remove(f"{work}/tide.mp4")
film("long.mp4", "-f", "lavfi", "-i", "nullsrc=s=640x360:r=30:d=240,noise=alls=60:allf=t", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-shortest"); web.long = open(f"{work}/long.mp4", "rb").read(); os.remove(f"{work}/long.mp4")
log = f"{app.run}/web.log"; WEB = "93.184.216.34"
def leads(names): open(f"{app.run}/web.new", "w").write(f"{web.server.server_port}\n{web.at}/known.der\n{names}"); os.replace(f"{app.run}/web.new", f"{app.run}/web")
leads(f"films.test={WEB};clips.test=151.101.1.69;home.test=127.0.0.1;half.test={WEB},192.168.1.1")
def steps(): return open(log).read().splitlines() if os.path.exists(log) else []
def nobody(what): got = steps()[since[0]:]; say(not got and len(web.asked) == since[1], f"{what}: nobody was asked, not even where its host is {got or ''}")
def mark(): since[:] = [len(steps()), len(web.asked)]
since = [0, 0]
said = lambda name, address: f"![{name}](https://{address})"
chat("Film the tide", f"/say The tide, filmed this morning:\n\n{said('The tide', 'films.test/slow.mp4')}\n\nHigh water at six.")
rising = chat("A rising tide", f"/say The tide:\n\n{said('The tide', 'films.test/tide.mp4')}")
chat("Trouble at sea", "/say Four that lead nowhere:\n\n" + "\n\n".join(said(n, a) for n, a in (("Home", "home.test/tide.mp4"), ("Half", "half.test/tide.mp4"), ("Sent home", "films.test/home.mp4"), ("Broken", "films.test/broken.mp4"))))
chat("A long watch", f"/say All night:\n\n{said('The night', 'films.test/long.mp4')}")
chat("Not here", "/say One that plays in the browser alone:\n\n![Plain](http://films.test/tide.mp4)")
dark()

go("Film the tide"); expect(8, lambda: sees("films.test"), "the card says whom it will ask"); x, y = spot("-video"); ask(f"move {x} {y}"); time.sleep(1.5)
say(named("Play The tide") and named("Open The tide in browser") and not named("Seek The tide"), "it has its button, and one for the browser"); shot("card"); nobody("shown, and under the pointer")
go("Not here"); go("Trouble at sea"); go("Film the tide"); nobody("each chat was looked at"); part("still")

press("Play The tide"); shot("waits"); expect(8, lambda: clock()[0] >= 1, "it plays once it comes"); heard(plays(True), "with its sound"); say(clock()[1] == 12, f"it says how long it is: {clock()}"); shot("plays")
say(steps()[:3] == ["lookup films.test", f"goes to {WEB}", "asks for the certificate of films.test"], f"asked by its name, at the address that was checked: {steps()[:3]}")
press("Pause The tide"); heard(QUIET, "paused"); tap("-seek", 0.7); expect(5, lambda: 7 <= clock()[0] <= 9, f"it goes where the line is pressed: {clock()}")
press("Play The tide"); expect(6, lambda: clock()[0] >= 9, "and plays on from there"); part("plays")

def same(what): say(len(web.asked) == had, f"{what} nothing more is asked of the web: {len(web.asked) - had} askings")
for on in (True, False):
    start(on); was, had = clock()[0], len(web.asked); press("Open The tide"); said_ = bare(1.2); say(named("Close preview") and not said_, f"at full size at once, with its picture and its length {said_ or ''}")
    expect(8, lambda: any(e["key"].endswith("-toggle") and e["name"] == "Pause The tide" for e in els()), "it goes on there"); heard(plays(on), f"sound {word(on)}, as it was"); same("there")
    if on: shot("large")
    ask("key - esc"); said_ = bare(1.2); say(not named("Close preview") and not said_, f"closed, it is back in the chat at once {said_ or ''}"); heard(plays(on), "it goes on as it played"); say(clock()[0] > was, f"from that moment: {clock()}, it was {was}"); same("back in the chat")
for _ in range(3): press("Open The tide"); ask("key - esc")
press("Open The tide"); x, y, w, h = until(4, lambda: next((e["at"] for e in els() if e["name"] == "Close preview"), None)); ask("key - esc"); ask(f"press {x + w / 2} {y + h / 2}"); time.sleep(0.5)
say(not named("Close preview"), "opened and closed fast, by Escape and the cross at once"); heard(plays(False), "one film plays"); same("through all of it")
go("Not here"); heard(QUIET, "its chat was left: it stops"); mark(); go("Film the tide"); time.sleep(1); say(named("Play The tide") and sees("films.test"), "back in its chat, its card waits for a press"); nobody("back in its chat")
seen = lambda: any(e["key"].endswith("-md1-toggle") and "movie-" not in e["key"] and 60 < e["at"][1] < 800 for e in els())
go("A rising tide"); expect(5, seen, "a chat at its end, its film in sight"); press("Play The tide"); expect(8, lambda: clock()[0] >= 1, "it plays"); press("Open The tide"); expect(4, lambda: named("Close preview"), "at full size"); call("threads.send", {"threadId": rising, "text": "/say " + "\n\n".join(f"Mark {n}: the water stands at {n} feet." for n in range(1, 60))})
expect(8, lambda: named("Close preview") and not seen(), "a long reply comes meanwhile: its row goes out of sight"); heard(plays(True), "the large one goes on"); was, had = clock()[0], len(web.asked); shuts(); time.sleep(0.6); heard(QUIET, "closed, nothing plays with no film in sight")
ask("wheel 700 400 1900"); expect(5, seen, "scrolled back"); time.sleep(1); heard(QUIET, "it plays nothing by itself"); same("and"); shot("scrolled-back"); press("Play The tide"); expect(8, lambda: clock()[0] >= was, f"pressed, it goes on from where it was closed: {clock()}, it was {was}"); heard(plays(True), "with its sound"); go("Not here"); part("large")

go("A long watch"); press("Play The night"); expect(10, lambda: clock()[0] >= 4, "a long one plays"); press("Pause The night"); time.sleep(1.5); had = web.given[0]
say(web.given[0] < len(web.long) * 0.6, f"it is asked for as it is watched, half a minute ahead: {had >> 20} of {len(web.long) >> 20} MB"); time.sleep(2.5); say(web.given[0] == had, "and paused, for no more of it")
web.gone = True; had = len(web.asked); press("Play The night"); expect(10, lambda: len(web.asked) >= had + 3, "its server is gone for a while"); time.sleep(1.2); say(clock()[1] == 240 and named("Pause The night"), f"it plays what it has: {clock()}")
web.gone = False; tap("-seek", 0.5); expect(10, lambda: sees("Video unavailable") or (clock()[0] >= 122 and named("Pause The night")), "moved on once the server is back"); say(clock()[0] >= 122 and not sees("Video unavailable"), f"it goes on there: {clock()}"); press("Pause The night")
press("Play The night"); press("Open The night"); expect(4, lambda: named("Close preview"), "at full size"); web.gone = True; tap_last("-seek", 0.95)
expect(20, lambda: sees("Video unavailable · The night"), "its server is gone while it is large: it says so there"); heard(QUIET, "and is not heard"); shuts(); time.sleep(0.6); say(sees("Video unavailable · The night"), "closed, it says so in the chat"); heard(QUIET, "nothing plays")
web.gone = False; press("Retry"); expect(10, lambda: clock()[1] == 240, "tried again once the server is back, it is there"); say(clock()[0] > 200, f"where it was: {clock()}"); heard(plays(True), "and goes on"); go("Not here"); heard(QUIET, "its chat left, nothing plays"); part("long")

go("Film the tide"); mark(); call("viewer.open", {"items": [{"id": "agents", "name": "The tide", "src": "https://films.test/tide.mp4", "kind": "video"}], "index": 0}); expect(8, lambda: named("Close preview"), "an agent opens it large")
time.sleep(1.5); heard(QUIET, "it waits there"); nobody("opened by an agent"); shot("large-card"); shot("large-card"); tap_last("-toggle"); heard(plays(True), "the person's press there plays it"); shuts(); time.sleep(0.6); heard(QUIET, "closed, nothing plays"); part("others")

go("Trouble at sea"); expect(8, lambda: named("Play Broken"), "four that lead nowhere")
def find(name):
    """Where the thing with that name is, once it is scrolled into view."""
    for _ in range(40):
        y = next(e["at"][1] for e in els() if e["name"] == name)
        if 90 < y < 760: return
        ask(f"wheel 700 400 {3 if y <= 90 else -3}"); time.sleep(0.15)
for name, why in (("Home", "its name leads to this Mac"), ("Half", "one of its addresses is of this network"), ("Sent home", "it is sent on to a name that leads to this Mac")):
    mark(); find(f"Play {name}"); press(f"Play {name}"); expect(8, lambda: sees(f"Video unavailable · {name}"), f"{why}: it can't be played"); went = [s for s in steps()[since[0]:] if s.startswith("goes")]
    say(set(went) <= {f"goes to {WEB}"} and (name == "Sent home" or not went), f"and nobody there was asked: {went}")
find("Play Broken"); press("Play Broken"); expect(8, lambda: sees("Video unavailable · Broken"), "one that is gone says so"); shot("trouble"); shot("trouble"); heard(QUIET, "nothing plays")
web.mended = True
retries = [e for e in els() if e["name"] == "Retry"]; x, y, w, h = retries[-1]["at"]; ask(f"move {x + w / 2} {y + h / 2}"); ask(f"press {x + w / 2} {y + h / 2}"); expect(8, lambda: named("Pause Broken"), "tried again once it is there, it plays"); heard(plays(True), "with its sound"); press("Pause Broken")
for _ in range(6): ask("wheel 700 400 20"); time.sleep(0.1)
press("Open in browser"); expect(10, lambda: any("home.test/tide.mp4" in t["url"] for t in call("browser.tabs", {})["tabs"]), "and one that can't opens in the browser"); part("trouble")

heads = set().union(*(h for _, _, h in web.asked)); say(heads == {"host", "range", "accept", "accept-encoding", "user-agent", "connection"}, f"what every asking said: {sorted(heads)}")
piece = web.film[200000:200064]; root = os.path.dirname(app.run); found = []
for folder, _, names in os.walk(root):
    for name in names:
        try: found += [name] if piece in open(f"{folder}/{name}", "rb").read() else []
        except OSError: pass
say(len(piece) == 64 and not found, f"nothing of it is on the disk: {found or 'no file has a piece of it'}"); part("left behind")

key("ctrl 2"); call("theme.set", {"theme": None, "mode": "light"}); time.sleep(0.6); go("Film the tide"); time.sleep(0.8); shot("light-card"); press("Play The tide"); expect(8, lambda: clock()[0] >= 1, "in the light it plays"); shot("light-plays"); part("light")
done()
