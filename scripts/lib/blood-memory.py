"""blood-memory.py <name> <blood> <args...>: runs one Blood command so that all of them together never freeze the Mac.

Every Blood command of every checkout goes through here (scripts/blood.sh). A command begins as soon as the memory it needs is
there: none waits for its turn, for a core or for another checkout. (Three used to run at a time, and a build of half a
gigabyte once waited 21 minutes for them, with 16 GB free.) One waits, and says so in a line, only while the Mac has less than
the most this one took in its last RUNS runs under its name and what the running ones still grow by. Nothing is kept to spare on a
Mac, whose own answer to too much is below. (6 GB were: a build of 7.9 once waited with 8.0 to hand and 70% free by macOS.) One never seen counts as the greatest of its package, or as 8 GB. Those that wait have no order: whichever fits first
begins, until one has waited PATIENT seconds: then none that came after it begins before it. (Small ones once kept the room of a
large one for 34 minutes, and four more waited for what it made.) When the Mac swaps in earnest all the same, the youngest starts
again later, with what it needs. A process over 16 GB says so, as a sign to look; it goes on. One that used HUNG seconds of processor is Blood going round for ever, and is ended with those words.

Its files say who waits, for the budget of a step (ops/bin/with-timeout), in which that time does not count: <pid> with "pid": 0
waits for memory, and takes-<pid> has the "key" of what another one makes for it.

What the Mac has left is what macOS itself says is free (`memory_pressure`): what it drops or compresses at once counts. (Our own sum of
free, purgeable and inactive pages said 21 GB while macOS said 41, and a build of 8 waited 198 s, 2027-01-01.) What a command takes is what `footprint` says
(compressed pages too), not RSS, which hid 27 GB.
"""

import ctypes
import fcntl
import glob
import json
import os
import resource
import signal
import subprocess
import sys
import time

GB = 2**30
MAC = sys.platform == "darwin"
# A cloud machine has 16 GB and nobody's apps beside us. The greatest command there took 3 GB (plugins/agents, 2026-12-24).
SPARE = float(os.environ.get("INTRA_BLOOD_SPARE_GB") or (0 if MAC else 2)) * GB
UNSEEN = (8 if MAC else 3) * GB
# After a join a build takes many times what it takes after a small change. Remembered for longer (a tenth less each run), that one
# kept the small ones after it waiting for memory they never took.
RUNS = 3
LOOK_AT = float(os.environ.get("INTRA_BLOOD_LOOK_GB") or 16) * GB
# The slowest real one, the window's library for shipping from an empty store, takes 514 (2026-12-25). By processor and not by the clock,
# so that a busy Mac ends nothing.
HUNG = float(os.environ.get("INTRA_BLOOD_HUNG_S") or 1800)
PATIENT = float(os.environ.get("INTRA_BLOOD_PATIENT_S") or 120)
SWAPS = 1 * GB  # written to the disk in SWAP_TIME seconds
SWAP_TIME = 5
# The memory test's own small Mac, in which only its commands are.
PRETEND = float(os.environ.get("INTRA_BLOOD_PRETEND_GB") or 0) * GB
FOLDER = os.environ.get("INTRA_BLOOD_MEMORY") or os.path.expanduser("~/Library/Caches/intra-blood/memory")
LOOK = 0.25
libproc = ctypes.CDLL("/usr/lib/libproc.dylib") if MAC else None
libc = ctypes.CDLL("/usr/lib/libSystem.dylib") if MAC else None


class Pages(ctypes.Structure):
    """vm_statistics64"""

    _fields_ = [(name, ctypes.c_uint32) for name in ("free", "active", "inactive", "wired")]
    _fields_ += [(name, ctypes.c_uint64) for name in ("zeroed", "reactivated", "pageins", "pageouts", "faults", "copied", "lookups", "hits", "purges")]
    _fields_ += [(name, ctypes.c_uint32) for name in ("purgeable", "speculative")]
    _fields_ += [(name, ctypes.c_uint64) for name in ("decompressed", "compressed", "swapins", "swapouts")]
    _fields_ += [(name, ctypes.c_uint32) for name in ("compressor", "throttled", "files", "anonymous")]
    _fields_ += [("uncompressed", ctypes.c_uint64)]


