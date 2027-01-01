#!/usr/bin/env python3
# dev-launch.py: the supervisor behind ./dev's launches. A hand-made launcher once hung a
# builder for 10+ minutes, so every launch ./dev starts goes through here:
#   wait <timeout-s> <logfile|-> -- <cmd...>   foreground: hard timeout (0 = none), signals
#                                              forwarded, whole process group killed on exit.
#   chromium-flags                             the quiet flags every Chromium launch carries.
# A `wait` is tied to the shell that started ./dev (DEV_OWNER_PID): when that shell is gone (a
# builder's turn ended with `./dev serve &` still running), its group is reaped at once.
# Only the process group this script spawned is ever signalled.
import ctypes
import re
import ctypes.util
import os
import shlex
import pwd
import signal
import subprocess
import sys
import tempfile
import time

def kill_group(pgid: int, grace: float = 3.0) -> None:
    try:
        os.killpg(pgid, signal.SIGTERM)
    except (ProcessLookupError, PermissionError):
        return
    deadline = time.time() + grace
    while time.time() < deadline:
        try:
            os.killpg(pgid, 0)
        except ProcessLookupError:
            return
        except PermissionError:
            return
        time.sleep(0.05)
    try:
        os.killpg(pgid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        pass

def alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True

_cg = ctypes.CDLL(ctypes.util.find_library("CoreGraphics"))
_cf = ctypes.CDLL(ctypes.util.find_library("CoreFoundation"))
_cg.CGWindowListCopyWindowInfo.restype = ctypes.c_void_p
_cg.CGWindowListCopyWindowInfo.argtypes = [ctypes.c_uint32, ctypes.c_uint32]
_cf.CFArrayGetCount.restype = ctypes.c_long
_cf.CFArrayGetCount.argtypes = [ctypes.c_void_p]
_cf.CFArrayGetValueAtIndex.restype = ctypes.c_void_p
_cf.CFArrayGetValueAtIndex.argtypes = [ctypes.c_void_p, ctypes.c_long]
_cf.CFDictionaryGetValue.restype = ctypes.c_void_p
_cf.CFDictionaryGetValue.argtypes = [ctypes.c_void_p, ctypes.c_void_p]
_cf.CFNumberGetValue.restype = ctypes.c_bool
_cf.CFNumberGetValue.argtypes = [ctypes.c_void_p, ctypes.c_long, ctypes.c_void_p]
_cf.CFStringCreateWithCString.restype = ctypes.c_void_p
_cf.CFStringCreateWithCString.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_uint32]
_cf.CFStringGetCString.restype = ctypes.c_bool
_cf.CFStringGetCString.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_long, ctypes.c_uint32]
_cf.CFRelease.argtypes = [ctypes.c_void_p]

class _Rect(ctypes.Structure):
    _fields_ = [("x", ctypes.c_double), ("y", ctypes.c_double), ("w", ctypes.c_double), ("h", ctypes.c_double)]

_cg.CGDisplayBounds.restype = _Rect
_cg.CGDisplayBounds.argtypes = [ctypes.c_uint32]
_K = {n: _cf.CFStringCreateWithCString(None, n.encode(), 0) for n in
      ("kCGWindowOwnerPID", "kCGWindowOwnerName", "kCGWindowNumber", "kCGWindowAlpha", "kCGWindowBounds", "kCGWindowName", "kCGWindowLayer", "X", "Y", "Width", "Height")}

def _num(d, key: str, typ: int, buf):
    v = _cf.CFDictionaryGetValue(d, _K[key])
    if not v:
        return None
    _cf.CFNumberGetValue(v, typ, ctypes.byref(buf))
    return buf.value

def _text(d, key: str) -> str:
    v, buf = _cf.CFDictionaryGetValue(d, _K[key]), ctypes.create_string_buffer(256)
    if v:
        _cf.CFStringGetCString(v, buf, 256, 0x08000100)
    return buf.value.decode(errors="replace")

def _displays() -> list:
    ids, n = (ctypes.c_uint32 * 32)(), ctypes.c_uint32(0)
    _cg.CGGetActiveDisplayList(32, ids, ctypes.byref(n))
    return [_cg.CGDisplayBounds(ids[i]) for i in range(n.value)]

