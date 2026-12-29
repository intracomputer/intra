#!/usr/bin/env python3
# run-guard.py: the folder of a ./dev run, and the processes it leaves.
#
#   start <owner-pid> <label> [<parent-pid>]
#                               makes the run's folder <runs>/<id>/ (tmp/ inside is the run's
#                               TMPDIR) and prints it. ./dev removes it when the run passed;
#                               one that failed or was killed stays a day (scripts/reap.sh).
#   detach -- <cmd...>          runs cmd outside the run, with a TMPDIR that is not the run's:
#                               for background work ./dev starts on purpose (a reap).
#   survivors <run-dir> <pid>   ./dev check's last step: every process the run started that is
#                               still alive besides <pid> (the ./dev shell) is printed and
#                               stopped, and the exit is 1.
#
# The root is /Volumes/IntraWork/runs (INTRA_RUN_ROOT overrides; the system temp folder when
# the volume is missing). Short on purpose: Unix socket paths under it stay far below 104.
import ctypes
import os
import signal
import struct
import subprocess
import sys
import time

UID = os.getuid()

_libproc = ctypes.CDLL("/usr/lib/libproc.dylib")
_libc = ctypes.CDLL(None)
_BSDINFO = 136  # struct proc_bsdinfo


def sys_temp() -> str:
    try:
        t = subprocess.run(["getconf", "DARWIN_USER_TEMP_DIR"], capture_output=True, text=True, timeout=5).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        t = ""
    return (t or "/tmp").rstrip("/")


def runs_root() -> str:
    r = os.environ.get("INTRA_RUN_ROOT")
    if r:
        return r
    if os.path.isdir("/Volumes/IntraWork"):
        return "/Volumes/IntraWork/runs"
    return os.path.join(sys_temp(), "intra-runs")


def procs() -> dict:
    """pid -> (ppid, pgid, start_us, comm) for this user's processes, one libproc pass."""
    n = _libproc.proc_listallpids(None, 0)
    buf = (ctypes.c_int * (n + 512))()
    n = _libproc.proc_listallpids(buf, ctypes.sizeof(buf))
    info = ctypes.create_string_buffer(_BSDINFO)
    out = {}
    for i in range(max(n, 0)):
        pid = buf[i]
        if pid <= 1:
            continue
        if _libproc.proc_pidinfo(pid, 3, ctypes.c_uint64(0), info, _BSDINFO) != _BSDINFO:
            continue
        raw = info.raw
        ppid, uid = struct.unpack_from("<II", raw, 16)
        if uid != UID:
            continue
        pgid = struct.unpack_from("<I", raw, 100)[0]
        sec, usec = struct.unpack_from("<QQ", raw, 120)
        comm = raw[48:64].split(b"\0")[0].decode(errors="replace")
        out[pid] = (ppid, pgid, sec * 1_000_000 + usec, comm)
    return out


def start_of(pid: int, table=None):
    t = table if table is not None else procs()
    p = t.get(pid)
    return p[2] if p else None


def argv_of(pid: int) -> str:
    """The command line (KERN_PROCARGS2; macOS no longer shows other processes' env)."""
    mib = (ctypes.c_int * 3)(1, 49, pid)
    size = ctypes.c_size_t(0)
    if _libc.sysctl(mib, 3, None, ctypes.byref(size), None, 0) != 0 or size.value < 8:
        return ""
    buf = ctypes.create_string_buffer(size.value)
    if _libc.sysctl(mib, 3, buf, ctypes.byref(size), None, 0) != 0:
        return ""
    raw = buf.raw[: size.value]
    argc = struct.unpack_from("<i", raw, 0)[0]
    rest = raw[4:]
    exe_end = rest.find(b"\0")
    rest = rest[exe_end:].lstrip(b"\0")
    parts = rest.split(b"\0")[:argc]
    return " ".join(p.decode(errors="replace") for p in parts)


def alive(pid: int, start, table) -> bool:
    p = table.get(pid)
    return bool(p) and (start is None or p[2] == start)


def read_pairs(path: str) -> dict:
    out = {}
    try:
        for line in open(path):
            f = line.split()
            if f and f[0].isdigit():
                out[int(f[0])] = int(f[1]) if len(f) > 1 and f[1].isdigit() else None
    except OSError:
        pass
    return out


def write_atomic(path: str, text: str) -> None:
    tmp = f"{path}.{os.getpid()}.tmp"
    try:
        with open(tmp, "w") as f:
            f.write(text)
        os.rename(tmp, path)
    except OSError:
        pass


