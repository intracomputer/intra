#!/usr/bin/env python3
"""web_film_test.py <web_film_test> <film.mp4>: what a film of the web may ask, and whom. A server on this Mac, with certificates made
for this run, stands for the web; the program under test is led to it from the addresses the test gives to names. Nothing leaves the
Mac, and no keychain is touched. mac_smoke_tests.blood runs it."""
import concurrent.futures, os, subprocess, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import web_film_server as web
binary, web.film = sys.argv[1], open(sys.argv[2], "rb").read()
WEB, DEAD = "93.184.216.34", "8.8.8.8"  # nobody answers at the second (web_film_led.h)

def play(address, names, *more): return subprocess.run([binary, str(web.server.server_port), f"{web.at}/known.der", address, names, *more], capture_output=True, text=True, timeout=30).stdout.splitlines()
FILMS = f"films.test={WEB};clips.test=151.101.1.69"
goes = lambda to: f"https://films.test/goes?to={to}"
rows = []  # what, the address, the names, how it ends, where it may go
def row(what, address, ends, to=(), names=FILMS): rows.append((what, address, names, ends, list(to)))

PLAYS = "plays 0.5 s, 64 by 32"
row("a film whose line breaks off twice", "https://films.test/drops", PLAYS, [WEB])
row("a film plays", "https://films.test/tide.mp4", PLAYS, [WEB])
row("a server that knows no parts", "https://films.test/whole", PLAYS, [WEB])
row("an answer whose header comes in two pieces", "https://films.test/halves", PLAYS, [WEB])
row("a name of which the first address does not answer", "https://films.test/tide.mp4", PLAYS, [DEAD, WEB], f"films.test={DEAD},{WEB}")
row("a name of which none answers", "https://films.test/tide.mp4", "refused", [DEAD], f"films.test={DEAD}")
row("a redirect to another place of the web", goes("https://clips.test/tide.mp4"), PLAYS, [WEB, "151.101.1.69"])
row("a redirect to a path", goes("/tide.mp4"), PLAYS, [WEB])
for address in ("http://films.test/tide.mp4", "ftp://films.test/tide.mp4", "file:///etc/hosts", "data:video/mp4;base64,AAAA", "intra-film://film/", "films.test/tide.mp4", "https://me:secret@films.test/tide.mp4", "https://me@films.test/tide.mp4",
                "https://films.test%00.evil.test/tide.mp4", "https://films.test%0d%0aCookie:%20a.evil.test/tide.mp4", "https://films.test%3a8443/tide.mp4", "https://films%2ftest/tide.mp4", "https://films_.test/tide.mp4", "https://[fe80::1%25en0]/tide.mp4",
                "https://films.test:8443/tide.mp4", "https://localhost/tide.mp4", "https://LOCALHOST./tide.mp4", "https://a.localhost/tide.mp4", "https://studio.local/tide.mp4", "https://studio.local./tide.mp4", ""):
    row(f"written as {address or 'nothing'}", address, "refused as written")
HOME = ["127.0.0.1", "127.8.8.8", "10.0.0.7", "172.16.0.1", "172.31.255.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "224.0.0.251", "255.255.255.255",
        "::1", "::", "fc00::7", "fd12::7", "fe80::1", "ff02::fb", "::ffff:127.0.0.1", "::ffff:10.0.0.7", "::ffff:93.184.216.34", "::127.0.0.1", "64:ff9b::7f00:1", "64:ff9b::a00:7", "2002:7f00:1::", "2001:0:1::", "2001:db8::1"]
for one in HOME: row(f"a name that leads to {one}", "https://films.test/tide.mp4", "refused", names=f"films.test={one}")
for one in ("127.0.0.1", "fe80::1", "::ffff:10.0.0.7"):
    row(f"a name with one address of the web, and {one}", "https://films.test/tide.mp4", "refused", names=f"films.test={WEB},{one}")
    row(f"a redirect to a name that leads to {one}", goes("https://inside.test/tide.mp4"), "refused", [WEB], f"films.test={WEB};inside.test={one}")
for one in ("https://127.0.0.1/tide.mp4", "https://[::1]/tide.mp4", "https://[::ffff:127.0.0.1]/tide.mp4", "https://2130706433/tide.mp4", "https://0x7f.1/tide.mp4"): row(f"an address in numbers, {one}", one, "refused")
for one in ("http://films.test/tide.mp4", "http://clips.test/tide.mp4", "//me:secret@clips.test/tide.mp4", "https://localhost/tide.mp4", "https://studio.local/tide.mp4", "https://127.0.0.1/tide.mp4", "https://[::ffff:127.0.0.1]/tide.mp4", "file:///etc/hosts", "https://clips.test:8443/tide.mp4", "https://films.test%00.evil.test/tide.mp4", "https://films.test%0d%0aCookie:%20a.evil.test/tide.mp4"):
    row(f"a redirect to {one}", goes(one), "refused", [WEB])
row("a redirect that goes round", "https://films.test/round", "refused", [WEB])
row("the certificate of another name", "https://wrong.test/tide.mp4", "refused", [WEB], f"wrong.test={WEB}")
row("a certificate nobody knows", "https://strange.test/tide.mp4", "refused", [WEB], f"strange.test={WEB}")
for path in ("page", "film-as-page", "list", "packed", "huge-head", "another-part", "none-of-it"): row(f"what is no film, or not the part that was asked: {path}", f"https://films.test/{path}", "refused", [WEB])
for path in web.dressed:
    for one in (path, path + ".m3u8"): row(f"a list of other addresses, dressed as a film: {one[1:]}", f"https://films.test{one}", "refused", [WEB])

bad = 0
with concurrent.futures.ThreadPoolExecutor(6) as many:
    for (what, address, names, ends, to), said in zip(rows, many.map(lambda r: play(r[1], r[2]), rows)):
        went = list(dict.fromkeys(line[8:] for line in said if line.startswith("goes to ")))
        ok = bool(said) and said[-1] == ends and went == to and (ends != "refused as written" or len(said) == 1)
        bad += not ok; print("ok  " if ok else "FAIL", what, "" if ok else f": {said}, not {ends} by way of {to}")
def say(ok, what): global bad; bad += not ok; print("ok  " if ok else "FAIL", what)
heads = set().union(*(h for _, _, h in web.asked))
say(heads == {"host", "range", "accept", "accept-encoding", "user-agent", "connection"}, f"what is said of the person, after every cookie it was given: {sorted(heads)}")
say(not web.trapped, "and nobody on this Mac heard of one")
rounds = play("https://films.test/round", FILMS); say(sum(line.startswith("goes to") for line in rounds) <= 12, "one that goes round is given up")
def tells(path, how): return [line for line in play(f"https://films.test/{path}", FILMS, how) if not line.startswith(("goes to", "lookup", "asks for"))]
two = tells("no-start", "two"); say(two == ["the start fails, not lost", "the rest comes, not lost"], f"of two askings one fails: the other is waited for: {two}")
again = tells("broken.mp4", "again"); say(again == ["asked, not lost", "it fails, lost", "asked, not lost", "it fails, lost", "asked, lost", "it fails, lost", "moved, not lost"], f"after two that failed no other is waited for, until it is moved: {again}")
sys.exit(bool(bad))
