"""blood-kept.py: what Blood made or found good once, for every checkout on this Mac (scripts/blood.sh is its one user).

  key <kind> <words...>   the key of a command in the workspace copy it stands in: kind is build, check or test
  uses <package>          the packages a program of it is made of, a line each
  shut <words...>         what a test's command starts with, a word a line: all of the Mac it did not name is shut to it
  take <key> <file>       a program made before, copied to <file>; fails when there is none, or when it is not whole
  keep <key> <file>       keeps a program just made
  green <key>             what a run that passed said last; fails when none did
  good <key> <text>       keeps that a run passed, and what it said
  went <name> <kind> <words...>   notes beside this copy's store what a command that passed was made of
  near <name> <kind> <words...>   the copies of other checkouts whose store is nearer to what this command is made of now than this
                          copy's own, the nearest first, a line each; none when its own is near enough
  turn <key> <fd> <name>  waits while another command makes the same, then holds the turn on <fd>; ends at once when it is made

A key is the content of all that goes in, never a time: the files of the package asked for and of every one it depends
on, generated ones too, the pins of the others, Blood, the compiler of C, the words of the command. A test's file counts for its own package's
tests alone. A test may read its plug-in's `test` folder outside the copy, and ask the Mac's tools: these are in its key. What else it reads
its package.blood names, for its key too: `// tests read: ~/a/folder $NAME $NAME/a/folder`, a $NAME being a variable. Anything
else under /Users, /Volumes, /Applications, /opt and /usr/local is refused to it by macOS, and no other variable reaches it, so a kept
pass never hangs on something nobody named.
A failure is never kept. A program is a folder with its sum, renamed into place whole; past INTRA_BLOOD_BUILT_MB (3000)
the ones unused for longest go. Passes are where ./dev check has its own (scripts/dev/program/passes.blood)."""

import fcntl
import glob
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time

BUILT = os.environ["INTRA_BLOOD_BUILT"]
LIMIT = float(os.environ.get("INTRA_BLOOD_BUILT_MB") or 3000) * 2**20
PASSES = (os.environ.get("INTRA_CHECK_CACHE") or "/Volumes/IntraWork/check-cache") + "/v2"
OWN = (".blood", ".pictures")  # Blood's store and ours
QUIET = {"BLOOD_JOBS", "BLOOD_HOME", "BLOOD_PKG_CACHE", "BLOOD_CACHE_DIR", "BLOOD_DB", "BLOOD_WORKER_IDLE_MS", "BLOOD_NO_VERDICT_CACHE", "BLOOD_TEST_COHORT"}


def said(*command):
    if not shutil.which(command[0]):
        return ""  # xcrun and sw_vers are the Mac's alone
    ran = subprocess.run(command, capture_output=True, text=True)
    return ran.stdout.strip() or ran.stderr.strip()


def files_under(folder):
    for at, folders, files in os.walk(folder):
        folders[:] = [f for f in folders if f not in OWN and f != "__pycache__"]
        yield from (os.path.normpath(os.path.join(at, f)) for f in files)


def field(text, name):
    """The list of a field in a package.blood, its brackets counted; empty when it has none."""
    at = re.search(rf"\b{name}: \[", text)
    if not at:
        return ""
    deep, i = 1, at.end()
    while deep and i < len(text):
        deep += {"[": 1, "]": -1}.get(text[i], 0)
        i += 1
    return text[at.end() : i]


def reached(kind, words):
    """Every file, the folders of all packages, those asked for and those they are made of."""
    every = sorted(files_under("."))
    folders = {os.path.dirname(f) or "." for f in every if os.path.basename(f) == "package.blood"}
    text, named = {}, {}
    for folder in folders:
        with open(f"{folder}/package.blood") as file:
            text[folder] = re.sub(r"^\s*//.*$", "", file.read(), flags=re.M)
        named[re.search(r'\bname: "([^"]+)"', text[folder])[1]] = folder
        # A dependency this does not see would leave what it holds out of the key.
        if len(re.findall(r"\bDep \{", text[folder])) != sum(len(re.findall(r"\bDep \{", field(text[folder], f))) for f in ("deps", "test_deps")):
            sys.exit(f"blood: {folder}/package.blood names a dependency where scripts/lib/blood-kept.py does not read it")

    def home(path):
        while path not in folders and path not in ("", "."):
            path = os.path.dirname(path)
        return path if path in folders else None

    if kind == "build":
        asked = {named[words[0].split(".")[0]]}
    else:
        # A folder brings the packages inside it along.
        asked = {f for w in words if os.path.isdir(w) for f in folders if (f + "/").startswith(w + "/")}
        asked = asked | {home(w) for w in words if os.path.isfile(w)} or folders
    used, left = set(), [(f, True) for f in asked]
    while left:
        folder, first = left.pop()
        used.add(folder)
        deps = field(text[folder], "deps") + (field(text[folder], "test_deps") if first and kind != "build" else "")
        left += [(named[d], False) for d in re.findall(r'\bname: "([^"]+)"', deps) if d in named and named[d] not in used]
    return every, folders, home, asked, used, text


