"""blood-stage.py <repo> <plug-in's folder, or none ("")> <program's folder, or none> <copy> [fetch]: the copy of a
workspace that Blood builds in (scripts/blood.sh, scripts/windows-app.py), and what is made from other files into it.

Blood refuses links inside a workspace, so each one gets a kept copy: for a plug-in plugins/blood-sdk/workspace.blood,
the SDK, plugins/blood-git and its program; for the UI, the hub and the agents their own workspace."""

import os
import shutil
import subprocess
import sys
from pathlib import Path

lib = Path(__file__).resolve().parent
sys.path.insert(0, str(lib))
sync = __import__("blood-sync").main


def helper(name, *words):
    return subprocess.Popen([sys.executable, "-I", "-X", "utf8", str(lib / f"blood-{name}.py"), *words])


def done(*running):
    if any([one.wait() for one in running]):
        sys.exit(1)


def whole(path, text):
    """Never gone and whole at once: the tests and the stories, started together, share a copy."""
    with open(f"{path}.{os.getpid()}", "w", encoding="utf-8", newline="\n") as file:
        file.write(text)
    os.replace(f"{path}.{os.getpid()}", path)


def stage(repo, plugin, program, copy, fetch=False):
    os.makedirs(copy, exist_ok=True)
    # The test files are 4 of 10 lines of the UI, and `check` reads all it finds: outside a run of tests they stand empty.
    bare = () if os.environ.get("INTRA_STAGE_TESTS") else ("--empty=*_tests.blood",)
    whole(f"{copy}/.from", (plugin or repo if program != f"{repo}/ui" else program) + "\n")
    if program == f"{repo}/ui":
        sync(program, copy, "--delete", *bare, *(f"--exclude={one}" for one in (
            ".blood", "/.from*", "/workspace.blood", "/.members*", "/.pictures", "/kit/defaults.blood", "/kit/icons.blood",
            "/kit/file_icons.blood", "/kit/Icons.ttf", "/kit/Keys.ttf", "/kit/Heads.ttf", "/lexers/gen_*", "/hub/routes", "/host/try")))
        # The walks of the real app: no part of the library, which a change of one made again (3 minutes).
        shutil.rmtree(f"{copy}/host/try", ignore_errors=True)
        # Its members are the folders that hold a package, so that no list is there to merge.
        members = []
        for at, folders, files in os.walk(program):
            folders[:] = [name for name in folders if not name.startswith(".")]
            if "package.blood" in files:
                members.append(Path(at).relative_to(program).as_posix())
        whole(f"{copy}/workspace.blood", "Workspace {\n    members: [\n" + "".join(f'        "{m}",\n' for m in sorted(members)) + "    ]\n}\n")
        done(helper("ffi", copy),
             helper("theme", repo, f"{copy}/kit/defaults.blood"),
             helper("icons", repo, f"{copy}/kit"),
             helper("lexers", f"{repo}/ui/lexers/highlights.wasm", f"{copy}/lexers"),
             helper("hub", repo, f"{copy}/hub/routes"))
        return
    os.makedirs(f"{copy}/sdk", exist_ok=True)
    os.makedirs(f"{copy}/git", exist_ok=True)
    sdk = f"{repo}/plugins/blood-sdk"
    sources = (*bare, "--include=*/", "--include=*.blood", "--include=*.c", "--exclude=*")
    if program and os.path.isfile(f"{program}/workspace.blood"):
        sync(program, copy, "--delete", *bare, "--exclude=/sdk", "--exclude=/git", "--exclude=/package.lock", "--exclude=/state/defaults.blood",
             "--exclude=/main/purple.blood", "--exclude=/line/mac", "--exclude=.blood", "--include=*/", "--include=*.blood",
             "--include=*.sql", "--include=*.m", "--include=*.c", "--include=*.h", "--exclude=*")
        if program == f"{repo}/hub/blood":
            done(helper("theme", repo, f"{copy}/state/defaults.blood", "hub"))
        if program == f"{repo}/plugins/computer/blood":
            done(helper("theme", repo, f"{copy}/main/purple.blood", "purple"))
    else:
        os.makedirs(f"{copy}/program", exist_ok=True)
        sync(f"{sdk}/workspace.blood", copy)
        if program:
            sync(program, f"{copy}/program", "--delete", *sources)
    sync(sdk, f"{copy}/sdk", "--delete", "--exclude=/workspace.blood", "--exclude=/served.blood", *sources)
    sync(f"{repo}/plugins/blood-git", f"{copy}/git", "--delete", *bare, "--include=*/", "--include=*.blood", "--exclude=*")
    done(helper("served", repo, plugin, f"{copy}/sdk/served.blood"))
    done(helper("lock", f"{sdk}/package.lock", copy, *(["fetch"] if fetch else [])))


if __name__ == "__main__":
    stage(*sys.argv[1:5], fetch=sys.argv[5:] == ["fetch"])
