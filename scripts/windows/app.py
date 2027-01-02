"""app.py, on the Windows machine, in its checkout: builds what changed of our screens and programs, puts the app
together around the built browser and, with --look, opens it on a desktop no screen shows.

    python -I -X utf8 scripts\\windows\\app.py [library] [hub] [intra] [<plug-in>…] [--install] [--installer] [--look <name> <try.py's words>…]

With no names all is built. --try, for a try alone, lets INTRA_UPDATE_FEED and INTRA_UPDATE_KEY name another list and key. --install puts the app on the machine for the person to open. --installer makes the one file a
person installs it from (installer.nsi), in build\\installer. The checkout stands beside
what it needs, in one folder (D:\\intra): the browser built in src\\out\\Default, Microsoft's tools in vs, a venv in py.
Blood and LLVM are fetched from their official releases into it, their sums checked. All that is made goes to build\\, and
the app to %LOCALAPPDATA%\\IntraTry\\app. It writes nowhere else but what --install does."""

import hashlib
import json
import os
import shutil
import subprocess
import sys
import tarfile
import time
import zipfile
from pathlib import Path

repo = Path(__file__).resolve().parents[2]
base = repo.parent
build = base / "build"
out = build / "out"
app = Path(os.environ["LOCALAPPDATA"]) / "IntraTry" / "app"
sys.path.insert(0, str(repo / "scripts" / "lib"))
sync = __import__("blood-sync").main
stage = __import__("blood-stage").stage
version = (repo / "plugins/blood-sdk/VERSION").read_text().strip()

# Blood 0.0.27's code is refused by the clang 24 that Chromium's source brings, so a released LLVM stands beside it.
LLVM = "23.1.7"
LLVM_SUM = "525654af41500b4ead89a02f1657d23fc1351ffb3950a936155fd19bf77c5322"
# NSIS makes the installer (zlib), and rcedit puts Intra's icon on the browser (MIT): both from their makers' releases.
NSIS = "3.11"
NSIS_SUM = "c7d27f780ddb6cffb4730138cd1591e841f4b7edb155856901cdf5f214394fa1"
RCEDIT_SUM = "3e7801db1a5edbec91b49a24a094aad776cb4515488ea5a4ca2289c400eade2a"
# Where the installed app looks for a newer one, and the public half of the Ed25519 key its installer must be signed with:
# the browser reads both from intra-bundle\update.json (WinSparkle). A try gives its own, with a key made for it.
FEED = "https://github.com/intracomputer/intra/releases/latest/download/appcast-windows.xml"
KEY = "1pu3Y49vNIPrdzeHq3VeIVmqsEW77nODASrnpNYYnGM="
UPDATE_FEED = os.environ.get("INTRA_UPDATE_FEED", FEED)
UPDATE_KEY = os.environ.get("INTRA_UPDATE_KEY", KEY)


def fetch(url, to, sum_):
    subprocess.run(["curl.exe", "-fsSL", "--retry", "5", "-o", str(to), url], check=True)
    with open(to, "rb") as file:
        got = hashlib.file_digest(file, "sha256").hexdigest()
    if got != sum_:
        sys.exit(f"app: bad sum of {url}: {got}")


def tools():
    """Blood and LLVM, if they are not there."""
    blood = base / "blood" / f"v{version}"
    llvm = base / "llvm"
    got = base / "get"
    got.mkdir(exist_ok=True)
    if not (blood / "bin/blood.exe").exists():
        release = f"https://github.com/anomalyco/blood/releases/download/v{version}"
        name = f"blood-{version}-windows-x86_64.zip"
        sums = got / f"SHA256SUMS-{version}.txt"
        subprocess.run(["curl.exe", "-fsSL", "-o", str(sums), f"{release}/SHA256SUMS.txt"], check=True)
        want = next(line.split()[0] for line in sums.read_text().splitlines() if line.endswith(name))
        fetch(f"{release}/{name}", got / name, want)
        with zipfile.ZipFile(got / name) as z:
            z.extractall(blood)
        (got / name).unlink()
    if not (llvm / "bin/clang.exe").exists():
        import compression.zstd as zstd

        name = f"clang+llvm-{LLVM}-x86_64-pc-windows-msvc.tar.zst"
        fetch(f"https://github.com/llvm/llvm-project/releases/download/llvmorg-{LLVM}/{name}", got / name, LLVM_SUM)
        keep = ("bin/clang.exe", "bin/clang-cl.exe", "bin/lld-link.exe", "bin/llvm-rc.exe")
        options = {zstd.DecompressionParameter.window_log_max: 31}  # Windows' own tar can't open it
        with zstd.ZstdFile(got / name, options=options) as file, tarfile.open(fileobj=file, mode="r|") as tar:
            for member in tar:
                short = member.name.split("/", 1)[-1]
                if short in keep or short.startswith("lib/clang/") or (short.startswith("bin/") and short.endswith(".dll")):
                    member.name = short
                    tar.extract(member, llvm, filter="data")
        (got / name).unlink()
    return blood / "bin/blood.exe", llvm / "bin/clang.exe"