def on_screen_windows() -> list[dict]:
    """Every window CGWindowList calls on screen whose alpha > 0 and that overlaps a display
    (what a person could see): {pid, owner, id, alpha, where}. `where` says it for a log: macOS gives
    a window's title only to a program that may record the screen, so it can be empty."""
    arr = _cg.CGWindowListCopyWindowInfo(1, 0)  # kCGWindowListOptionOnScreenOnly
    if not arr:
        raise RuntimeError("CGWindowListCopyWindowInfo returned nothing")
    disp, out = _displays(), []
    try:
        for i in range(_cf.CFArrayGetCount(arr)):
            d = _cf.CFArrayGetValueAtIndex(arr, i)
            alpha = _num(d, "kCGWindowAlpha", 6, ctypes.c_double())
            if not alpha or alpha <= 0:
                continue
            b, at = _cf.CFDictionaryGetValue(d, _K["kCGWindowBounds"]), "a place it did not give"
            if b:
                x, y, w, h = (_num(b, k, 6, ctypes.c_double()) for k in ("X", "Y", "Width", "Height"))
                if None not in (x, y, w, h) and not any(x < r.x + r.w and x + w > r.x and y < r.y + r.h and y + h > r.y for r in disp):
                    continue  # wholly off every display: nobody can see it
                at = f"{x:g},{y:g} {w:g}x{h:g}" if None not in (x, y, w, h) else at
            out.append({"pid": _num(d, "kCGWindowOwnerPID", 3, ctypes.c_int32()), "owner": _text(d, "kCGWindowOwnerName"),
                        "id": _num(d, "kCGWindowNumber", 3, ctypes.c_int32()), "alpha": alpha,
                        "where": f"at {at}, layer {_num(d, 'kCGWindowLayer', 3, ctypes.c_int32())}, titled {_text(d, 'kCGWindowName')!r}, alpha {alpha:g}"})
    finally:
        _cf.CFRelease(arr)
    return out

# Quiet is the only mode: agents use the dev environment without the person at the Mac ever
# noticing. Every launch carries these, and Quiet watches the whole run: what it started may
# not become the frontmost app, show a window a person could see, get a Dock icon, raise a
# system dialog, or call the keychain CLI. Any of those kills the group and fails the run.
# No sound device is ever opened; --mute-audio does as much, but then the browser itself takes every page for silent.
CHROMIUM_QUIET_FLAGS = ["--no-first-run", "--no-default-browser-check", "--use-mock-keychain", "--password-store=basic",
                        "--disable-audio-output", "--disable-notifications", "--deny-permission-prompts", "--disable-breakpad",
                        "--noerrdialogs", "--disable-default-apps", "--disable-component-update", "--disable-sync",
                        # Nor does it reach what makes the Mac itself ask, whatever a page is allowed: a real microphone or camera,
                        # Bluetooth and the screen (a run of 30 December 2026 did, with the line above taken out by hand).
                        "--use-fake-device-for-media-stream", "--disable-audio-input", "--disable-blink-features=WebBluetooth,GetDisplayMedia"]
# Owners of the windows the system shows on a process's behalf: keychain and password
# prompts, Gatekeeper and "quit unexpectedly" sheets. Notification banners are not here: his
# own apps raise them all day and they cannot be told apart; Chromium's are off by flag.
DIALOG_OWNERS = ("SecurityAgent", "CoreServicesUIAgent", "Problem Reporter", "ReportCrash")
CRASH_OWNERS = ("Problem Reporter", "ReportCrash")
QUIET_RC = 86
QUIET_BIN = os.path.join(os.path.dirname(os.path.abspath(__file__)), "quiet-bin")
# Every coding agent's CLI. A test or dev app never executes one: OpenCode is a Bun binary whose
# every start unpacks a dylib that Gatekeeper then blocks with a "Not Opened" box. quiet-bin
# holds a refusing shim for each name (found by PATH); Quiet also fails a run whose process
# tree contains one started by absolute path. Keep the shims in step with this list
# (antigravity's CLI answers to agy too, so both names are shimmed and watched).
PROVIDER_CLIS = ("claude", "codex", "cursor-agent", "antigravity", "agy", "grok", "devin", "opencode", "pi", "hermes",
                 "muse", "fx", "gemini", "kiro-cli")