def outside(asked):
    """What the tests of these packages read outside the copy: (the variables, with their values; the paths)."""
    names, paths = {}, []
    for folder in sorted(asked):
        with open(f"{folder}/package.blood") as file:
            for word in " ".join(re.findall(r"^\s*// tests read: (.*)$", file.read(), flags=re.M)).split():
                name = re.fullmatch(r"\$(\w+)(/.*)?", word)
                if name:
                    value = names[name[1]] = os.environ.get(name[1])
                    paths += [value + name[2]] if value and name[2] else []
                elif word.startswith(("~/", "/")):
                    paths.append(os.path.expanduser(word))
                else:
                    sys.exit(f"blood: {folder}/package.blood: `tests read: {word}` is no ~/path, /path or $NAME")
    return names, [os.path.realpath(p) for p in paths]


def test_folder():
    with open(".from") as file:
        return file.read().strip() + "/test"


CLONE = ["-c"] if sys.platform == "darwin" else ["--reflink=auto"]
SHUT = ("/Users", "/Volumes", "/Applications", "/opt", "/usr/local")
KNOWN = ("HOME", "TMPDIR", "USER", "LOGNAME")  # the same for every checkout


# No test reads a keychain, its own neither: an item is found in its file alone, and for one a test was not on the list of macOS put
# a password box on the screen (2026-12-24), which stays there after the test. A key that is in no keychain can still be made.
KEYCHAINS = r'(deny file-read* (regex #"[.]keychain(-db)?$"))'


def shut(words):
    names, paths = outside(reached("test", words)[3])
    blood, home = os.path.realpath(os.environ["INTRA_BLOOD"]), os.path.realpath(os.path.expanduser("~"))
    opened = [os.getcwd(), os.path.dirname(blood), os.environ["BLOOD_PKG_CACHE"], os.environ["BLOOD_CACHE_DIR"], os.environ["BLOOD_DB"], test_folder(), *paths]
    opened += [os.environ["TMPDIR"]] if os.environ.get("TMPDIR") else []  # the linker's own files; ./dev has it under /Volumes
    opened = sorted({os.path.realpath(p) for p in opened})
    above = set()  # a path is walked from the top
    for path in opened:
        while path != "/":
            path = os.path.dirname(path)
            above.add(path)
    said = lambda how, all_of: " ".join(f"({how} {json.dumps(p, ensure_ascii=False)})" for p in sorted(all_of))
    rules = f"(version 1) (allow default) (deny file-read* {said('subpath', SHUT)}) (allow file-read-metadata {said('literal', above)})"
    rules += f" (allow file-read* {said('subpath', opened)} (regex #\"^/Applications/Xcode[^/]*[.]app\"))"
    # A store that is not there yet: Blood looks through its folder before it makes one. Only the names of others are in that.
    rules += f" (allow file-read* {said('literal', [os.path.realpath(os.path.dirname(os.environ['BLOOD_DB']))])})"
    rules += " " + KEYCHAINS  # the last word counts
    passed = {k: os.environ[k] for k in KNOWN if k in os.environ}
    passed |= {k: v for k, v in os.environ.items() if k.startswith("BLOOD_")} | {k: v for k, v in names.items() if v is not None}
    passed["PATH"] = "/usr/bin:/bin:/usr/sbin:/sbin"
    passed["GIT_CONFIG_GLOBAL"] = "/dev/null"  # or git reads the person's own settings
    # Linux has no such wall: there a test only gets no variable it did not name.
    wall = ["/usr/bin/sandbox-exec", "-p", rules] if sys.platform == "darwin" else []
    return [*wall, "/usr/bin/env", "-i", *(f"{k}={v}" for k, v in passed.items())]