def environment(clang):
    """Microsoft's tools' own environment, with all that Blood writes inside our folder."""
    said = subprocess.run(f'"{base}\\vs\\VC\\Auxiliary\\Build\\vcvars64.bat" >nul && set', shell=True, capture_output=True, text=True, check=True).stdout
    env = dict(line.split("=", 1) for line in said.splitlines() if "=" in line and not line.startswith("="))
    for name in ("tmp", "home/AppData/Local", "blood/cache", "blood/pkgs"):
        (base / name).mkdir(parents=True, exist_ok=True)
    env.update(BLOOD_CC=str(clang), BLOOD_CACHE_DIR=str(base / "blood/cache"), BLOOD_PKG_CACHE=str(base / "blood/pkgs"),
               TEMP=str(base / "tmp"), TMP=str(base / "tmp"), USERPROFILE=str(base / "home"), HOME=str(base / "home"),
               LOCALAPPDATA=str(base / "home/AppData/Local"))
    env["PATH"] = f"{clang.parent};{env.get('PATH') or env.get('Path')}"
    env.pop("Path", None)
    return env


def targets():
    """Name: (plug-in's folder, program's folder, the words after `blood build`, what it makes)."""
    hub, agents = repo / "hub", repo / "plugins/agents"
    found = {
        "library": (repo / "ui", repo / "ui", ["host", "--emit", "cdylib"], out / "library/librune_window.dll"),
        "hub": (hub, hub / "blood", ["main.main"], out / "bundle/hub.exe"),
        "intra": (hub, hub / "blood", ["command.main"], out / "bundle/intra.exe"),
        "agents": (agents, agents / "blood", ["main.main"], out / "bundle/plugins/agents/agents-program.exe"),
    }
    for file in sorted(repo.glob("plugins/*/program/package.blood")):
        plugin = file.parents[1]
        if plugin.name != "computer":  # its program is the Mac's
            found[plugin.name] = (plugin, plugin / "program", ["program.main"], out / f"bundle/plugins/{plugin.name}/{plugin.name}-program.exe")
    return found


def digest(folder, *more):
    """What goes into a build: all of the copy, and the compilers' versions."""
    seen = hashlib.sha256("\0".join(more).encode())
    for at, folders, files in os.walk(folder):
        folders[:] = sorted(name for name in folders if name != ".blood")
        for name in sorted(files):
            if not name.startswith(".from"):
                path = Path(at) / name
                seen.update(path.relative_to(folder).as_posix().encode() + b"\0" + path.read_bytes() + b"\0")
    return seen.hexdigest()


def make(name, target, blood, env):
    plugin, program, words, made = target
    began = time.time()
    # Each program has a copy and a store of its own: of all built in one store Blood knows only the last one's answers.
    copy = build / "work" / name
    stage(repo.as_posix(), plugin.as_posix(), program.as_posix(), copy.as_posix())
    stamp = build / "stamp" / name
    now = digest(copy, version, LLVM, *words)
    if made.exists() and stamp.exists() and stamp.read_text() == now:
        print(f"{name}: unchanged ({time.time() - began:.0f} s)", flush=True)
        return
    made.parent.mkdir(parents=True, exist_ok=True)
    stamp.unlink(missing_ok=True)
    env = dict(env, BLOOD_DB=str(build / "db" / name))
    for step in (["pkg", "fetch"], ["build", *words, "-o", str(made)]):
        ran = subprocess.run([str(blood), *step], cwd=copy, env=env, capture_output=True, text=True, encoding="utf-8", errors="replace")
        if ran.returncode:
            sys.exit(f"{name}: blood {step[0]} failed after {time.time() - began:.0f} s\n{ran.stdout[-8000:]}\n{ran.stderr[-8000:]}")
    stamp.parent.mkdir(exist_ok=True)
    stamp.write_text(now)
    print(f"{name}: built in {time.time() - began:.0f} s, {made.stat().st_size // 1024} KB", flush=True)