_lp = ctypes.CDLL("/usr/lib/libproc.dylib")

class _BsdInfo(ctypes.Structure):  # struct proc_bsdinfo (sys/proc_info.h), PROC_PIDTBSDINFO
    _fields_ = [("flags", ctypes.c_uint32), ("status", ctypes.c_uint32), ("xstatus", ctypes.c_uint32),
                ("pid", ctypes.c_uint32), ("ppid", ctypes.c_uint32), ("uid", ctypes.c_uint32), ("gid", ctypes.c_uint32),
                ("ruid", ctypes.c_uint32), ("rgid", ctypes.c_uint32), ("svuid", ctypes.c_uint32), ("svgid", ctypes.c_uint32),
                ("rfu", ctypes.c_uint32), ("comm", ctypes.c_char * 16), ("name", ctypes.c_char * 32),
                ("nfiles", ctypes.c_uint32), ("pgid", ctypes.c_uint32), ("pjobc", ctypes.c_uint32), ("tdev", ctypes.c_uint32),
                ("tpgid", ctypes.c_uint32), ("nice", ctypes.c_int32), ("start_s", ctypes.c_uint64), ("start_us", ctypes.c_uint64)]

_BEGAN: dict[int, int] = {}  # when the process that has or last had this number was started: one that ended no longer says

def procs() -> dict[int, tuple[int, int, str]]:
    """{pid: (ppid, sid, name)} for every process this user can see, read in-process from libproc.
    Quiet polls this twice a second in every run, so it never spawns `ps`: a `ps` of ~1,000
    processes costs ~40 ms of CPU, and N parallel runs paid it three times per poll (2026-12-16:
    21 watchers held 3-4 cores of a 10-core Mac doing nothing but waiting). This costs ~1.5 ms.
    Processes of other users are skipped; a run's own processes are always its user's."""
    n = _lp.proc_listallpids(None, 0) + 64
    buf = (ctypes.c_int * n)()
    got = _lp.proc_listallpids(buf, ctypes.sizeof(buf))
    out, info = {}, _BsdInfo()
    for pid in buf[:max(got, 0)]:
        if pid <= 0 or _lp.proc_pidinfo(pid, 3, ctypes.c_uint64(0), ctypes.byref(info), ctypes.sizeof(info)) != ctypes.sizeof(info):
            continue
        try:
            sid = os.getsid(pid)
        except OSError:
            continue
        out[pid] = (info.ppid, sid, (info.name or info.comm).decode(errors="replace"))
        _BEGAN[pid] = info.start_s
    return out

TEST_APPS = os.environ.get("DEV_QUIET_TEST_APPS_FILE")  # the quiet test's only door: what `lsappinfo list` says

def _apps() -> list[tuple[int, str, str]]:
    """(pid, ApplicationType, when it checked in) of every app LaunchServices knows; Foreground means a Dock icon."""
    try:
        said = open(TEST_APPS).read() if TEST_APPS else subprocess.run(["lsappinfo", "list"], capture_output=True, text=True, timeout=5).stdout
    except Exception:  # noqa: BLE001 - an unreadable list is retried next poll
        return []
    out = []
    for block in re.split(r'\n(?= *\d+\) ")', said):
        m = re.search(r'pid = (\d+) .*?type="([^"]+)"', block)
        at = re.search(r'checkin time = (\d+/\d+/\d+ \d+:\d+:\d+)', block)
        if m:
            out.append((int(m.group(1)), m.group(2), at.group(1) if at else ""))
    return out

def of_another(pid: int, checked_in: str) -> bool:
    """Whether an entry is of an app that had this process number before: the process that has it now began after the app
    checked in. LaunchServices listed one two days after it quit, and its number was a run's by then. False when it can't be told."""
    try:
        return _BEGAN[pid] > time.mktime(time.strptime(checked_in, "%Y/%m/%d %H:%M:%S")) + 1  # it says whole seconds
    except (KeyError, ValueError, OverflowError):
        return False

