#!/usr/bin/env python3
"""claim.py <folder> [<to>]: moves a folder that others may run a program from, and only while nobody does.

Whether one does is asked of macOS there and then: which file each process runs from. Not of the folder's time, which stays old
where an app is filled in place, nor of a list made earlier, nor of command lines, which may name a link to the folder. Under
those a test's app was moved away while it ran, and its hub took its window for a stranger's (2026-12-25).

  exit 0   it is moved; without <to>: no process runs from it
  exit 3   a process runs from it, and it is where it was; the process is printed
  exit 4   it could not be moved: it is gone, or another took it
Anything else is a failure to ask, and nobody may take the folder then either.
"""
import ctypes
import os
import sys


def runs_from(folder):
    """The processes that run a program under this folder, each as "<pid> <file>"."""
    mac = ctypes.CDLL("/usr/lib/libproc.dylib")
    pids = (ctypes.c_int * (mac.proc_listallpids(None, 0) + 512))()  # room for those that start meanwhile
    many = mac.proc_listallpids(pids, ctypes.sizeof(pids))
    if many <= 0:
        raise OSError("macOS does not say which processes there are")
    at, under, found = ctypes.create_string_buffer(4096), os.fsencode(os.path.realpath(folder)) + b"/", []
    for pid in pids[:many]:
        if mac.proc_pidpath(pid, at, len(at)) > 0 and at.value.startswith(under):
            found.append(f"{pid} {os.fsdecode(at.value)}")
    return found


def main(folder, to=None):
    used = runs_from(folder)
    if not used and to:
        try:
            os.rename(folder, to)
        except OSError:
            return 4
        used = runs_from(to)  # one may have started between the question and the move: it gets its folder back
        if used:
            os.rename(to, folder)
    if used:
        print(used[0])
        return 3
    return 0


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:]))