def key(kind, words):
    every, folders, home, asked, used, text = reached(kind, words)
    whole = [f + "/" for f in asked if kind != "build" and ".Fs" in field(text[f], "test_caps")]

    def counts(path):
        at = home(path)
        if at is None:
            return not path.startswith(".") and not path.endswith(".md")  # the pins, the members, pictures and fonts
        if any(path.startswith(f) for f in whole):
            return True
        return at in used and (not path.endswith("_tests.blood") or (kind != "build" and at in asked))

    all_of = hashlib.sha256(f"{2 if kind == 'test' else 1} {kind}\n".encode())
    add = lambda *what: all_of.update("\0".join(what).encode() + b"\n")
    add(*words)
    add(*sorted(f"{k}={v}" for k, v in os.environ.items() if k.startswith("BLOOD_") and k not in QUIET or k == "INTRA_NAMES"))
    blood = os.environ["INTRA_BLOOD"]
    add(blood.split("/")[-2], str(os.stat(blood).st_size), said("uname", "-m"), said("clang", "--version"), said("xcrun", "--show-sdk-build-version"))
    inputs = [(f, f) for f in every if counts(f)]
    if kind == "test":
        add(said("sw_vers", "-buildVersion"), said("git", "--version"))
        names, paths = outside(asked)
        add(*(f"{name}={value}" for name, value in names.items()))
        for at in (test_folder(), *paths):
            add("outside", str(os.path.exists(at)))
            inputs += [(os.path.relpath(f, at), f) for f in ([at] if os.path.isfile(at) else sorted(files_under(at)))]
    for name, path in inputs:
        with open(path, "rb") as file:
            add(name, str(os.stat(path).st_mode & 0o111), hashlib.sha256(file.read()).hexdigest())
    return all_of.hexdigest()[:24]


def went(name, kind, words):
    os.makedirs(".blood/went", exist_ok=True)
    with open(f".blood/went/.{os.getpid()}", "w") as file:
        json.dump(sources(kind, words)[0], file)
    os.rename(file.name, noted(".", name))


def noted(copy, name):
    return f"{copy}/.blood/went/{re.sub(r'[^A-Za-z0-9.-]', '_', name)}"


def sources(kind, words):
    """The sum of every source file of a command, and how many files stand on each one: those of its package and of all that use it."""
    every, folders, home, _, used, text = reached(kind, words)
    named = {re.search(r'\bname: "([^"]+)"', text[f])[1]: f for f in folders}
    of = {f: {named[d] for d in re.findall(r'\bname: "([^"]+)"', field(text[f], "deps") + field(text[f], "test_deps")) if d in named} for f in used}
    mine = {f: home(f) for f in every if f.endswith(".blood") and home(f) in used and (kind != "build" or not f.endswith("_tests.blood"))}
    size = {folder: sum(at == folder for at in mine.values()) for folder in used}
    stands = {}
    for folder in used:
        on, left = set(), [folder]
        while left:
            one = left.pop()
            if one not in on:
                on.add(one)
                left += [other for other in used if one in of[other]]
        stands[folder] = sum(size[one] for one in on)
    return {f: sum_of(f)[:16] for f in mine}, {f: stands[at] for f, at in mine.items()}


def near(name, kind, words):
    """Where one file differs, Blood makes all that stands on it again, so that is what a difference counts."""
    now, stands = sources(kind, words)

    def far(copy):
        with open(noted(copy, name)) as file:
            then = json.load(file)
        return sum(stands[f] for f in now if then.get(f) != now[f]) + sum(f not in now for f in then)

    try:
        own = far(".") if os.path.exists(os.environ["BLOOD_DB"]) else sum(stands.values())
    except (OSError, ValueError):
        own = sum(stands.values())  # never made here
    here, found = os.path.basename(os.getcwd()), []
    for copy in glob.glob(f"../{here.rsplit('-', 1)[0]}-*"):
        try:
            if os.path.basename(copy) != here and far(copy) * 2 <= own:
                found.append((far(copy), -os.stat(f"{copy}/.from").st_mtime, os.path.abspath(copy)))
        except (OSError, ValueError):
            pass  # it never made this, or is just going
    return [copy for far_off, _, copy in sorted(found) if far_off < own]


