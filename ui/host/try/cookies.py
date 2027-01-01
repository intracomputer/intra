#!/usr/bin/env python3
"""cookies.py <run> <pid>: a walk for chromium.sh (TRY=cookies.py) of what the welcome's "Bring …" brings from another browser when
its values are sealed: cookies with their flags and end dates, passwords, one key for both, and what happens without the key.
The profiles are made up and the keychain is this run's own (its HOME). A question of macOS would be a dialog on the
person's screen, so chromium.sh starts every app with INTRA_IMPORT_KEYCHAIN: the importer looks only into that file, and a question is a refusal."""
import contextlib, glob, hashlib, os, shutil, signal, sqlite3, subprocess, sys, tempfile, time, zlib
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from app import call, done, els, out, outside, part, press, ready, run, say, until
PARTS = ("played",)  # chromium.sh fails a walk of which one was never played

LONG = os.environ.get("TRY_LONG") == "1"
home = f"{run}/home"
support = f"{home}/Library/Application Support"
EPOCH = 11_644_473_600
at = lambda unix: int((unix + EPOCH) * 1_000_000)
now = int(time.time())
derived = lambda password, salt=b"saltysalt": hashlib.pbkdf2_hmac("sha1", password.encode(), salt, 1003, 16)
def aes(way, key, data):
    return subprocess.run(["/usr/bin/openssl", "enc", "-aes-128-cbc", way, "-K", key.hex(), "-iv", (b" " * 16).hex()], input=data, capture_output=True, check=True).stdout
def seal(key, value, host=None): return b"v10" + aes("-e", key, (hashlib.sha256(host.encode()).digest() if host else b"") + value.encode())

COLUMNS = """creation_utc INTEGER NOT NULL,host_key TEXT NOT NULL,top_frame_site_key TEXT NOT NULL,name TEXT NOT NULL,value TEXT NOT NULL,
  encrypted_value BLOB NOT NULL,path TEXT NOT NULL,expires_utc INTEGER NOT NULL,is_secure INTEGER NOT NULL,is_httponly INTEGER NOT NULL,
  last_access_utc INTEGER NOT NULL,has_expires INTEGER NOT NULL,is_persistent INTEGER NOT NULL,priority INTEGER NOT NULL,samesite INTEGER NOT NULL,
  source_scheme INTEGER NOT NULL,source_port INTEGER NOT NULL,last_update_utc INTEGER NOT NULL,source_type INTEGER NOT NULL,has_cross_site_ancestor INTEGER NOT NULL"""
YEAR = at(now + 200 * 86400)
def cookie(name, value, host=".site.invalid", part="", path="/", ends=YEAR, secure=1, http=0, same=-1, priority=1, scheme=2, port=443, made=now - 3600, kind=1, cross=None, **sealed):
    return dict(name=name, value=value, host=host, part=part, path=path, ends=ends, secure=secure, http=http, same=same, priority=priority, scheme=scheme, port=port, made=at(made), kind=kind, cross=int(not part) if cross is None else cross, **sealed)  # Chromium keeps 1 for one without a partition
SEALED = [
    cookie("strict", "s-value", http=1, same=2, priority=2),
    cookie("lax", "l-value", same=1, path="/deep"),
    cookie("none", "n-value", same=0, priority=0),
    cookie("plain", "p-value", host="other.invalid", secure=0, scheme=1, port=80, kind=2),
    cookie("part", "one", host="frame.invalid", part="https://top.invalid", same=0, cross=1),
    cookie("part", "two", host="frame.invalid", part="https://second.invalid", same=0, cross=1),
    cookie("__Host-id", "h-value", host="strict.invalid", http=1, same=2),
    cookie("accents", "caf%C3%A9=1", host="other.invalid"),
    cookie("held", "from there", host="held.invalid"),
]
OVER = cookie("over", "gone", ends=at(now - 60))
# Rubbish, and a value sealed for another host: from version 24 of the database on, Chromium's own reader drops them too.
WRONG = [cookie("bare", "no-hash-in-front", host="wrong.invalid", sealed_for=None), cookie("moved", "of-another", host="wrong.invalid", sealed_for="bank.invalid")]
PUT = "INSERT INTO cookies VALUES(?,?,?,?,'',?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)"
def row(c, key, hashed=True):
    return (c["made"], c["host"], c["part"], c["name"], seal(key, c["value"], c.get("sealed_for", c["host"]) if hashed else None), c["path"], c["ends"], c["secure"], c["http"], c["made"], int(c["ends"] > 0), int(c["ends"] > 0), c["priority"], c["same"], c["scheme"], c["port"], c["made"], c["kind"], c["cross"])