def foreground_record(path: str) -> str:
    """The LaunchServices type ("Foreground", "BackgroundOnly", ...) of the entry for `path`, or
    "" when it has none. An exited bare executable can stay listed for days; a Foreground one is
    what hung the owner's Intra launch at _dyld_start (-600 procNotFound) on 2026-12-17."""
    fake = os.environ.get("DEV_QUIET_TEST_LS_FILE")  # the quiet test's only door; one "<path> <type>" per line
    if fake:
        try:
            for line in open(fake):
                p, _, t = line.strip().rpartition(" ")
                if p and os.path.realpath(p) == os.path.realpath(path):
                    return t
        except OSError:
            pass
        return ""
    try:
        r = subprocess.run(["lsappinfo", "list"], capture_output=True, text=True, timeout=5)
    except Exception:  # noqa: BLE001 - no ListServices answer reads as no entry
        return ""
    want = os.path.realpath(path)
    for block in re.split(r'\n(?=\d+\) ")', r.stdout):
        m = re.search(r'executable path="([^"]+)"', block)
        t = re.search(r'type="([^"]+)"', block)
        if m and t and os.path.realpath(m.group(1)) == want:
            return t.group(1)
    return ""

def front_app() -> tuple[int, str]:
    fake = os.environ.get("DEV_QUIET_TEST_FRONT_FILE")  # the quiet test's only door; read once per poll
    if fake:
        try:
            v = open(fake).read().strip()
            if v:
                return int(v), "test-front"
        except (OSError, ValueError):
            pass
    try:
        asn = subprocess.run(["lsappinfo", "front"], capture_output=True, text=True, timeout=5).stdout.strip()
        if asn in _FRONT:  # an ASN names one app for its life: resolve it once, not every poll
            return _FRONT[asn]
        r = subprocess.run(["lsappinfo", "info", "-only", "pid", "-only", "name", asn], capture_output=True, text=True, timeout=5).stdout
    except Exception:  # noqa: BLE001
        return 0, "?"
    pid = re.search(r'pid = (\d+)', r)
    name = re.match(r'\s*"([^"]*)"', r)
    found = (int(pid.group(1)) if pid else 0), (name.group(1) if name else "?")
    if asn and found[0]:
        _FRONT[asn] = found
    return found

_FRONT: dict[str, tuple[int, str]] = {}

# What every quiet environment carries, whoever launches it (`dev-launch.py env` prints it for
# outside launchers; scripts/quiet-env.sh sources that). Agents serves its scripted
# provider alone. Git never reaches a credential helper: the
# system gitconfig (Homebrew's) names osxkeychain, which under a throwaway HOME shows a
# SecurityAgent "Keychain Not Found" box on any fetch.
QUIET_VARS = {
    "INTRA_AGENTS_MOCK": "1",
    "GIT_CONFIG_NOSYSTEM": "1",
    "GIT_CONFIG_COUNT": "1",
    "GIT_CONFIG_KEY_0": "credential.helper",
    "GIT_CONFIG_VALUE_0": "",
    "GIT_TERMINAL_PROMPT": "0",
    "GCM_INTERACTIVE": "never",
}

# Overrides that name a real CLI by absolute path, past every PATH shim: a quiet run unsets them.
EXECUTABLE_OVERRIDES = ("CLAUDE_CODE_EXECUTABLE", "CODEX_EXECUTABLE", "INTRA_CLAUDE_BINARY", "INTRA_CODEX_BINARY", "OPENCODE_EXECUTABLE")

def quiet_env(env: dict, log: str) -> dict:
    env = dict(env)
    env["PATH"] = QUIET_BIN + os.pathsep + env.get("PATH", "")
    env["DEV_QUIET_KEYCHAIN_LOG"] = log
    env["INTRA_QUIET_CHROMIUM_FLAGS"] = " ".join(CHROMIUM_QUIET_FLAGS)
    env.update(QUIET_VARS)
    for k in EXECUTABLE_OVERRIDES:
        env.pop(k, None)
    return env

