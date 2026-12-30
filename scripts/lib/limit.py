"""The time limits of every kind of test, and the clock they go by: the hub's tests (scripts/hub-run.py) and all that uses this.

The clock counts a test's own time: while something it started is ready to run and gets no processor, it stands still, so a slow
Mac makes no test red. A test ends when
  - it stood still: for STILL seconds nothing of it ran, was ready to run, began or said a word: it waits for what never comes;
  - its own time is over OWN: it moves, and never arrives;
  - HARD seconds went by, whatever they were.
All it started goes with it, also what left its group or lost its parent: every process inherits INTRA_TEST_MARK."""
import collections
import ctypes
import os
import signal
import subprocess
import sys
import time
import uuid

Limit = collections.namedtuple("Limit", "still own hard")


def of(kind, *limit):
    """The limits of a kind; only the proof (scripts/limit-test.sh) names others."""
    return Limit(*(map(float, os.environ[f"INTRA_LIMIT_{kind}"].split()) if f"INTRA_LIMIT_{kind}" in os.environ else limit))


HUB = of("HUB", 20, 60, 600)
SLOW = 10  # own seconds: a test over it is a flaw

MARK = "INTRA_TEST_MARK"
TICK = 0.2
IDLE = 0.02  # of a processor: what a program uses that only looks again and again
MAC = sys.platform == "darwin"
_proc = ctypes.CDLL("/usr/lib/libproc.dylib") if MAC else None
_libc = ctypes.CDLL(None)


def _abs():
    base = (ctypes.c_uint32 * 2)()
    _libc.mach_timebase_info(base)
    return base[0] / base[1] / 1e9


SECOND = _abs() if MAC else 1 / os.sysconf("SC_CLK_TCK")


def everyone():
    room = (ctypes.c_int32 * 16384)()
    return set(room[: _proc.proc_listallpids(room, ctypes.sizeof(room))]) - {0}


def born(pid):
    """(parent, when it began), or None."""
    info = (ctypes.c_uint8 * 136)()  # proc_bsdinfo
    if _proc.proc_pidinfo(pid, 3, 0, info, 136) != 136:
        return None
    return int.from_bytes(info[16:20], "little"), bytes(info[120:136])


def used(pid):
    """(processor seconds, whether a thread of it is ready to run or runs), or None."""
    usage, task = (ctypes.c_uint64 * 48)(), (ctypes.c_int32 * 24)()
    if _proc.proc_pid_rusage(pid, 4, usage) or _proc.proc_pidinfo(pid, 4, 0, task, 96) != 96:
        return None
    return (usage[2] + usage[3]) * SECOND, task[22] > 0


def marked(pid):
    """The mark a process inherited, or ''."""
    size, name = ctypes.c_size_t(0), (ctypes.c_int * 3)(1, 49, pid)  # KERN_PROCARGS2
    if _libc.sysctl(name, 3, None, ctypes.byref(size), None, 0) or not size.value:
        return ""
    room = ctypes.create_string_buffer(size.value)
    if _libc.sysctl(name, 3, room, ctypes.byref(size), None, 0):
        return ""
    _, found, rest = room.raw[: size.value].partition(b"\0" + MARK.encode() + b"=")
    return rest.partition(b"\0")[0].decode(errors="replace") if found else ""


def _stat(pid):
    """/proc's fields after the name, which may hold any byte: the state is the first."""
    try:
        with open(f"/proc/{pid}/stat", "rb") as file:
            return file.read().rpartition(b")")[2].split()
    except OSError:
        return None


def _everyone_linux():
    return {int(one) for one in os.listdir("/proc") if one.isdigit()}


def _born_linux(pid):
    said = _stat(pid)
    return (int(said[1]), said[19]) if said else None


def _used_linux(pid):
    said = _stat(pid)
    return ((int(said[11]) + int(said[12])) * SECOND, said[0] == b"R") if said else None


def _marked_linux(pid):
    try:
        with open(f"/proc/{pid}/environ", "rb") as file:
            _, found, rest = (b"\0" + file.read()).partition(b"\0" + MARK.encode() + b"=")
    except OSError:
        return ""
    return rest.partition(b"\0")[0].decode(errors="replace") if found else ""