def source(folder, key, cookies, hashed=True, old=False, password="made-up login"):
    d = f"{support}/{folder}/Default"; os.makedirs(d + "/Network", exist_ok=True)
    f = sqlite3.connect(d + ("/Cookies" if old else "/Network/Cookies"))
    f.execute(f"CREATE TABLE cookies({COLUMNS})"); f.execute("CREATE TABLE meta(key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR)")
    f.execute("INSERT INTO meta VALUES('version',?)", ("24" if hashed else "18",))
    for c in cookies:
        f.execute(PUT, row(c, key, hashed))
    if old:  # a browser of some years ago: no partitions, no schemes
        for column in ("top_frame_site_key", "has_cross_site_ancestor", "source_scheme", "source_port", "last_update_utc", "source_type"): f.execute(f"ALTER TABLE cookies DROP COLUMN {column}")
    f.commit(); f.close()
    f = sqlite3.connect(d + "/Login Data")
    f.execute("CREATE TABLE logins(signon_realm TEXT, origin_url TEXT, username_value TEXT, password_value BLOB)")
    f.execute("INSERT INTO logins VALUES(?,?,?,?)", (f"https://{folder.split('/')[-1].lower()}.invalid/", f"https://{folder.split('/')[-1].lower()}.invalid/", "made-up person", seal(key, password)))
    f.commit(); f.close()
    f = sqlite3.connect(d + "/History")
    f.executescript("CREATE TABLE urls(id INTEGER PRIMARY KEY,url LONGVARCHAR,title LONGVARCHAR,visit_count INTEGER,typed_count INTEGER,last_visit_time INTEGER,hidden INTEGER);CREATE TABLE visits(id INTEGER PRIMARY KEY,url INTEGER,visit_time INTEGER,transition INTEGER);")
    f.execute("INSERT INTO urls VALUES(1,?,'Been here',1,1,?,0)", (f"https://been-{folder.split('/')[-1].lower()}.invalid/", at(now - 600)))
    f.execute("INSERT INTO visits VALUES(1,1,?,?)", (at(now - 600), 0x20000000)); f.commit(); f.close()

# The keychain of this run, always named by its full path; no list and no default is set. In it the key of two made-up browsers; Vivaldi's is missing, which is a refusal.
ring = f"{home}/Library/Keychains/made-up.keychain-db"
if not os.path.realpath(ring).startswith(os.path.realpath(run) + "/"): sys.exit(f"{ring} is not this run's own")
def security(*words):
    r = subprocess.run(["/usr/bin/security", *words], env={**os.environ, "HOME": home}, capture_output=True, text=True, timeout=20)
    if r.returncode: sys.exit(f"security {words[0]}: {r.stderr.strip()}")
    return r.stdout
os.makedirs(os.path.dirname(ring), exist_ok=True); os.makedirs(f"{home}/Library/Preferences", exist_ok=True)
security("create-keychain", "-p", "x", ring); security("unlock-keychain", "-p", "x", ring); security("set-keychain-settings", ring)
app = os.path.realpath(subprocess.run(["ps", "-o", "comm=", "-p", sys.argv[2]], capture_output=True, text=True).stdout.strip()).split("/Contents/")[0]
helpers = [h for h in glob.glob(f"{app}/Contents/Frameworks/*.framework/Versions/Current/Helpers/*Helper*.app")]
hashes = {line[7:] for h in helpers for line in subprocess.run(["codesign", "-dvvv", h], capture_output=True, text=True).stderr.splitlines() if line.startswith("CDHash=")}
if not hashes: sys.exit(f"no signed helper in {app}")
def key_of(browser, password):
    security("add-generic-password", "-A", "-s", f"{browser} Safe Storage", "-a", browser, "-w", password, ring)
    security("set-generic-password-partition-list", "-S", ",".join(["apple-tool:", "apple:", "unsigned:", *("cdhash:" + h for h in sorted(hashes))]), "-s", f"{browser} Safe Storage", "-k", "x", ring)
    return derived(password)
source("Google/Chrome", key_of("Chrome", "made-up one"), SEALED + [OVER] + WRONG)
source("BraveSoftware/Brave-Browser", key_of("Brave", "made-up two"), [cookie("early", "e-value", host="early.invalid"), cookie("early", "newer", host="early.invalid", made=now - 60, port=8443)], hashed=False, old=True)
source("Vivaldi", derived("nobody has this"), [cookie("never", "x", host="never.invalid")])