def sizes_in(path):
    """The numbers of a file of Linux's /proc by name, those in kB as bytes; none when its process is gone."""
    try:
        with open(path) as file:
            words = [line.replace(":", " ").split() for line in file]
    except OSError:
        return {}
    return {w[0]: int(w[1]) * (1024 if w[2:] == ["kB"] else 1) for w in words if len(w) > 1 and w[1].isdigit()}


def children(pid):
    found = []
    for path in glob.glob("/proc/[0-9]*/stat"):
        try:
            with open(path) as file:
                # After the name, which may hold anything: the state, then the parent.
                parent = file.read().rpartition(")")[2].split()[1]
        except OSError:
            continue
        if int(parent) == pid:
            found.append(int(path.split("/")[2]))
    return found


def mac():
    """(what the Mac can give at once, what it ever wrote to swap)"""
    if not MAC:
        return sizes_in("/proc/meminfo")["MemAvailable"], sizes_in("/proc/vmstat")["pswpout"] * os.sysconf("SC_PAGE_SIZE")
    pages, words = Pages(), ctypes.c_uint32(ctypes.sizeof(Pages) // 4)
    if libc.host_statistics64(libc.mach_host_self(), 4, ctypes.byref(pages), ctypes.byref(words)):
        sys.exit("blood-memory.py: macOS does not say what memory is left")
    return sysctl("kern.memorystatus_level") * sysctl("hw.memsize") // 100, pages.swapouts * os.sysconf("SC_PAGE_SIZE")


def sysctl(name):
    """A number macOS keeps under this name."""
    value, size = ctypes.c_uint64(), ctypes.c_size_t(8)
    if libc.sysctlbyname(name.encode(), ctypes.byref(value), ctypes.byref(size), None, ctypes.c_size_t(0)):
        sys.exit(f"blood-memory.py: macOS does not say {name}")
    return value.value


def footprint(pid):
    """(now, the most it ever was), of a process of ours; (0, 0) when it is gone."""
    if not MAC:
        has = sizes_in(f"/proc/{pid}/status")
        now = has.get("RssAnon", 0) + has.get("VmSwap", 0)
        # VmHWM counts file pages too, so the peak is only as good as the looks at it (watch).
        return now, now
    usage = (ctypes.c_uint64 * 64)()  # rusage_info_v4: two words of uuid, then its fields
    return (usage[9], usage[30]) if libproc.proc_pid_rusage(pid, 4, ctypes.byref(usage)) == 0 else (0, 0)


def processor(pid):
    """The seconds of processor a process of ours has used; 0 when it is gone."""
    if not MAC:
        try:
            with open(f"/proc/{pid}/stat") as file:
                return sum(map(int, file.read().rpartition(")")[2].split()[11:13])) / os.sysconf("SC_CLK_TCK")
        except OSError:
            return 0
    usage, ticks = (ctypes.c_uint64 * 64)(), (ctypes.c_uint32 * 2)()
    libc.mach_timebase_info(ticks)
    return (usage[2] + usage[3]) * ticks[0] / ticks[1] / 1e9 if libproc.proc_pid_rusage(pid, 4, ctypes.byref(usage)) == 0 else 0


def pids(ask, *of):
    room = (ctypes.c_int * 8192)()
    return room[: max(0, ask(*of, room, ctypes.sizeof(room)))]


def tree(pid):
    """A process and all it started."""
    found, left = set(), [pid]
    while left:
        one = left.pop()
        if one not in found:
            found.add(one)
            left += pids(libproc.proc_listchildpids, one) if MAC else children(one)
    return found


class Book:
    """The commands that run or wait, a small file each, changed by one at a time and never held while one waits."""

    def __enter__(self):
        os.makedirs(FOLDER, exist_ok=True)
        self.lock = open(f"{FOLDER}/lock", "w")
        fcntl.flock(self.lock, fcntl.LOCK_EX)
        self.all = {}
        for name in os.listdir(FOLDER):
            pid = name.removeprefix("takes-")
            if pid.isdigit():
                try:
                    os.kill(int(pid), 0)
                    if pid == name:
                        with open(f"{FOLDER}/{name}") as file:
                            self.all[int(name)] = json.load(file)
                except (OSError, ValueError):
                    os.unlink(f"{FOLDER}/{name}")  # its command was killed
        return self

    def __exit__(self, *_):
        self.lock.close()

    def write(self, entry, of=""):
        write(f"{FOLDER}/{of}{os.getpid()}", json.dumps(entry))


def known(path):
    """The numbers in a file of the book, the newest last."""
    try:
        with open(path) as file:
            return [float(one) for one in file.read().split()]
    except (OSError, ValueError):
        return []


def write(path, text):
    """In one move: who reads it without the lock never finds half of it."""
    with open(f"{path}.{os.getpid()}.new", "w") as file:
        file.write(text)
    os.rename(f"{path}.{os.getpid()}.new", path)


def last_time(name, took=None):
    """The most a command of this name took in its last runs; with `took`, one more run."""
    path = f"{FOLDER}/last-{''.join(c if c.isalnum() else '-' for c in name)}"
    runs = known(path)
    if took is None:
        # A part of a package's tests: `test ui/app 3`.
        whole = path.rstrip("0123456789")
        parts = [whole.rstrip("-"), *glob.glob(f"{whole}[0-9]*[0-9]"), *glob.glob(f"{whole}[0-9]")] if name[-1].isdigit() else []
        return max(runs or sum(map(known, parts), []) or [UNSEEN])
    write(path, " ".join(map(str, [*runs, took][-RUNS:])))


def room(others):
    """What is left for one more, the growth the running ones still have to come taken off; None when nothing else runs."""
    grows, holds = 0, 0
    for one in others:
        if one["pid"]:
            sizes = [footprint(p) for p in tree(one["pid"])]
            holds += sum(now for now, _ in sizes)
            # Once at its greatest it grows no more.
            grows += max(0, one["needs"] - max(sum(now for now, _ in sizes), *(peak for _, peak in sizes)))
    if not any(one["pid"] for one in others):
        return None
    return (PRETEND - holds if PRETEND else mac()[0]) - grows


def first(others, since):
    """The one that came before and has waited too long to be passed; the oldest of all has none, so one can always begin."""
    now = time.time()
    return min((one for one in others if not one["pid"] and one["since"] < since and now - one["since"] > PATIENT), key=lambda one: one["since"], default=None)


def say(text):
    # blood.sh keeps what Blood says for the end; the person reads this one now, on 3.
    try:
        os.write(3, f"blood: {text}\n".encode())
    except OSError:
        print(f"blood: {text}", file=sys.stderr, flush=True)


def left():
    """What started this is gone (blood.sh, stopped), so nobody waits for its answer."""
    try:
        os.kill(int(os.environ.get("INTRA_BLOOD_RUN") or os.getpid()), 0)
    except ProcessLookupError:
        return True
    return False


def end(child):
    for sig, within in ((signal.SIGTERM, 2), (signal.SIGKILL, 10)):
        for pid in tree(child.pid):
            try:
                os.kill(pid, sig)
            except OSError:
                pass
        try:
            return child.wait(within)
        except subprocess.TimeoutExpired:
            pass


def watch(child, name, since):
    """Until it ends: (its exit, the most it took), and no exit when it has to start again."""
    most, looks, said, wrote = 0, 0, False, [0 if PRETEND else mac()[1]]
    while True:
        try:
            rc = child.wait(LOOK)
            # Over before the first look: what the system says it held. (As nothing, it counted as never seen, and booked 8 GB the next time.)
            return rc, most or resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss * (1 if MAC else 1024)
        except subprocess.TimeoutExpired:
            pass
        if left():
            end(child)
            return 143, most
        sizes = [footprint(pid) for pid in tree(child.pid)]
        most = max(most, sum(now for now, _ in sizes))
        if not said and max(peak for _, peak in sizes) > LOOK_AT:
            said = True
            say(f"{name}: one process passed {LOOK_AT / GB:g} GB; it goes on, but look at why")
        looks += 1
        if looks % 4:
            continue
        # A look a second.
        if max(map(processor, tree(child.pid))) > HUNG:
            end(child)
            say(f"{name}: Blood itself hung and was stopped after {HUNG:g} s of processor. That says nothing of your change. If it comes again, tell who looks after the tests")
            return 124, most
        wrote = (wrote + [0 if PRETEND else mac()[1]])[-SWAP_TIME - 1 :]
        if wrote[-1] - wrote[0] < SWAPS and not PRETEND:
            continue
        with Book() as book:
            now = {pid: (one["since"], sum(footprint(p)[0] for p in tree(one["pid"]))) for pid, one in book.all.items() if one["pid"]}
            if PRETEND and sum(size for _, size in now.values()) <= PRETEND:
                continue
            # One at a time: what it gives back has to show first.
            if len(now) > 1 and max((since, pid) for pid, (since, _) in now.items())[1] == os.getpid() and time.time() - max(known(f"{FOLDER}/swapped") or [0]) > SWAP_TIME * 2:
                end(child)
                write(f"{FOLDER}/swapped", str(time.time()))
                return None, most


def main():
    name, *command = sys.argv[1:]
    if name == "--want":  # by blood-kept.py, while another command makes `key`
        with Book() as book:
            book.write({"key": command[0]}, "takes-")
        while os.getppid() == int(command[1]):
            time.sleep(2)
        return
    # Every compile, check and link gives way to the person's own apps (the owner, 1 January 2027: "your agents compiling is not even letting
    # me use the mac"). All this starts inherits it; with the Mac free it still takes all of it.
    os.setpriority(os.PRIO_PROCESS, 0, max(15, os.getpriority(os.PRIO_PROCESS, 0)))
    since = time.time()
    needs, run = last_time(name), os.environ.get("INTRA_BLOOD_RUN") or str(os.getpid())
    try:
        os.set_inheritable(3, False)
    except OSError:
        pass
    child = None

    def stop(sig, _):
        if child:
            end(child)
        sys.exit(128 + sig)

    for sig in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
        signal.signal(sig, stop)
    said, key = False, os.environ.get("INTRA_BLOOD_KEY")
    while True:
        if not child and left():
            sys.exit(143)
        with Book() as book:
            others = [one for pid, one in book.all.items() if pid != os.getpid()]
            free, before = room(others), first(others, since)
            if not before and (free is None or free - needs >= SPARE):
                # Its store's lock (blood.sh) goes on to all it starts.
                child = subprocess.Popen(command, close_fds=False)
            elif not said:
                said = True
                if not any(one["run"] == run and one["said"] for one in others):
                    say(f"{name} waits: {before['name']} has waited longer" if before else f"{name} waits: it takes about {needs / GB:.1f} GB, and the Mac has {max(0, free) / GB:.1f} GB left")
            book.write({"name": name, "needs": needs, "since": since, "run": run, "key": key, "said": said, "pid": child.pid if child else 0})
        if not child:
            time.sleep(LOOK)
            continue
        rc, most = watch(child, name, since)
        needs = max(needs, most)
        last_time(name, most)
        if rc is not None:
            break
        child = None
        say(f"{name} starts again when there is room: at {most / GB:.1f} GB the Mac began to swap")
    with Book():
        os.unlink(f"{FOLDER}/{os.getpid()}")
    sys.exit(rc if rc >= 0 else 128 - rc)


if __name__ == "__main__":
    main()
