#!/usr/bin/env python3
# trash-drain.py PATH...: the machine's one deleter of our trash (renamed-aside folders such as
# .reap-trash-*). The paths join a queue; if a drain is already running it takes them and this
# call returns at once (nothing waits). The running drain runs one rm at a time, up to 400 paths
# each, until the queue is empty. Every lane starting its own
# background rm put 11 rm -rf on /Volumes/IntraWork at once (2026-12-21, load 175-250, 28%
# system time); a deletion is never urgent, so one at a time is enough. It comes last for the processor and waits for others at the
# disk, but not as a background task (taskpolicy -b): on a loaded Mac such a one took none of 1,500 files away in 8 s, where this
# takes 0.1 s, and 36 folders lay there for hours while the disk ran full (2026-12-24).
# It deletes nothing else: a path whose own name lacks `.reap-trash-` is refused, when it is
# queued and again before it is deleted, whatever put it in the queue.
import os
import subprocess
import sys

ROOT = os.environ.get("INTRA_TRASH_ROOT") or (
    "/Volumes/IntraWork" if os.path.isdir("/Volumes/IntraWork") else os.environ.get("TMPDIR", "/tmp")
)
LAST = ["/usr/bin/nice", "-n", "19", "/usr/sbin/taskpolicy", "-d", "throttle"]
QUEUE = os.path.join(ROOT, ".trash-drain.queue")
OWNER = os.path.join(ROOT, ".trash-drain.pid")


def ours(path):
    return os.path.isabs(path) and ".reap-trash-" in os.path.basename(path)


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def claim():
    """Become the drain, or return False when a live one is running."""
    for _ in range(2):
        try:
            fd = os.open(OWNER, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
            os.write(fd, str(os.getpid()).encode())
            os.close(fd)
            return True
        except FileExistsError:
            try:
                pid = int(open(OWNER).read().strip() or 0)
            except (OSError, ValueError):
                pid = 0
            if pid and alive(pid):
                return False
            try:
                os.unlink(OWNER)
            except OSError:
                pass
    return False


def take():
    """The queued paths, emptying the queue (renamed first, so an append lands in a new file)."""
    grab = QUEUE + ".%d" % os.getpid()
    try:
        os.rename(QUEUE, grab)
    except OSError:
        return []
    try:
        with open(grab) as f:
            return [p for p in f.read().split("\0") if p]
    finally:
        os.unlink(grab)


def drain():
    while True:
        paths = take()
        if not paths:
            os.unlink(OWNER)
            if os.path.exists(QUEUE) and claim():
                continue
            return
        trash = [p for p in paths if ours(p) and os.path.lexists(p)]
        for i in range(0, len(trash), 400):
            subprocess.run(LAST + ["/bin/rm", "-rf", "--"] + trash[i:i + 400],
                           stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def main():
    asked = [os.path.abspath(p) for p in sys.argv[1:] if p]
    paths = [p for p in asked if ours(p)]
    for p in asked:
        if p not in paths:
            print(f"trash-drain: refused, not renamed to a .reap-trash-* name: {p}", file=sys.stderr)
    if paths:
        with open(QUEUE, "a") as f:
            f.write("".join(p + "\0" for p in paths))
    refused = 2 if len(paths) != len(asked) else 0
    if not claim():
        return refused
    if os.fork() != 0:
        return refused
    os.setsid()
    devnull = os.open(os.devnull, os.O_RDWR)
    for fd in (0, 1, 2):
        os.dup2(devnull, fd)
    try:
        with open(OWNER, "w") as f:
            f.write(str(os.getpid()))
        drain()
    finally:
        os._exit(0)


if __name__ == "__main__":
    sys.exit(main())