def beside():
    """What stands beside the programs, as scripts/linux-hub.sh bundle lays it out."""
    bundle = out / "bundle"
    for folder in sorted(repo.glob("plugins/*")):
        if folder.name == "computer" or not folder.is_dir():
            continue
        (bundle / "plugins" / folder.name).mkdir(parents=True, exist_ok=True)
        for name in ("plugin.json", "contract.json", "routes.json"):
            if (folder / name).exists():
                shutil.copy2(folder / name, bundle / "plugins" / folder.name / name)
    for catalogue in repo.glob("contract/generated/*/catalogue.json"):
        to = bundle / catalogue.parent.relative_to(repo)
        to.mkdir(parents=True, exist_ok=True)
        shutil.copy2(catalogue, to / catalogue.name)
    said = subprocess.run(["git", "-c", "safe.directory=*", "-C", str(repo), "log", "-1", "--format=%h %ct", "--abbrev=12"], capture_output=True, text=True, check=True)
    (bundle / "version").write_text(said.stdout)
    shutil.copy2(repo / "VERSION", bundle / "app-version")
    (bundle / "update.json").write_text(json.dumps({"feed": UPDATE_FEED, "key": UPDATE_KEY}) + "\n")
    subprocess.run([sys.executable, "-I", "-X", "utf8", str(repo / "scripts/lib/app-fonts.py"), repo.as_posix(), (out / "library/fonts").as_posix()], check=True)


def end_ours():
    """A try left open holds the app's files. Only what runs from the app's folder is ended."""
    subprocess.run(["powershell", "-NoProfile", "-Command",
                    f"Get-CimInstance Win32_Process | ?{{ $_.ExecutablePath -like '{app}\\*' }} | %{{ Stop-Process -Id $_.ProcessId -Force }}"], check=True)


def together():
    end_ours()
    browser = base / "src/out/Default"
    app.mkdir(parents=True, exist_ok=True)
    kinds = (".dll", ".pak", ".bin", ".dat", ".manifest", ".json")
    for file in browser.iterdir():
        if file.is_file() and (file.name == "chrome.exe" or file.suffix in kinds) and "_unittests" not in file.name:
            sync(str(file), str(app))
    for name in ("locales", "MEIPreload", "IwaKeyDistribution", "PrivacySandboxAttestationsPreloaded"):
        if (browser / name).is_dir():
            (app / name).mkdir(exist_ok=True)
            sync(str(browser / name), str(app / name))
    sync(str(out / "library"), str(app))
    (app / "intra-bundle").mkdir(exist_ok=True)
    sync(str(out / "bundle"), str(app / "intra-bundle"), "--delete")


def install():
    """The app as made, put in its own folder, the one a hub serves the person's own root from (hub/blood/trust/WINDOWS.md),
    with an entry in the Start menu. The folder's own data, %LOCALAPPDATA%\\Intra, is the app's alone to make."""
    local = Path(os.environ["LOCALAPPDATA"])
    to = local / "Programs" / "Intra"
    ours = f"Get-CimInstance Win32_Process | ?{{ $_.ExecutablePath -like '{to}\\*' }}"
    def powershell(words):
        return subprocess.run(["powershell", "-NoProfile", "-Command", words], capture_output=True, text=True, check=True).stdout
    if powershell(f"{ours} | ?{{ $_.Name -eq 'chrome.exe' }} | %{{ $_.ProcessId }}").strip():
        sys.exit("app: the installed Intra is open: close it, then install again")
    # Its hub outlives the window and holds the files; the next start brings up the new one.
    powershell(f"{ours} | %{{ Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue; Wait-Process -Id $_.ProcessId -ErrorAction SilentlyContinue }}")
    to.mkdir(parents=True, exist_ok=True)
    sync(str(app), str(to), "--delete")
    link = Path(os.environ["APPDATA"]) / "Microsoft/Windows/Start Menu/Programs/Intra.lnk"
    # Without --intra-root the browser on Windows starts no hub (IsStray in its intra_hub.cc).
    powershell(f"$s = (New-Object -ComObject WScript.Shell).CreateShortcut('{link}'); $s.TargetPath = '{to}\\chrome.exe'; "
               f"$s.Arguments = '--intra-root=\"{local}\\Intra\"'; $s.WorkingDirectory = '{to}'; $s.Save()")
    print(f"app: installed in {to}, opened by {link}", flush=True)


