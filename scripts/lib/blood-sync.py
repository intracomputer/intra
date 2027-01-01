#!/usr/bin/env python3
"""Makes a folder the same as another, and touches only what differs.

    blood-sync.py <from> <to> [--delete] [--exclude=<pattern> | --include=<pattern>]... [--empty=<pattern>]

The patterns are rsync's, the first that fits decides, and what is excluded is not deleted either. A file that
--empty names is there with nothing in it. The Mac's own rsync sets the
owner and mode of every file at every run, the same ones again: 2,000 file events for a command with nothing to do, which held
fseventsd at a whole core (30 December 2026). A file is the same when its size and time are.
"""
import os, re, shutil, stat, sys


def rule(word):
    keep, pattern = word.startswith("--include="), word.split("=", 1)[1]
    folder, body = pattern.endswith("/"), pattern.rstrip("/")
    root, body = body.startswith("/"), body.lstrip("/")
    said = "".join("[^/]*" if c == "*" else re.escape(c) for c in body)
    return keep, folder, re.compile(("" if root else "(?:.*/)?") + said + r"\Z")


def main(source, to, *words):
    rules = [rule(w) for w in words if w != "--delete" and not w.startswith("--empty=")]
    empty = [rule(w)[2] for w in words if w.startswith("--empty=")]
    emptied = lambda path: any(pattern.match(path) for pattern in empty)

    def wanted(path, folder):
        for keep, only_folders, pattern in rules:
            if (folder or not only_folders) and pattern.match(path):
                return keep
        return True

    def listed(top):
        """Every path under `top` that no rule leaves out: (what lstat says)."""
        found, left = {}, [""]
        while left:
            at = left.pop()
            try:
                entries = list(os.scandir(os.path.join(top, at)))
            except FileNotFoundError:
                continue
            for e in entries:
                path, folder = at + e.name, e.is_dir(follow_symlinks=False)
                if e.name.startswith(".sync-") or not wanted(path, folder):
                    continue
                try:
                    found[path] = e.stat(follow_symlinks=False)
                except FileNotFoundError:
                    continue
                if top == source and not folder and emptied(path):
                    said = list(found[path])
                    said[stat.ST_SIZE] = 0
                    found[path] = os.stat_result(said, {"st_mtime_ns": found[path].st_mtime_ns})
                if folder:
                    left.append(path + "/")
        return found

    def put(path, s):
        """Whole at once: a command beside this one may be reading it."""
        a, b = os.path.join(source, path), os.path.join(to, path)
        new = os.path.join(os.path.dirname(b), f".sync-{os.getpid()}")
        try:
            if stat.S_ISLNK(s.st_mode):
                os.symlink(os.readlink(a), new)
            else:
                if emptied(path):
                    open(new, "w").close()
                else:
                    shutil.copyfile(a, new)
                os.chmod(new, stat.S_IMODE(s.st_mode))
                os.utime(new, ns=(s.st_mtime_ns, s.st_mtime_ns))
            os.replace(new, b)
        finally:
            if os.path.lexists(new):
                os.unlink(new)

    if os.path.isfile(source):
        source, name = os.path.split(source)
        ours, theirs = {name: os.lstat(os.path.join(source, name))}, {}
        if os.path.lexists(os.path.join(to, name)):
            theirs[name] = os.lstat(os.path.join(to, name))
    else:
        ours, theirs = listed(source), listed(to)
    kind = lambda s: stat.S_IFMT(s.st_mode)
    gone = [p for p in theirs if p not in ours] if "--delete" in words else []
    gone += [p for p in ours if p in theirs and kind(ours[p]) != kind(theirs[p])]
    for path in sorted(gone, reverse=True):  # what is in a folder before the folder
        try:
            (os.rmdir if stat.S_ISDIR(theirs.pop(path).st_mode) else os.unlink)(os.path.join(to, path))
        except OSError:
            pass  # gone already, or a folder that keeps what is excluded
    for path in sorted(ours):
        s, t = ours[path], theirs.get(path)
        if stat.S_ISDIR(s.st_mode):
            if t is None:
                os.makedirs(os.path.join(to, path), exist_ok=True)
        elif t is None or (s.st_size, s.st_mtime_ns) != (t.st_size, t.st_mtime_ns):
            put(path, s)
        elif not stat.S_ISLNK(s.st_mode) and stat.S_IMODE(s.st_mode) != stat.S_IMODE(t.st_mode):
            os.chmod(os.path.join(to, path), stat.S_IMODE(s.st_mode))


if __name__ == "__main__":
    main(sys.argv[1].rstrip("/"), sys.argv[2].rstrip("/"), *sys.argv[3:])
