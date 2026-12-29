"""Clears a build store of the lists nobody reads any more: `blood-lists.py <store> <mark> [<command>]`, by blood.sh after every
Blood command.

Beside each object it compiles Blood writes a list of all the program's functions (k2-objects/object_receipt/*.k2g, 11 to 14 MB
each in the UI) and never takes one away: a build of the UI adds about 1 GB, and one store held 11 GB of them. A later build reads
those of the objects it did not have to make again, so what the last two runs of each command touched stays; one without its
list gives the same program, only later. Nothing goes that was touched since the oldest command still at work here began.

`mark` is a file made as the command began, named by its process; it goes here, and those beside it are the commands at work. With
no `command` the run failed or was a part of one: it does not count, and what it touched waits for the next. What each run touched
is noted in the store, so a clone has it."""
import os
import sys
import time

DAY = 24 * 3600


def alive(pid):
    try:
        os.kill(int(pid), 0)
    except (ProcessLookupError, ValueError):
        return False
    except PermissionError:
        pass
    return True


def main():
    store, mark, command = sys.argv[1], sys.argv[2], "".join(sys.argv[3:4])
    notes = f"{store}/lists"
    began = os.stat(mark).st_mtime
    touched = {}
    for one in os.scandir(f"{store}/k2-objects/object_receipt"):
        if not one.name.endswith(".k2g"):
            continue
        try:
            stat = one.stat()
            touched[one.name] = max(stat.st_mtime, stat.st_atime)
            # The Mac notes only the first read after a write: the last touch becomes the write, so that the next read is noted.
            if stat.st_atime >= stat.st_mtime:
                os.utime(one.path, (0, stat.st_atime))
        except FileNotFoundError:
            pass
    os.makedirs(notes, exist_ok=True)
    if command:
        note = f"{notes}/{command.replace('/', '_')}"
        if os.path.exists(f"{note}.last"):
            os.replace(f"{note}.last", f"{note}.before")
        with open(f"{note}.{os.getpid()}", "w") as file:
            file.write("\n".join(name for name, at in touched.items() if at >= began))
        os.replace(f"{note}.{os.getpid()}", f"{note}.last")
    os.unlink(mark)
    stay, oldest = set(), time.time() if command else began
    for one in os.scandir(os.path.dirname(mark)):
        try:
            if alive(one.name):
                oldest = min(oldest, one.stat().st_mtime)
            else:
                os.unlink(one.path)
        except FileNotFoundError:
            pass
    for one in os.scandir(notes):
        try:
            if time.time() - one.stat().st_mtime > DAY:
                os.unlink(one.path)
            else:
                with open(one.path) as file:
                    stay.update(file.read().split("\n"))
        except FileNotFoundError:
            pass
    for name, at in touched.items():
        if name not in stay and at < oldest:
            try:
                os.unlink(f"{store}/k2-objects/object_receipt/{name}")
            except FileNotFoundError:
                pass


try:
    main()
except FileNotFoundError:
    pass  # no list was ever made here, or the store went meanwhile