def print_env_exports() -> None:
    """Shell `export` lines for a launcher outside this repo to eval (scripts/quiet-env.sh)."""
    print(f'export PATH="{QUIET_BIN}:$PATH"')
    print("export DEV_QUIET_KEYCHAIN_LOG=/dev/null")
    print(f"export INTRA_QUIET_CHROMIUM_FLAGS={shlex.quote(' '.join(CHROMIUM_QUIET_FLAGS))}")
    for k, v in QUIET_VARS.items():
        print(f"export {k}={shlex.quote(v)}")
    for k in EXECUTABLE_OVERRIDES:
        print(f"unset {k}")

class Asks:
    """What macOS asks the person while a run goes on, from macOS's own log: whether to open an app it can't check
    (syspolicyd), and whether a program may do something (tccd). A window on screen does not tell: a second question comes
    in the one that is open already (2026-12-24: two runs went on past it)."""
    WORDS = ("Prompt shown", "AUTHREQ_PROMPTING")
    # The person's own Intra asked for itself, as for a passkey over Bluetooth (2026-12-26). `msgID` begins with who asked: a
    # program that their app started, such as a run of a chat in it, has another number there, and counts.
    OWN_APP = re.compile(r"msgID=(\d+)\..*TCCDProcess: identifier=[^,]*, pid=\1,.*binary_path=/Applications/Intra\.app/Content")
    QUERY = ('(process == "syspolicyd" AND eventMessage CONTAINS "Prompt shown") OR '
             '(process == "tccd" AND eventMessage CONTAINS "AUTHREQ_PROMPTING") OR '
             '(process == "CoreServicesUIAgent" AND (eventMessage CONTAINS "startProgressForInfo" OR eventMessage CONTAINS "closeProgressForInfo"))')

    def __init__(self):
        self.lost = 0.0  # since when nobody followed the log for a while
        self.follow()
        self.progress: list[tuple[float, str]] = []  # when a line of macOS's "Verifying…" progress was read, and the line

    def follow(self) -> None:
        fake = os.environ.get("DEV_QUIET_TEST_ASKS")  # the quiet test's only doors: this and DEV_QUIET_TEST_MISSED stand in for the log
        cmd = ["/bin/sh", "-c", fake] if fake else ["/usr/bin/log", "stream", "--style", "compact", "--predicate", self.QUERY]
        self.log = subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, start_new_session=True)
        os.set_blocking(self.log.stdout.fileno(), False)
        self.text, self.began, self.sure = b"", time.time(), time.time()

    def verifying(self) -> tuple[str, bool]:
        """(what macOS asked meanwhile, whether the dialog that just came is its "Verifying…" progress for an app that is new to
        it, which asks nothing). The log hides which app. Its line comes a moment after the window, so this waits for it. One
        progress answers for one window: a second window needs its own."""
        since, asked = time.time() - 3, ""
        while not asked and time.time() < since + 4 and not any("closeProgress" in line for at, line in self.progress if at > since):
            time.sleep(0.05)
            asked = self.heard()
        progress = any(at > since and "startProgress" in line for at, line in self.progress)
        self.progress = []
        return asked, progress

    def heard(self) -> str:
        try:
            while more := os.read(self.log.stdout.fileno(), 65536):
                self.text += more
        except BlockingIOError:
            pass
        whole, _, self.text = self.text.rpartition(b"\n")
        asked = self.question(whole)
        if asked:
            return asked
        if self.log.poll() is None:
            self.sure = time.time()
        elif not os.environ.get("DEV_QUIET_TEST_ASKS") or os.environ.get("DEV_QUIET_TEST_MISSED"):
            self.lost = self.lost or self.sure
            if time.time() - self.began > 1:
                self.log.stdout.close()
                self.follow()
        return ""

    def missed(self) -> str:
        """The last look, once the run is over. What follows the log ends with a run that is stopped from outside (2026-12-25: that
        left a note, and nothing had been asked), so the log itself is asked for the time nobody followed it."""
        asked = self.heard()
        if asked or not self.lost:
            return asked
        since = time.strftime("%F %T", time.localtime(self.lost - 1))
        fake = os.environ.get("DEV_QUIET_TEST_MISSED")
        cmd = ["/bin/sh", "-c", fake] if fake else ["/usr/bin/log", "show", "--style", "compact", "--start", since, "--predicate", self.QUERY]
        try:
            said = subprocess.run(cmd, stdin=subprocess.DEVNULL, capture_output=True, timeout=60)
        except subprocess.TimeoutExpired:
            said = None
        # Without the log nobody would know.
        return self.question(said.stdout) if said and said.returncode == 0 else f"macOS's log can't be read from {since} on"

    def question(self, lines: bytes) -> str:
        for line in lines.decode(errors="replace").splitlines():
            if line[:2] == "20" and "ProgressForInfo" in line:
                self.progress.append((time.time(), line))
                continue
            # Its first line repeats the query.
            if line[:2] == "20" and any(w in line for w in self.WORDS) and not self.OWN_APP.search(line):
                return f"macOS asked the person something during the run: {line[:300]}"
        return ""

    def end(self) -> None:
        self.log.kill()
        self.log.wait()
        self.log.stdout.close()