def installer():
    """The one file a person installs Intra from: the app as made, without what only a build or a try needs."""
    got = base / "get"
    nsis = got / f"nsis-{NSIS}" / "makensis.exe"
    if not nsis.exists():
        fetch(f"https://downloads.sourceforge.net/project/nsis/NSIS%203/{NSIS}/nsis-{NSIS}.zip", got / "nsis.zip", NSIS_SUM)
        with zipfile.ZipFile(got / "nsis.zip") as z:
            z.extractall(got)
    rcedit = got / "rcedit-x64.exe"
    if not rcedit.exists():
        fetch("https://github.com/electron/rcedit/releases/download/v2.0.0/rcedit-x64.exe", rcedit, RCEDIT_SUM)
    to = build / "installer"
    staged = to / "app"
    shutil.rmtree(staged, ignore_errors=True)
    shutil.copytree(app, staged, ignore=shutil.ignore_patterns("*.lib", "*.log", "drive.exe", "VkLayer_khronos_validation.dll", "VkICD_mock_icd.dll"))
    for name, as_ in (("LICENSE", "LICENSE.txt"), ("NOTICE", "NOTICE.txt"), ("scripts/windows/LICENSE-winsparkle", "LICENSE-winsparkle.txt")):
        shutil.copy2(repo / name, staged / as_)
    here = repo / "scripts/windows"
    subprocess.run([str(rcedit), str(staged / "chrome.exe"), "--set-icon", str(here / "intra.ico")], check=True)
    version = (repo / "VERSION").read_text().strip()
    made = (staged / "intra-bundle/version").read_text().split()[1]
    size = sum(file.stat().st_size for file in staged.rglob("*") if file.is_file()) // 1024
    out = to / f"Intra-{version}-Setup.exe"
    began = time.time()
    subprocess.run([str(nsis), "/V2", "/WX", f"/DAPP={staged}", f"/DOUT={out}", f"/DVERSION={version}", f"/DBUILD={made}", f"/DSIZE={size}",
                    str(here / "installer.nsi")], check=True)
    with open(out, "rb") as file:
        sum_ = hashlib.file_digest(file, "sha256").hexdigest()
    (to / f"{out.name}.json").write_text(json.dumps({"version": version, "build": made, "key": UPDATE_KEY, "sha256": sum_}) + "\n")
    print(f"installer: {out}, build {made}, {out.stat().st_size} bytes, sha256 {sum_} ({time.time() - began:.0f} s)", flush=True)


def look(name, words):
    """One try of the app as the person (try.py): SSH gives an administrator, which the app is never run as."""
    here = repo / "scripts/windows"
    to = app.parent / name
    folder = base / "try"
    folder.mkdir(exist_ok=True)
    arguments = subprocess.list2cmdline([str(here / "try.py"), str(to), *words])
    subprocess.run(["powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", str(here / "run-as-person.ps1"),
                    "-Exe", str(base / "py/Scripts/python.exe"), "-Folder", str(folder), "-Arguments", arguments, "-Seconds", "90"], check=True)
    log = to / "try.log"
    print(log.read_text(encoding="utf-8", errors="replace") if log.exists() else "app: no try.log", flush=True)


def main(words):
    looked = None
    installed = "--install" in words
    packed = "--installer" in words
    # One left over from a try would ship an app that never finds an update.
    if "--try" not in words and (UPDATE_FEED, UPDATE_KEY) != (FEED, KEY):
        sys.exit("app: INTRA_UPDATE_FEED or INTRA_UPDATE_KEY is set: a try says --try, the real build has neither")
    words = [one for one in words if one not in ("--install", "--installer", "--try")]
    if "--look" in words:
        at = words.index("--look")
        words, looked = words[:at], words[at + 1:]
    began = time.time()
    blood, clang = tools()
    env = environment(clang)
    ran = subprocess.run(["node", str(repo / "scripts/gen-contract.mjs")], env=env, capture_output=True, text=True, encoding="utf-8", errors="replace")
    if ran.returncode:
        sys.exit(f"app: the contract's files were not made\n{ran.stdout[-4000:]}\n{ran.stderr[-4000:]}")
    all_of = targets()
    unknown = [one for one in words if one not in all_of]
    if unknown:
        sys.exit(f"app: no such part: {', '.join(unknown)}. There are: {', '.join(all_of)}")
    for name in words or all_of:
        make(name, all_of[name], blood, env)
    beside()
    together()
    print(f"app: {app} ({time.time() - began:.0f} s)", flush=True)
    if installed:
        install()
    if packed:
        installer()
    if looked is not None:
        look(looked[0], looked[1:])


if __name__ == "__main__":
    main(sys.argv[1:])
