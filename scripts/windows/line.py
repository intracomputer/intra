"""line.py, on the Windows machine, in a checkout app.py could build: the line through the relay (hub/blood/line,
hub/blood/trust) without the app or the browser.

    python -I -X utf8 scripts\\windows\\line.py [tests] [hub]

`tests`: the handshake's known answers and the line's own tests. `hub`: a test's hub, which stands beside the bundle as the
app takes all that is in it, and the programs it starts, for scripts/windows/road.py. With neither, both. It writes in build\\ alone."""

import importlib.util
import shutil
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

spec = importlib.util.spec_from_file_location("app", Path(__file__).with_name("app.py"))
app = importlib.util.module_from_spec(spec)
spec.loader.exec_module(app)

PROGRAMS = ("agents", "code", "files", "git", "tasks", "terminal")


def tests(blood, env, package):
    """The tests of one package's line_tests.blood, in a copy and a store of their own."""
    hub, name = app.repo / "hub", f"{package}-tests"
    copy = app.build / "work" / name
    app.stage(app.repo.as_posix(), hub.as_posix(), (hub / "blood").as_posix(), copy.as_posix())
    env = dict(env, BLOOD_DB=str(app.build / "db" / name))
    for words in (["pkg", "fetch"], ["test", f"{package}/line_tests.blood"]):
        ran = subprocess.run([str(blood), *words], cwd=copy, env=env, capture_output=True, text=True, encoding="utf-8", errors="replace")
        print(f"{package}: blood {' '.join(words)}\n{ran.stdout}{ran.stderr}", flush=True)
        if ran.returncode:
            sys.exit(f"line: the tests of {package} failed")


def main(words):
    blood, clang = app.tools()
    env = app.environment(clang)
    subprocess.run(["node", str(app.repo / "scripts/gen-contract.mjs")], env=env, check=True, stdout=subprocess.DEVNULL)
    hub, all_of = app.repo / "hub", app.targets()
    jobs = []
    if not words or "tests" in words:
        jobs += [(tests, blood, env, package) for package in ("line", "trust")]
    if not words or "hub" in words:
        jobs.append((app.make, "test-hub", (hub, hub / "blood", ["test_hub.main"], app.out / "test-hub.exe"), blood, env))
        jobs += [(app.make, name, all_of[name], blood, env) for name in PROGRAMS]
    # Each has a copy and a store of its own, so none waits for another.
    with ThreadPoolExecutor(4) as pool:
        for done in [pool.submit(*job) for job in jobs]:
            done.result()
    if not words or "hub" in words:
        app.beside()
        # Only what this made a program for: a hub starts each it finds.
        for folder in (app.out / "bundle/plugins").iterdir():
            if folder.name not in (*PROGRAMS, "theme"):
                shutil.rmtree(folder)


main(sys.argv[1:])