def sum_of(path):
    with open(path, "rb") as file:
        return hashlib.sha256(file.read()).hexdigest()


def take(key, to):
    entry = f"{BUILT}/{key}"
    if not os.path.exists(entry):
        return False
    try:
        with open(f"{entry}/sum") as file:
            right = file.read()
        whole = sum_of(f"{entry}/program") == right
    except OSError:
        whole = False
    if not whole:
        away(entry)
        return False
    subprocess.run(["/bin/cp", *CLONE, f"{entry}/program", to], check=True)
    if sum_of(to) != right:
        os.unlink(to)
        return False
    os.utime(entry)
    return True


def away(entry):
    old = tempfile.mkdtemp(prefix=".old-", dir=BUILT)
    try:
        os.rename(entry, f"{old}/it")
    except OSError:
        pass  # another took it away
    shutil.rmtree(old, ignore_errors=True)


def keep(key, made):
    os.makedirs(BUILT, exist_ok=True)
    new = tempfile.mkdtemp(prefix=".new-", dir=BUILT)
    subprocess.run(["/bin/cp", *CLONE, made, f"{new}/program"], check=True)
    with open(f"{new}/sum", "w") as file:
        file.write(sum_of(f"{new}/program"))
    try:
        os.rename(new, f"{BUILT}/{key}")
    except OSError:
        shutil.rmtree(new, ignore_errors=True)  # another made the same
    size, now = 0, time.time()
    for at in sorted(os.scandir(BUILT), key=lambda e: -e.stat().st_mtime):
        if at.name.startswith("."):
            if now - at.stat().st_mtime > 7200:  # of a command that was killed; a turn no command holds
                shutil.rmtree(at.path, ignore_errors=True) if at.is_dir() else os.unlink(at.path)
            continue
        size += sum(f.stat().st_size for f in os.scandir(at.path))
        if size > LIMIT and at.name != key:
            away(at.path)


def turn(key, fd, name):
    """Who gets the turn makes it. Who waits for it says so to the queue, in which the maker may be behind."""
    wants = None
    try:
        while True:
            try:
                return fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                if os.path.exists(f"{BUILT}/{key}") or os.path.exists(f"{PASSES}/{key}"):
                    return
            if not wants:
                os.write(3, f"blood: {name}: another command makes the same now; this one takes what it makes\n".encode())
                queue = os.path.join(os.path.dirname(os.path.realpath(__file__)), "blood-memory.py")
                wants = subprocess.Popen([sys.executable, "-I", queue, "--want", key, str(os.getpid())])
            time.sleep(0.2)
    finally:
        if wants:
            wants.terminate()
            wants.wait()


def main():
    verb, *rest = sys.argv[1:]
    if verb == "key":
        print(key(rest[0], rest[1:]))
    elif verb == "uses":
        used, text = reached("build", rest)[4:]
        print(*sorted(re.search(r'\bname: "([^"]+)"', text[folder])[1] for folder in used), sep="\n")
    elif verb == "shut":
        print(*shut(rest), sep="\n")
    elif verb == "take":
        return 0 if take(*rest) else 1
    elif verb == "keep":
        keep(*rest)
    elif verb == "green":
        try:
            with open(f"{PASSES}/{rest[0]}") as file:
                print(file.read())
            os.utime(f"{PASSES}/{rest[0]}")
        except OSError:
            return 1
    elif verb == "good":
        try:
            os.makedirs(PASSES, exist_ok=True)
            with open(f"{PASSES}/.{rest[0]}.{os.getpid()}", "w") as file:
                file.write(rest[1])
            os.rename(file.name, f"{PASSES}/{rest[0]}")
        except OSError:
            pass  # a pass that cannot be kept only runs again
    elif verb == "went":
        went(rest[0], rest[1], rest[2:])
    elif verb == "near":
        print(*near(rest[0], rest[1], rest[2:]), sep="\n")
    elif verb == "turn":
        turn(rest[0], int(rest[1]), rest[2])
    return 0


sys.exit(main())