if not MAC:
    everyone, born, used, marked = _everyone_linux, _born_linux, _used_linux, _marked_linux


class Watch:
    """One look at all processes for every test that runs, a few times a second."""

    def __init__(self):
        self.known, self.tests = {}, set()

    def look(self):
        now = everyone()
        for pid in self.known.keys() - now:
            del self.known[pid]
        fresh = {}
        for pid in now - self.known.keys():
            if one := born(pid):
                fresh[pid] = self.known[pid] = one
        for test in self.tests:
            test.adopt(fresh)
        homeless = [pid for pid, (parent, _) in fresh.items() if parent == 1]
        marks = {test.mark: test for test in self.tests}
        for pid in homeless if marks else ():
            if test := marks.get(marked(pid)):
                test.adopt({pid: fresh[pid]}, True)
        for test in list(self.tests):
            test.tick()


class Test:
    """A command under a limit. `why` says what ended it, when not itself."""

    def __init__(self, watch, command, limit, said, ask=None, **how):
        self.watch, self.limit, self.said, self.ask = watch, limit, said, ask
        self.mark = uuid.uuid4().hex
        self.began = self.at = self.moved = time.monotonic()
        self.own, self.why, self.rc = 0.0, "", None
        self.recent, self.length = collections.deque(), 0
        with open(said, "wb") as out:
            self.child = subprocess.Popen(command, stdin=subprocess.DEVNULL, stdout=out, stderr=out, start_new_session=True, **{**how, "env": {**how.get("env", os.environ), MARK: self.mark}})
        self.mine, self.cpu = {self.child.pid: born(self.child.pid)}, {}
        watch.tests.add(self)

    @property
    def wall(self):
        return self.at - self.began

    def adopt(self, fresh, sure=False):
        more = True
        while more:
            more = {pid: one for pid, one in fresh.items() if pid not in self.mine and (sure or one[0] in self.mine)}
            self.mine.update(more)
            if more:
                self.moved = time.monotonic()

    def tick(self):
        now, before = time.monotonic(), self.at
        self.at = now
        ran, ready = 0.0, False
        for pid in list(self.mine):
            if pid not in self.watch.known:
                self.cpu.pop(pid, None)
                if pid != self.child.pid:
                    del self.mine[pid]
                continue
            if one := used(pid):
                ran += one[0] - self.cpu.get(pid, one[0])
                self.cpu[pid] = one[0]
                ready = ready or one[1]
        self.own += min(now - before, ran) if ready else now - before
        # What used the processor of late, so that one that only looks again and again is no movement.
        self.recent.append((now, ran))
        while self.recent[0][0] < now - 5:
            self.recent.popleft()
        length = os.stat(self.said).st_size
        if ready or length != self.length or sum(ran for _, ran in self.recent) > IDLE * 5:
            self.moved = now
        self.length = length
        self.rc = self.child.poll()
        if self.rc is not None:
            self.watch.tests.discard(self)
        elif now - self.moved > self.limit.still:
            self.end(f"stood still for {self.limit.still:.0f} s")
        elif self.own > self.limit.own:
            self.end(f"over its {self.limit.own:.0f} s")
        elif self.wall > self.limit.hard:
            self.end(f"not over after {self.limit.hard:.0f} s")

    def end(self, why):
        self.why = why
        self.watch.tests.discard(self)
        if self.ask:  # it says where it stands before it goes
            self.child.send_signal(self.ask)
            try:
                self.child.wait(5)
            except subprocess.TimeoutExpired:
                pass
        self.kill()
        self.rc = self.child.wait()

    def left(self):
        """What it started and still lives."""
        return [pid for pid, one in self.mine.items() if pid != self.child.pid and one and born(pid) and born(pid)[1] == one[1]]

    def kill(self):
        for _ in range(3):  # one may begin another as it goes
            self.watch.known.clear()
            alive = {pid: born(pid) for pid in everyone()}
            self.adopt({pid: one for pid, one in alive.items() if one})
            self.adopt({pid: one for pid, one in alive.items() if one and one[0] == 1 and marked(pid) == self.mark}, True)
            going = self.left() + ([self.child.pid] if self.child.poll() is None else [])
            if not going:
                return
            for pid in going:
                try:
                    os.kill(pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
            time.sleep(0.05)