def asked_note() -> str:
    """Where a run writes that macOS asked something. While it is there no run of this checkout starts, so a loop ends too."""
    fake = os.environ.get("DEV_QUIET_TEST_NOTE")
    if fake:
        return fake
    here = os.path.dirname(os.path.abspath(__file__))
    git = subprocess.run(["git", "-C", here, "rev-parse", "--absolute-git-dir"], capture_output=True, text=True).stdout.strip()
    return os.path.join(git, "macos-asked") if git else ""

class Quiet:
    def __init__(self, root: int, keychain_log: str, asks: Asks):
        self.asks = asks
        self.root, self.keychain_log = root, keychain_log
        self.front0 = front_app()
        self.dialogs0 = {w["id"] for w in self._windows() if w["owner"] in DIALOG_OWNERS}
        self.next_poll = self.next_apps = 0.0
        self.polls = self.front_changes = 0
        self.started, self.seen, self.not_ours = time.time(), {root}, set()
        self.last_front = self.front0[0]

    @staticmethod
    def _windows() -> list[dict]:
        fake = os.environ.get("DEV_QUIET_TEST_DIALOG_FILE")  # the quiet test's only door: the owner of a dialog that is up
        if fake:
            owner = open(fake).read().strip() if os.path.exists(fake) else ""
            return [{"pid": 1, "owner": owner, "id": 7, "alpha": 1.0, "where": "at 0,0"}] if owner else []
        try:
            return on_screen_windows()
        except RuntimeError:
            return []

    def ours(self, table: "dict[int, tuple[int, int, str]] | None" = None) -> set[int]:
        """The spawned group's session, plus every descendant of its leader (a helper that
        started a session of its own, as Chromium does for the hub, is still its child)."""
        table = procs() if table is None else table
        kids: dict[int, list[int]] = {}
        for pid, (ppid, _sid, _name) in table.items():
            kids.setdefault(ppid, []).append(pid)
        mine, todo = set(), [self.root]
        while todo:
            p = todo.pop()
            if p not in mine:
                mine.add(p)
                todo += kids.get(p, [])
        mine |= {pid for pid, (_ppid, sid, _name) in table.items() if sid == self.root}
        return mine

    @staticmethod
    def who(pid: int) -> str:
        try:
            c = subprocess.run(["ps", "-o", "command=", "-p", str(pid)], capture_output=True, text=True, timeout=5).stdout.strip()
        except Exception:  # noqa: BLE001
            c = ""
        return c[:160] or "gone"

    def check(self) -> str:
        """'' while quiet; otherwise what broke it. Polled every 0.5 s (lsappinfo every 2 s)."""
        asked = self.asks.heard()
        if asked:
            return self.note(asked)
        now = time.time()
        if now < self.next_poll:
            return ""
        self.next_poll, self.polls = now + 0.5, self.polls + 1
        table = procs()
        mine = self.ours(table)
        self.seen |= mine
        fpid, fname = front_app()
        if fpid != self.last_front:
            self.front_changes, self.last_front = self.front_changes + 1, fpid
        if fpid in mine:
            return f"pid {fpid} ({fname}) it started became the frontmost app (took focus): {self.who(fpid)}"
        for w in self._windows():
            if w["pid"] in mine:
                return f"pid {w['pid']} ({w['owner']}) it started has window {w['id']} on screen {w['where']}"
            if w["owner"] in DIALOG_OWNERS and w["id"] not in self.dialogs0 and w["id"] not in self.not_ours:
                if w["owner"] in CRASH_OWNERS:
                    crashed = self.crashed_since()
                    if not crashed & self.seen:
                        # A crash sheet for a process this run never started (macOS shows old ones late).
                        self.not_ours.add(w["id"])
                        continue
                    return f"a crash dialog appeared for pid(s) {sorted(crashed & self.seen)} it started"
                if w["owner"] == "CoreServicesUIAgent":
                    asked, progress = self.asks.verifying()
                    if asked:
                        return self.note(asked)
                    if progress:
                        self.not_ours.add(w["id"])
                        continue
                return self.note(f"a system dialog appeared during the run: {w['owner']} window {w['id']} (it cannot say whose)")
        if now >= self.next_apps:
            self.next_apps = now + (0 if TEST_APPS else 2.0)
            for pid, typ, checked_in in _apps():
                if pid in mine and typ == "Foreground" and not of_another(pid, checked_in):
                    return f"pid {pid} it started is a Foreground app (Dock icon): {self.who(pid)}"
        return self.provider(table, mine) or self.keychain()

    @staticmethod
    def note(why: str) -> str:
        path = asked_note()
        if path:
            with open(path, "a") as f:
                f.write(f"{time.strftime('%F %T')} {why}\n")
        return why

    def provider(self, table: dict[int, tuple[int, int, str]], mine: set[int]) -> str:
        """A provider CLI in the run's process tree: started by absolute path, past the PATH shims."""
        for pid in mine:
            name = table.get(pid, (0, 0, ""))[2]
            if name in PROVIDER_CLIS:
                return f"pid {pid} started the provider CLI {name} (test apps never run real providers): {self.who(pid)}"
        return ""

    def crashed_since(self) -> set[int]:
        """Pids of the crash reports written since the run started."""
        # The account's real home: under ./dev, HOME is the run's throwaway profile.
        d, out = os.path.join(pwd.getpwuid(os.getuid()).pw_dir, "Library/Logs/DiagnosticReports"), set()
        try:
            names = os.listdir(d)
        except OSError:
            return out
        for n in names:
            f = os.path.join(d, n)
            try:
                if not n.endswith(".ips") or os.path.getmtime(f) < self.started - 1:
                    continue
                m = re.search(r'"pid" : (\d+)', open(f, errors="replace").read(4096))
            except OSError:
                continue
            if m:
                out.add(int(m.group(1)))
        return out

    def keychain(self) -> str:
        try:
            kc = open(self.keychain_log).read().strip()
        except OSError:
            kc = ""
        if not kc:
            return ""
        first = kc.splitlines()[0][:200]
        return f"it ran a provider CLI via PATH: {first}" if first.startswith("provider ") else f"it called the keychain CLI: {first}"

    def summary(self, verdict: str) -> str:
        f1 = front_app()
        return (f"dev: quiet: {verdict or 'ok'}; front app before {self.front0[1]} (pid {self.front0[0]}), after {f1[1]} (pid {f1[0]}); "
                f"{self.front_changes} front change(s) during the run, by this run: {1 if verdict else 0} breach(es); {self.polls} polls")