temp = os.path.dirname(run) + "/tmp"
def lies(): return sorted(os.path.relpath(f"{d}/{f}", temp) for d, _, fs in os.walk(temp) for f in fs)
ready()
before, began = lies(), time.time()
offered = {s["id"]: s for s in call("browser.import-list")["sources"]}
say(all(offered.get(b, {}).get("cookies") for b in ("chrome", "brave", "vivaldi")), f"each source offers its cookies: {offered}")
on = lambda key: next((e for e in els() if e["key"] == key), None)
def words(): e = on("welcome-coming-words"); return e["name"] if e else ""
def asks(source):
    """The person opens the welcome from Settings, picks this browser and presses "Bring …"."""
    press("side-settings"); press("settings-tab-About"); press("welcome-open")
    press(f"welcome-from-{source}:Default"); press("welcome-bring")
def ended(cap=90): return until(cap, lambda: "refused" if on("welcome-rest") else "in" if on("welcome-next") or on("welcome-later") else None)
def told():
    """What the welcome says once all is over; it is then left as a person leaves it, for the next browser."""
    press("welcome-next" if on("welcome-next") else "welcome-later")
    until(60, lambda: words() and not words().startswith("Bringing"))
    said = words(); press("welcome-skip-all")
    if not until(10, lambda: on("home-head-title") and not on("welcome-title")): sys.exit(f"the welcome did not end: {[e['key'] for e in els()]}")
    return said
def bring(source): asks(source); how = ended(); return how, told() if how == "in" else ""

said = outside("browser.import-run", {"source": "chrome", "profile": "Default", "confirmed": True, "kinds": ["passwords", "cookies"], "into": "work"})
say("error" in said, f"nobody but a person's press starts it: {said}")

def rows(path, question):
    """What a database of the running browser answers, read in a copy: a reader of the file itself can keep the browser from writing it."""
    with tempfile.TemporaryDirectory(dir=out) as d:
        for end in ("", "-journal", "-wal"):
            if os.path.exists(path + end): shutil.copy(path + end, f"{d}/copy{end}")
        try:
            with contextlib.closing(sqlite3.connect(f"{d}/copy")) as f: f.row_factory = sqlite3.Row; return f.execute(question).fetchall()
        except sqlite3.Error as e: raise OSError(str(e))  # caught between two writes: until() asks again
def landed(profile="Default"):
    """A profile's cookies as they lie on the disk, opened with the key --use-mock-keychain uses: v11 in a profile that is not in the usual place."""
    path = next(p for p in (f"{run}/prof/{profile}/Network/Cookies", f"{run}/prof/{profile}/Cookies") if os.path.exists(p))
    found = []
    for r in rows(path, "SELECT * FROM cookies WHERE host_key LIKE '%.invalid'"):
        sealed = bytes(r["encrypted_value"])
        value = aes("-d", derived("mock_password", {b"v10": b"saltysalt", b"v11": b"pepper"}[sealed[:3]]), sealed[3:])[32:].decode() if sealed else r["value"]
        found.append(dict(name=r["name"], value=value, host=r["host_key"], part=r["top_frame_site_key"], path=r["path"], ends=r["expires_utc"], secure=r["is_secure"], http=r["is_httponly"],
            same=r["samesite"], priority=r["priority"], scheme=r["source_scheme"], port=r["source_port"], made=r["creation_utc"], kind=r["source_type"], cross=r["has_cross_site_ancestor"]))
    return found
names = lambda profile="Default": {(c["host"], c["name"], c["part"]) for c in landed(profile)}

said = bring("chrome")
say(said == ("in", "Chrome's history, passwords and logins are in"), f"one press brings all of it: {said}")
until(45, lambda: len(names()) >= len(SEALED))  # Chromium writes them out half a minute later
got = {(c["host"], c["name"], c["part"]): c for c in landed()}
for c in SEALED:
    g = got.get((c["host"], c["name"], c["part"]))
    odd = {k: (v, g and g[k]) for k, v in c.items() if not g or g[k] != v}
    say(not odd, f"{c['host']} {c['name']} {c['part']} is as it was" + (f": {odd}" if odd else ""))
say(not {"over", "bare", "moved"} & {n for _, n, _ in got}, "none of those three is anywhere")

def later(folder, *cookies):
    """What changes in a source after it was brought over."""
    with contextlib.closing(sqlite3.connect(f"{support}/{folder}/Default/Network/Cookies")) as f:
        for c in cookies:
            f.execute("DELETE FROM cookies WHERE host_key=? AND name=?", (c["host"], c["name"]))
            f.execute(PUT, row(c, derived("made-up one")))
        f.commit()
