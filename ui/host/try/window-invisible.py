#!/usr/bin/env python3
# window-invisible.py <pid>: exits 0 when a person can see no window of <pid> (one on screen, with alpha > 0, on a display),
# 1 printing the first one a person can see, 2 when the list cannot be read (callers fail closed). What can be seen is
# decided in one place, scripts/dev-launch.py.
# window-invisible.py <pid> --watch <secs> <flag>: one process looks every <secs> for the pid's whole life and, once
# something can be seen, writes what to <flag> and exits 1, so a caller's poll is a file test.
import importlib.machinery, importlib.util, os, sys, time

here = os.path.dirname(os.path.realpath(__file__))
loader = importlib.machinery.SourceFileLoader("dev_launch", os.path.join(here, "../../../scripts/dev-launch.py"))
sys.dont_write_bytecode = True
launch = importlib.util.module_from_spec(importlib.util.spec_from_loader("dev_launch", loader))
loader.exec_module(launch)
pid = int(sys.argv[1])


def seen():
    """(0, '') while no window of pid can be seen."""
    try:
        for w in launch.on_screen_windows():
            if w["pid"] == pid:
                return 1, f"window {w['id']} of pid {pid} on screen {w['where']}"
    except RuntimeError as why:
        return 2, f"window-invisible: {why}"
    return 0, ""


if len(sys.argv) >= 5 and sys.argv[2] == "--watch":
    every, flag = float(sys.argv[3]), sys.argv[4]
    while launch.alive(pid):
        rc, why = seen()
        if rc:
            with open(flag + ".tmp", "w") as f:
                f.write(why + "\n")
            os.replace(flag + ".tmp", flag)
            sys.exit(1)
        time.sleep(every)
    sys.exit(0)
rc, why = seen()
if why:
    print(why)
sys.exit(rc)