def keychain_log() -> str:
    fd, path = tempfile.mkstemp(prefix="dev-quiet-keychain.")
    os.close(fd)
    return path

def do_wait(timeout_s: float, logfile: str, cmd: list[str]) -> int:
    note = asked_note()
    if note and os.path.exists(note):
        print(f"dev-launch: not started: macOS asked the person something in an earlier run of this checkout ({note}):\n{open(note).read()}"
              "Find out whether that run did it and mend it; only then remove that file.", file=sys.stderr)
        return QUIET_RC
    out = open(logfile, "ab") if logfile != "-" else None
    kc = keychain_log()
    asks = Asks()
    stop = {"sig": 0}  # listened for before the start: a stop in its first moment left the child running
    def on_signal(signum, _frame):
        stop["sig"] = signum
    old = {s: signal.signal(s, on_signal) for s in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)}
    child = subprocess.Popen(cmd, stdout=out, stderr=out, cwd=os.environ.get("DEV_LAUNCH_CWD") or None, start_new_session=True,
                             env=quiet_env(os.environ, kc))
    quiet = Quiet(child.pid, kc, asks)
    verdict, over = "", False
    started = time.time()
    owner = int(os.environ.get("DEV_OWNER_PID") or 0)
    dev = os.getppid()
    try:
        while True:
            rc = child.poll()
            if rc is not None:
                asked, over = asks.missed(), True
                verdict = quiet.note(asked) if asked else quiet.keychain()
                if verdict:
                    print(f"dev-launch: not quiet: {verdict}", file=sys.stderr)
                    return QUIET_RC
                # The run is over, so the entry is final: a dev/test binary that checked in
                # Foreground leaves a stale record behind (quitting does not remove it) that
                # can hang the next launch of Intra. It is a failure even though it exited.
                registered = foreground_record(cmd[0])
                if registered == "Foreground":
                    print(f"dev-launch: not quiet: {os.path.basename(cmd[0])} registered in LaunchServices as a Foreground app "
                          f"(it exited; the stale record must not stay): give the binary LSBackgroundOnly", file=sys.stderr)
                    return QUIET_RC
                return rc if rc >= 0 else 128 - rc
            verdict = quiet.check() if quiet else ""
            if verdict:
                print(f"dev-launch: not quiet: {verdict}; killing process group {child.pid}", file=sys.stderr)
                kill_group(child.pid)
                return QUIET_RC
            if (owner > 1 and not alive(owner)) or os.getppid() != dev:
                print(f"dev-launch: the shell that started this (pid {owner}) is gone; killing process group {child.pid}", file=sys.stderr)
                kill_group(child.pid)
                return 129
            if stop["sig"]:
                print(f"dev-launch: signal {stop['sig']}, killing process group {child.pid}", file=sys.stderr)
                kill_group(child.pid)
                return 128 + stop["sig"]
            if timeout_s > 0 and time.time() - started > timeout_s:
                print(f"dev-launch: timeout {timeout_s:.0f}s, killing process group {child.pid}", file=sys.stderr)
                kill_group(child.pid, grace=3.0)
                return 124
            time.sleep(0.05)
    finally:
        # One that was stopped is over too.
        if not verdict and not over and (asked := asks.missed()):
            print(f"dev-launch: not quiet: {quiet.note(asked)}", file=sys.stderr)
        for s, h in old.items():
            signal.signal(s, h)
        asks.end()
        # A quiet run says nothing; a breach (or DEV_QUIET_REPORT=1) prints the full account.
        if quiet and (verdict or os.environ.get("DEV_QUIET_REPORT") == "1"):
            print(quiet.summary(verdict), file=sys.stderr)
        try:
            os.unlink(kc)
        except OSError:
            pass
        if out:
            out.close()

def main() -> int:
    args = sys.argv[1:]
    if args[:1] == ["env"]:
        print_env_exports()
        return 0
    if args[:1] == ["chromium-flags"]:
        print(" ".join(CHROMIUM_QUIET_FLAGS))
        return 0
    if len(args) < 4:
        print("usage: dev-launch.py wait <timeout-s> <logfile|-> -- <cmd...>", file=sys.stderr)
        return 2
    mode, timeout_s = args[0], float(args[1])
    rest = args[2:]
    if "--" not in rest:
        print("dev-launch: missing --", file=sys.stderr)
        return 2
    sep = rest.index("--")
    mid, cmd = rest[:sep], rest[sep + 1:]
    if not cmd:
        print("dev-launch: empty command", file=sys.stderr)
        return 2
    if mode == "wait":
        return do_wait(timeout_s, mid[0], cmd)
    print(f"dev-launch: unknown mode {mode}", file=sys.stderr)
    return 2

if __name__ == "__main__":
    sys.exit(main())