later("Google/Chrome", cookie("held", "changed there", host="held.invalid"), cookie("late", "new there", host="late.invalid"))
said = bring("chrome")
until(45, lambda: ("late.invalid", "late", "") in names())
values = {c["name"]: c["value"] for c in landed()}
say(said[0] == "in" and values.get("late") == "new there" and values["held"] == "from there", f"a second time what is new comes and nothing is overwritten: {said}, {values}")

said = bring("brave")
say(said == ("in", "Brave's history, passwords and logins are in"), f"an older browser, all in one press: {said}")
until(45, lambda: ("early.invalid", "early", "") in names())
early = [c["value"] for c in landed() if c["name"] == "early"]
say("newer" in early and "e-value" not in early, f"of two the newest stays: {early}")

said = bring("vivaldi")
say(said[0] == "refused", f"without the key it says so and asks about the rest: {said}")
press("welcome-rest"); ended(); said = told()
say(said == "Vivaldi's history is in. Passwords and logins stayed in Vivaldi.", f"the rest still comes: {said}")
say(bool(until(10, lambda: call("browser.history-query", {"query": "been-vivaldi"})["rows"])), "and its history is there")

logins = [f for f in (f"{run}/prof/Default/Login Data",) if os.path.exists(f)]
realms = lambda: {r[0] for r in rows(logins[0], "SELECT signon_realm FROM logins")}
until(10, lambda: len(realms()) >= 2)
say({"https://chrome.invalid/", "https://brave-browser.invalid/"} == realms(), f"the passwords of the two whose key was given: {realms()}")
wrote = b"".join(open(f, "rb").read() for f in glob.glob(f"{run}/**/*.log", recursive=True))
say(not any(s.encode() in wrote for s in ("s-value", "made-up one", "made-up two", "made-up login", "caf%C3%A9")), "no value and no key is in any log")

# The source is one in use, and then nobody answers. A pipe stands where the keychain was, so the importer waits on it for ever, as on macOS's question; no question can come of it.
def copies():
    """What an import left in the folder the importer copies a source's files into (MAC_CHROMIUM_TMPDIR)."""
    return [f for f in lies() if f not in before]
say(os.stat(temp).st_mtime > began, "the copies were made in this run's own folder")
say(not copies(), f"no copy of a source's file is left: {copies()}")
def in_use(path, mode):
    """`path` as a running browser holds it."""
    f = sqlite3.connect(path, check_same_thread=False); f.execute(f"PRAGMA journal_mode={mode}"); f.execute("CREATE TABLE IF NOT EXISTS seen(a)"); f.execute("INSERT INTO seen VALUES(1)"); f.commit()
    f.execute("SELECT * FROM seen").fetchall(); return f
# Chromium keeps both of these files in TRUNCATE.
held = [in_use(f"{support}/Google/Chrome/Default/{f}", "TRUNCATE") for f in ("Network/Cookies", "Login Data")]
later("Google/Chrome", cookie("open", "just now", host="open.invalid"))
said = bring("chrome")
say(said[0] == "in" and bool(until(45, lambda: ("open.invalid", "open", "") in names())) and not copies(), f"of a browser that is open comes what it wrote just now, and nothing is left: {said}, {copies()}")
# A browser made from Chromium may keep them in WAL. What was written last then lies in the -wal alone: a cookie, a password, a visit and an icon.
# Two of the four are as a crash leaves them, with no -shm beside them: whoever opens such a file makes one, and nothing here may be made or changed.
for f in held: f.close()
chrome, last = f"{support}/Google/Chrome/Default", "https://wal.invalid/"
def png(size=16):
    part = lambda kind, data: len(data).to_bytes(4, "big") + kind + data + zlib.crc32(kind + data).to_bytes(4, "big")
    return b"\x89PNG\r\n\x1a\n" + part(b"IHDR", size.to_bytes(4, "big") * 2 + b"\x08\x02\0\0\0") + part(b"IDAT", zlib.compress((b"\0" + b"\xc0\x40\x20" * size) * size)) + part(b"IEND", b"")
with contextlib.closing(sqlite3.connect(f"{chrome}/Favicons")) as f:
    f.executescript("CREATE TABLE favicons(id INTEGER PRIMARY KEY,url LONGVARCHAR NOT NULL,icon_type INTEGER DEFAULT 1);CREATE TABLE icon_mapping(id INTEGER PRIMARY KEY,page_url LONGVARCHAR NOT NULL,icon_id INTEGER);CREATE TABLE favicon_bitmaps(id INTEGER PRIMARY KEY,icon_id INTEGER NOT NULL,last_updated INTEGER DEFAULT 0,image_data BLOB,width INTEGER DEFAULT 0,height INTEGER DEFAULT 0,last_requested INTEGER DEFAULT 0);")