class Tracker:
    """The run's processes: descendants of the owner, kept once reparented; the members of any
    process group a recorded process leads (./dev leads its own group, so a child that orphans
    itself at once is still the run's); and, at teardown, any process whose command line names
    the run's own folder (a hub's --root, an app's profile). Detached pids are never
    taken."""

    def __init__(self, run: str, owner: int, owner_start):
        self.run = run
        self.owner, self.owner_start = owner, owner_start
        self.tracked = dict(read_pairs(os.path.join(run, "procs")))
        self.groups = set()
        self.written = None
        self.new = []

    def excluded(self) -> set:
        return set(read_pairs(os.path.join(self.run, "detached")).keys()) | {os.getpid()}

    def scan(self, table, by_argv: bool = False) -> None:
        self.new = []
        for pid, st in list(self.tracked.items()):
            if not alive(pid, st, table):
                del self.tracked[pid]
        skip = self.excluded()
        for pid in skip:
            self.tracked.pop(pid, None)
        kids, members = {}, {}
        for pid, (ppid, pgid, _st, _c) in table.items():
            kids.setdefault(ppid, []).append(pid)
            members.setdefault(pgid, []).append(pid)
        todo = list(self.tracked)
        if alive(self.owner, self.owner_start, table):
            todo.append(self.owner)
            if table[self.owner][1] == self.owner:
                self.groups.add(self.owner)
        if by_argv:
            mark = self.run + "/"
            for pid in table:
                if pid not in self.tracked and pid not in skip and pid != self.owner and mark in argv_of(pid):
                    todo.append(pid)
                    self.tracked[pid] = table[pid][2]
                    self.new.append(pid)
        seen = set()
        while todo:
            pid = todo.pop()
            if pid in seen:
                continue
            seen.add(pid)
            nxt = list(kids.get(pid, ()))
            if table.get(pid) and table[pid][1] == pid:
                self.groups.add(pid)
            if pid in self.groups:
                nxt += members.get(pid, ())
            for c in nxt:
                if c in skip or c == self.owner or c in seen:
                    continue
                if c not in self.tracked:
                    self.tracked[c] = table[c][2]
                    self.new.append(c)
                todo.append(c)
        text = "".join(f"{p} {s}\n" for p, s in sorted(self.tracked.items()))
        if text != self.written:
            write_atomic(os.path.join(self.run, "procs"), text)
            self.written = text

    def stop_all(self, budget: float = 20.0) -> tuple:
        """TERM every recorded process (and what they start meanwhile), KILL after 3 s."""
        termed, killed, signalled = {}, set(), set()
        deadline = time.time() + budget
        first = True
        while True:
            table = procs()
            self.scan(table, by_argv=first)
            first = False
            live = [p for p in self.tracked if table.get(p) and table[p][3] != "rm"]
            if not live:
                break
            now = time.time()
            for p in live:
                st = self.tracked[p]
                if not alive(p, st, table):
                    continue
                try:
                    if p not in termed:
                        os.kill(p, signal.SIGTERM)
                        termed[p] = now
                        signalled.add(p)
                    elif now - termed[p] > 3 or now > deadline:
                        os.kill(p, signal.SIGKILL)
                        killed.add(p)
                except (ProcessLookupError, PermissionError):
                    pass
            if now > deadline + 2:
                break
            time.sleep(0.1)
        return len(signalled), len(killed)


def owner_of(run: str, name: str = "owner"):
    o = read_pairs(os.path.join(run, name))
    return next(iter(o.items())) if o else (None, None)


def cmd_start(owner: int, label: str, parent: int = 0) -> int:
    root = runs_root()
    os.makedirs(root, exist_ok=True)
    rid = f"{owner}-{os.urandom(3).hex()}"
    run = os.path.join(root, rid)
    os.makedirs(os.path.join(run, "tmp"))
    write_atomic(os.path.join(run, "owner"), f"{owner} {start_of(owner) or ''}\n")
    write_atomic(os.path.join(run, "label"), label + "\n")
    if parent > 1:
        write_atomic(os.path.join(run, "parent"), f"{parent} {start_of(parent) or ''}\n")
    print(run)
    return 0


def cmd_detach(cmd: list, run=None) -> int:
    run = os.environ.get("INTRA_RUN_DIR", "") if run is None else run
    pid = os.fork()
    if pid:
        os.waitpid(pid, 0)
        return 0
    os.setsid()
    if os.fork():
        os._exit(0)
    if run:
        try:
            with open(os.path.join(run, "detached"), "a") as f:
                f.write(f"{os.getpid()}\n")
        except OSError:
            pass
    devnull = os.open(os.devnull, os.O_RDWR)
    for fd in (0, 1, 2):
        os.dup2(devnull, fd)
    env = dict(os.environ)
    env.pop("INTRA_RUN_DIR", None)
    env["TMPDIR"] = sys_temp()  # the run's own goes with the run
    try:
        os.execvpe(cmd[0], cmd, env)
    finally:
        os._exit(127)


def cmd_survivors(run: str, keep_pid: int) -> int:
    table = procs()
    owner, ostart = owner_of(run)
    tr = Tracker(run, owner or keep_pid, ostart)
    tr.scan(table)
    me = os.getpid()
    left = {p: s for p, s in tr.tracked.items() if p not in (keep_pid, me) and table.get(p) and table[p][3] != "rm"}
    if not left:
        return 0
    print(f"dev: this run left {len(left)} process(es) running; a run must end everything it starts:", file=sys.stderr)
    for p in sorted(left):
        print(f"dev:   pid {p} (parent {table[p][0]}): {argv_of(p)[:200]}", file=sys.stderr)
    tr.tracked = left
    tr.owner_start = -1
    tr.stop_all(budget=5)
    return 1


def main() -> int:
    a = sys.argv[1:]
    if not a:
        print(__doc__ or "usage: run-guard.py start|detach|survivors", file=sys.stderr)
        return 2
    if a[0] == "start" and len(a) in (3, 4):
        return cmd_start(int(a[1]), a[2], int(a[3]) if len(a) == 4 else 0)
    if a[0] == "detach" and len(a) >= 3 and a[1] == "--":
        return cmd_detach(a[2:])
    if a[0] == "survivors" and len(a) == 3:
        return cmd_survivors(a[1], int(a[2]))
    print("usage: run-guard.py start <owner-pid> <label> [<parent-pid>] | detach -- <cmd...> | survivors <run-dir> <pid>", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