ONLY = {  # each file, what is written last into it, and how it is asked for
    "Network/Cookies": ([(PUT, row(cookie("wal", "in the log", host="wal.invalid"), derived("made-up one")))], "SELECT 1 FROM cookies WHERE name='wal'"),
    "Login Data": ([("INSERT INTO logins VALUES(?,?,?,?)", (last, last, "made-up person", seal(derived("made-up one"), "made-up login")))], f"SELECT 1 FROM logins WHERE signon_realm='{last}'"),
    "History": ([("INSERT INTO urls VALUES(2,?,'Been in the log',1,1,?,0)", (last, at(now - 60))), ("INSERT INTO visits VALUES(2,2,?,?)", (at(now - 60), 0x20000000))], f"SELECT 1 FROM urls WHERE url='{last}'"),
    "Favicons": ([("INSERT INTO favicons VALUES(1,?,1)", (last + "icon.png",)), ("INSERT INTO icon_mapping VALUES(1,?,1)", (last,)), ("INSERT INTO favicon_bitmaps VALUES(1,1,0,?,16,16,0)", (png(),))], f"SELECT 1 FROM favicons WHERE url='{last}icon.png'"),
}
held = []
for name, (writes, there) in ONLY.items():
    path = f"{chrome}/{name}"; f = in_use(path, "WAL"); f.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    for one in writes: f.execute(*one)
    f.commit()
    with tempfile.TemporaryDirectory(dir=out) as d:
        shutil.copy(path, f"{d}/main"); shutil.copy(path + "-wal", f"{d}/log")
        shutil.copy(path, f"{d}/alone")
        with contextlib.closing(sqlite3.connect(f"{d}/alone")) as alone: whole = f.execute(there).fetchone() and not alone.execute(there).fetchone()
        if not whole: sys.exit(f"{name}: what was written last does not lie in its -wal alone")
        if name in ("Network/Cookies", "Favicons"): f.close(); shutil.copy(f"{d}/main", path); shutil.copy(f"{d}/log", path + "-wal")
        else: held.append(f)
def folder():
    """Every file of the source: what it holds and when it was written."""
    files = [f"{d}/{f}" for d, _, fs in os.walk(f"{support}/Google/Chrome") for f in fs]
    return {os.path.relpath(f, support): (os.stat(f).st_mtime_ns, hashlib.sha256(open(f, "rb").read()).hexdigest()) for f in files}
was = folder()
said = bring("chrome")
say(said[0] == "in" and bool(until(45, lambda: ("wal.invalid", "wal", "") in names())), f"a cookie that lies only in the -wal comes: {said}")
say(bool(until(10, lambda: last in realms())), f"so does a password: {realms()}")
visit = lambda: next(iter(call("browser.history-query", {"query": "wal.invalid"})["rows"]), {})
say(bool(until(10, visit)), "so does a visit")
say(bool(until(30, lambda: visit().get("favicon"))), f"so does the icon of its site: {visit()}")
odd = {f for f in was.keys() | folder().keys() if was.get(f) != folder().get(f)}
say(not odd and not copies(), f"nothing was made or changed in the source's folder, and no copy is left: {odd}, {copies()}")
os.rename(ring, ring + ".aside"); os.mkfifo(ring)
def importer():
    """The helper that waits on the pipe: of this app alone."""
    for line in subprocess.run(["ps", "-axo", "pid=,ppid=,command="], capture_output=True, text=True).stdout.splitlines():
        pid, parent, command = line.split(None, 2)
        if parent == sys.argv[2] and "ProfileImport" in command: return int(pid)
asks("vivaldi")
pid = until(20, importer)
time.sleep(3)
say(bool(pid) and not ended(0) and not copies(), f"while the question stands the page waits and no copy lies on the disk: {on('welcome-bring')}, {copies()}")
if LONG:  # its five minutes, once by hand: TRY_LONG=1
    began = time.time(); how = ended(330)
    say(280 < time.time() - began < 320 and how == "refused", f"after five minutes it counts as refused: {time.time() - began:.0f} s, {how}")
    if left := importer(): os.kill(left, signal.SIGKILL)
elif pid:
    os.kill(pid, signal.SIGKILL); how = ended(20)
    say(how == "refused", f"a helper that dies ends the import: {how}")
say(not copies(), f"and nothing is left of it: {copies()}")
os.remove(ring); os.rename(ring + ".aside", ring)
press("welcome-rest"); ended(); told()
said = bring("chrome")
until(45, lambda: len(names()) >= len(SEALED))
say(said[0] == "in" and {c["name"] for c in SEALED} <= {n for _, n, _ in names()}, f"the next import runs: {said}, {names()}")
part("played")
done()
