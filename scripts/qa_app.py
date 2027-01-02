"""The app behind ./dev qa (scripts/qa.py): starts one for each chat, brings what was edited into it
when that chat asks (`up`), and ends it. All of them run the one build of this checkout.

A chat is known by INTRA_MCP_THREAD, which Intra sets in every chat's shell; without it (a person's
terminal) there is one. One process per chat and checkout (`serve`, below) owns its app: scripts/dev-launch.py watches it stays
unseen, ui/host/try/walk.sh starts it with a throwaway home, root and profile, and it ends
with this process, after IDLE seconds without a command, or on `down`. Its folder is
<work volume>/qa/<key of this checkout and chat>/:

  owner            the owning process: "<pid> <start time>"
  run/             walk.sh's folder: d.sock (the driver), root/ (the hub's), home/, prof/
  applied.json     size and time of every source the running app was made from
  chat             what the stand-in Claude replays, read each time it starts
  new              there when it was started as on a Mac that never had Intra
  ships            there when its window's library is the one an update takes, not the quick one
"""
import contextlib
import fcntl
import json
import os
import pwd
import re
import socket
import sys
import time
import zlib


def lazy(name):
    """Imported when first used: most commands need none of these, and their import costs more than
    the command (subprocess alone is 20 ms)."""
    class Lazy:
        def __getattr__(self, what):
            return getattr(__import__(name), what)
    return Lazy()


hashlib, shutil, signal, subprocess, tempfile = map(lazy, ("hashlib", "shutil", "signal", "subprocess", "tempfile"))

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
VOLUME = "/Volumes/IntraWork"
IDLE = float(os.environ.get("QA_IDLE") or 900)
RECORDINGS = os.path.join(REPO, "plugins/agents/test/recordings")
LIBRARY = "the window's library"


class Refused(Exception):
    pass


def browsers():
    """The folder of published browsers, each with its commit; `current` is the one a window is started from."""
    return subprocess.run([os.path.join(REPO, "scripts/browser-builds.sh")], capture_output=True, text=True, check=True).stdout.strip()


class Gone(Refused):
    """No app to ask."""


def start_of(pid):
    out = subprocess.run(["ps", "-o", "lstart=", "-p", str(pid)], capture_output=True, text=True).stdout.strip()
    return out or None


def write(path, text):
    tmp = f"{path}.{os.getpid()}.tmp"
    with open(tmp, "w") as f:
        f.write(text)
    os.replace(tmp, path)


def read(path):
    try:
        with open(path) as f:
            return f.read()
    except OSError:
        return ""


# ---- what the app is made of ---------------------------------------------------------------------

SKIP = {"target", "node_modules", "test", "tests", "testdata", "stories", "proof", "drive", "dist", ".aot", "docs", "__pycache__"}


def files_under(root, found, suffixes=None):
    try:
        entries = list(os.scandir(os.path.join(REPO, root)))
    except OSError:
        return
    for e in entries:
        if e.name in SKIP or e.name.startswith("."):
            continue
        path = f"{root}/{e.name}"
        if e.is_dir(follow_symlinks=False):
            files_under(path, found, suffixes)
        elif (suffixes is None or e.name.endswith(suffixes)) and not e.name.endswith(("_test.go", "_tests.blood")):
            s = e.stat()
            found[path] = [s.st_mtime_ns, s.st_size]


def one_file(path, found):
    try:
        s = os.stat(os.path.join(REPO, path))
        found[path] = [s.st_mtime_ns, s.st_size]
    except OSError:
        pass


def plugin_dirs():
    """{plug-in id: its folder}."""
    out = {}
    for name in sorted(os.listdir(os.path.join(REPO, "plugins"))):
        if os.path.isfile(os.path.join(REPO, "plugins", name, "plugin.json")):
            out[name] = f"plugins/{name}"
    return out


def is_blood(pid):
    home = os.path.join(REPO, "plugins", pid)
    return any(os.path.isfile(os.path.join(home, f)) for f in ("program/package.blood", "blood/workspace.blood"))


def sources(ships=False):
    """{part: {file: [time, size]}}. A part is what changes together: `program:<id>` and `hub` are
    built and delivered to the running hub; `app` is a new app, for a screen too."""
    parts = {"hub": {}, "app": {}}
    for pid, folder in plugin_dirs().items():
        for f in ("plugin.json", "contract.json", "routes.json"):
            one_file(f"{folder}/{f}", parts["app"])
        if is_blood(pid):
            for source in ("program", "blood"):
                files_under(f"{folder}/{source}", parts.setdefault(f"program:{pid}", {}))
    blood = {}
    files_under("plugins/blood-sdk", blood)
    files_under("plugins/blood-git", blood)
    for part in parts:
        if part.startswith("program:"):
            parts[part].update(blood)
    files_under("hub/blood", parts["hub"], (".blood", ".sql"))
    one_file("hub/theme-defaults.json", parts["hub"])
    parts["hub"].update(blood)
    files_under("ui", parts["app"])
    files_under("contract/routes", parts["app"])
    one_file("hub/blood/main/starter.blood", parts["app"])  # runs from the app itself, never from what is delivered
    for script in ("build-branch-app", "build-app", "build-intra-bundle", "app-fonts"):
        one_file(f"scripts/{script}.sh", parts["app"])
    parts["app"][LIBRARY] = "ships" if ships else "quick"
    if os.environ.get("INTRA_NAMES"):
        parts["app"]["names"] = "kept"  # the window's functions by name, for `sample` (scripts/bench/frames.py)
    # The published browser: `current` points at one immutable build, so its name says which.
    current = f"{browsers()}/current"
    parts["app"][current] = os.path.basename(os.path.realpath(current))
    return parts


def differing(before, now):
    """{part: [changed files]}"""
    out = {}
    for part in now.keys() | before.keys():
        a, b = before.get(part, {}), now.get(part, {})
        files = sorted(f for f in a.keys() | b.keys() if a.get(f) != b.get(f))
        if files:
            out[part] = files
    return out


def few(files):
    return ", ".join(files[:3]) + (f" and {len(files) - 3} more" if len(files) > 3 else "")


def build(cmd, what):
    done = subprocess.run(cmd, cwd=REPO, capture_output=True, text=True, stdin=subprocess.DEVNULL)
    if done.returncode:
        tail = [l for l in (done.stdout + done.stderr).splitlines() if l.strip()]
        first = next((i for i, l in enumerate(tail) if re.match(r"error|\[check\] |.*: error|.*\.go:\d+", l)), max(0, len(tail) - 30))
        raise Refused(f"{what} does not build; the app still runs what it had:\n" + "\n".join(tail[first:first + 40]))
    return done.stdout


# ---- the app -------------------------------------------------------------------------------------

class App:
    def __init__(self):
        volume = os.path.join(VOLUME, "qa") if os.path.isdir(VOLUME) else os.path.join(
            subprocess.run(["getconf", "DARWIN_USER_TEMP_DIR"], capture_output=True, text=True).stdout.strip() or "/tmp", "intra-qa")
        self.all = volume
        self.dir = os.path.join(volume, f"{zlib.crc32((REPO + os.environ.get('INTRA_MCP_THREAD', '')).encode()):08x}")
        self.run = self.at("run")
        self.root = os.path.join(self.run, "root")

    def at(self, name):
        return os.path.join(self.dir, name)

    @contextlib.contextmanager
    def starting(self):
        """A chat's app is started and brought up to date by one command at a time. The lock stands
        beside its folder, which `down` removes, and goes with the process."""
        os.makedirs(self.all, exist_ok=True)
        with open(self.dir + ".lock", "a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            yield

    @contextlib.contextmanager
    def building(self):
        """The copies share one build: one of them makes it at a time, the others then find it made."""
        os.makedirs(self.all, exist_ok=True)
        with open(os.path.join(self.all, f"{zlib.crc32(REPO.encode()):08x}.build"), "a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            yield

    def ended(self):
        return read(self.at("ended")).strip()

    def panel(self, words):
        """The open or save panel that the app or a page asked for."""
        return self.ask(f"panel {words}".strip())

    def ask(self, command, secs=10, wait=True):
        """One command to the in-process driver (ui/host/try/drive.m), and its answer (`wait`
        off: nobody needs the answer)."""
        s = socket.socket(socket.AF_UNIX)
        s.settimeout(secs)
        try:
            s.connect(os.path.join(self.run, "d.sock"))
            s.sendall(f"{time.time_ns()} {command}\n".encode())
            got = b"" if wait else b"ok sent"
            while wait and (chunk := s.recv(1 << 16)):
                got += chunk
        except socket.timeout:
            raise Refused(f"the app did not answer `{command[:60]}` in {secs:g}s: its main thread is stuck (./dev qa log)") from None
        except OSError as e:
            raise Gone(f"the app is gone: {read(self.at('ended')).strip() or e.strerror}; ./dev qa up starts it again") from None
        finally:
            s.close()
        write(self.at("last-command"), "")
        text = got.decode(errors="replace").rstrip("\n")
        if text.startswith("ok"):
            return text[3:]
        raise Refused(f"{command.split()[0]}: {text[4:] or 'no answer'}")

    def owner(self, folder=None):
        pid, _, start = read(os.path.join(folder or self.dir, "owner")).strip().partition(" ")
        if not pid.isdigit():
            return None
        try:
            os.kill(int(pid), 0)
        except OSError:
            return None
        return int(pid) if folder is None or start_of(pid) == start else None

    def running(self):
        if not self.owner():
            return False
        s = socket.socket(socket.AF_UNIX)
        try:
            s.connect(os.path.join(self.run, "d.sock"))
            return os.path.exists(self.at("applied.json"))
        except OSError:
            return False
        finally:
            s.close()

    # ---- up ----

    def need(self):
        """Before every command: the app runs. What was edited since waits for `up`, so that no command
        restarts an app in the middle of a drive."""
        if not self.running():
            self.start()

    def up(self, new=False, ships=False):
        if self.running() and any(asked and not os.path.exists(self.at(name)) for name, asked in (("new", new), ("ships", ships))):
            self.down()
        if self.running():
            # A new app starts with the programs of its build; the second pass brings the later ones.
            if self.apply():
                self.apply()
            else:
                print("up, nothing changed since your last up")
        else:
            self.start(new, ships)
        print("its window is the one an update takes" if os.path.exists(self.at("ships")) else
              "its window is made quick: it draws slower than the person's, so judge no speed or motion on it (up --ships for that)")

    def start(self, new=False, ships=False):
        began = time.time()
        if os.path.isdir(self.dir):
            why = read(self.at("ended")).strip()
            if why:
                print(f"the app had ended: {why}")
            self.down()
        now = sources(ships)
        app, made_of, built = self.bundle(now)
        for name in os.listdir(self.all) if os.path.isdir(self.all) else []:
            # A Mac that lost power, or a killed owner, leaves its folder.
            old = os.path.join(self.all, name)
            if old != self.dir and os.path.isdir(old) and not self.owner(old) and time.time() - os.stat(old).st_mtime > 60:
                shutil.rmtree(old, ignore_errors=True)
        os.makedirs(self.dir)
        self.set_chat("claude_chat")
        write(self.at("last-command"), "")
        write(self.at("app"), app)
        for name, asked in (("new", new), ("ships", ships)):
            if asked:
                write(self.at(name), "")
        with open(self.at("log"), "ab") as log:
            subprocess.Popen([sys.executable, os.path.abspath(__file__), "serve", self.dir], cwd=REPO, stdin=subprocess.DEVNULL, stdout=log, stderr=log, start_new_session=True)
        self.ready(made_of)
        print(f"up in {time.time() - began:.1f}s{built}: Intra off screen, pages to open at {read(self.at('pages')).strip()}/a (b, c)")
        self.apply()

    def ready(self, now):
        until = time.time() + 60
        while True:
            try:
                self.ask("ping", 5)
                self.ask("offscreen")
                self.ask("key-window")
                self.ask("pointer drawn")
                seen = self.ask("see")
                if any(f'"{one}' in seen for one in ('key":"welcome-', 'part":"sidebar"', 'part":"over the page"')):  # its first page is drawn, or what was open over it
                    break
                why = "its window drew nothing"
            except Refused as refused:
                why = refused
            if os.path.exists(self.at("ended")) or time.time() > until:
                raise Refused(f"the app did not start: {read(self.at('ended')).strip() or why}\n" + "\n".join(read(self.at("log")).splitlines()[-15:]))
            time.sleep(0.03)
        write(self.at("applied.json"), json.dumps(now))

    def bundle(self, now):
        """This checkout's app and the sources it was made from. Built again only when one that needs a
        new app changed: a program or the hub is delivered to the running app instead (apply)."""
        with self.building():
            return self.bundle_locked(now)

    def bundle_locked(self, now):
        home = subprocess.run([os.path.join(REPO, "scripts/branch-app-dir.sh")], capture_output=True, text=True).stdout.strip()
        app, stamp = os.path.join(home, "Intra.app"), os.path.join(home, ".qa-built.json")
        try:
            made_of = json.loads(read(stamp))
        except ValueError:
            made_of = {}
        if made_of.get("app") == now["app"] and subprocess.run([os.path.join(REPO, "scripts/app-exe.sh"), app], stdout=subprocess.DEVNULL).returncode == 0:
            return app, made_of, ""
        began = time.time()
        build(["env", f"CHROMIUM_BUILDS={browsers()}", f"INTRA_WINDOW={now['app'][LIBRARY]}", os.path.join(REPO, "dev"), "app"], "this checkout's app")
        write(stamp, json.dumps(now))
        return app, now, f" ({time.time() - began:.0f}s of it building)"

    # ---- what was edited ----

    def apply(self):
        """Brings every edit since the last `up` into the running app; says what, in one line."""
        now = sources(os.path.exists(self.at("ships")))
        changed = differing(json.loads(read(self.at("applied.json"))), now)
        if not changed:
            return False
        began = time.time()
        if "app" in changed:
            _, now, _ = self.bundle(now)
            shutil.rmtree(os.path.join(self.root, "plugins"), ignore_errors=True)
            self.restart()
            self.ready(now)
            said = f"rebuilt the app and started it again on the same data ({few(changed['app'])})"
        else:
            with self.building():
                self.deliver(changed)
            self.ask("rest 60 60 1500")
            write(self.at("applied.json"), json.dumps(now))
            said = "; ".join(f"rebuilt and restarted {p.replace('program:', '')} ({few(files)})" for p, files in changed.items())
        print(f"{said} in {time.time() - began:.1f}s")
        return True

    def restart(self):
        write(self.at("restart"), "")
        until = time.time() + 20
        while os.path.exists(self.at("restart")):
            if time.time() > until:
                raise Refused("the app did not stop for its restart; ./dev qa down, then up")
            time.sleep(0.02)

    def deliver(self, parts):
        """New programs or a new hub, the way an installed app gets them: a new version folder beside the one
        served, then `current` renamed over; the hub restarts only what changed (hub/blood/deliver)."""
        plugins = os.path.join(self.root, "plugins")
        served = os.path.realpath(os.path.join(plugins, "current"))
        version = hashlib.sha256(str(time.time_ns()).encode()).hexdigest()[:12]
        new = os.path.join(plugins, version)
        made = self.at("made")
        shutil.rmtree(made, ignore_errors=True)
        os.makedirs(made)
        sums = json.loads(read(os.path.join(served, "digests.json")))
        # A test app's programs are the quick ones, as the app's library is (scripts/blood.sh).
        blood = ([] if os.path.exists(self.at("ships")) else ["env", "INTRA_PROGRAMS=quick"]) + [os.path.join(REPO, "scripts/blood.sh"), "build"]
        files = {}
        if "hub" in parts:
            build([*blood, os.path.join(REPO, "hub"), f"{made}/hub"], "the hub")
            build([*blood, os.path.join(REPO, "hub"), f"{made}/intra", "command"], "the intra command")
            files["hub"] = f"{made}/hub"
            files["intra"] = f"{made}/intra"
            sums["engine"] = version
        programs = [p.split(":")[1] for p in parts if p.startswith("program:")]
        for p in programs:
            build([*blood, os.path.join(REPO, "plugins", p), f"{made}/{p}-program"], p)
            if os.path.isdir(os.path.join(REPO, "plugins", p, "app")):
                app = subprocess.run([os.path.join(REPO, "scripts/plugin-app.sh"), os.path.join(REPO, "plugins", p), f"{made}/{p}-program", made], check=True, capture_output=True, text=True).stdout.strip()
                files[f"plugins/{p}/{os.path.basename(app)}"] = app
            else:
                files[f"plugins/{p}/{p}-program"] = f"{made}/{p}-program"
            sums["plugins"][p] = version
        subprocess.run(["/bin/cp", "-Rc", served, new], check=True)
        for name, path in files.items():
            if os.path.isdir(path):
                shutil.rmtree(os.path.join(new, name), ignore_errors=True)
            os.replace(path, os.path.join(new, name))
        write(os.path.join(new, "digests.json"), json.dumps(sums))
        write(os.path.join(new, "version"), f"{version} {int(time.time())}\n")
        # The served version's file list no longer holds for this one.
        for name in ("files.sha256.gz",):
            if os.path.exists(os.path.join(new, name)):
                os.unlink(os.path.join(new, name))
        link = os.path.join(plugins, f".current.{os.getpid()}")
        os.symlink(version, link)
        os.rename(link, os.path.join(plugins, "current"))
        shutil.rmtree(made, ignore_errors=True)

    # ---- the rest ----

    def picture(self):
        """A picture of the window; its path."""
        keep = os.path.join(VOLUME, "runs/keep") if os.path.isdir(VOLUME) else self.dir
        os.makedirs(keep, exist_ok=True)
        path = os.path.join(keep, f"qa-{os.path.basename(self.dir)}-{time.strftime('%H%M%S')}-{time.time_ns() // 1000000 % 1000:03d}.png")
        self.ask(f"shot {path}")
        return path

    def set_chat(self, name):
        env = {"hangs": f"CLAUDE_HANGS={self.at('claude-pid')}", "asks": f"CLAUDE_ASKS={self.at('claude-told')}"}.get(name, "")
        recording = {"hangs": "t3code/multi_turn/claude_transcript", "asks": "t3code/tool_call_read_only/claude_transcript"}.get(name, name)
        path = os.path.join(RECORDINGS, f"{recording}.ndjson")
        if not os.path.isfile(path):
            names = sorted(f[:-7] for f in os.listdir(RECORDINGS) if f.endswith(".ndjson"))
            raise Refused(f"no recording {name!r}: one of {', '.join(names)}, hangs, asks")
        write(self.at("chat"), f"export CLAUDE_RECORDING={path} {env}\n")

    def chat(self, name):
        self.set_chat(name)
        print(f"a chat started from now on replays {name}")

    def errors(self):
        """New error lines of the app and its hub since they were last read."""
        path, mark = os.path.join(self.run, "browser.log"), self.at("log-read")
        at = int(read(mark) or 0)
        try:
            with open(path, "rb") as f:
                f.seek(0, os.SEEK_END)
                end = f.tell()
                f.seek(at if at <= end else 0)
                text = f.read()
        except OSError:
            return []
        whole = text.rfind(b"\n") + 1
        write(mark, str((at if at <= end else 0) + whole))
        out = {}
        for l in text[:whole].decode(errors="replace").splitlines():
            if ERROR.search(l) and not NOISE.search(l):
                out[l[:400]] = out.get(l[:400], 0) + 1
        return [l + (f"  (x{n})" if n > 1 else "") for l, n in list(out.items())[:20]]

    def down(self):
        pid = self.owner()
        if pid:
            os.kill(pid, signal.SIGTERM)
            until = time.time() + 15
            while self.owner() and os.path.isdir(self.dir) and time.time() < until:
                time.sleep(0.02)
        shutil.rmtree(self.dir, ignore_errors=True)
        return "down" if pid else "nothing was up"


ERROR = re.compile(r"^hub: .*(refused|failed|error|panic)|^panic:|\btrap\b|Error:|is missing: ")
NOISE = re.compile(r":(ERROR|WARNING|INFO):|^\[\d+:")


# ---- the owner -----------------------------------------------------------------------------------

def serve_pages():
    """Three pages to open in Browser, /a /b /c, each with a link, a field and a password; its address. By 0.0.0.0 they are a site that is not secure."""
    import http.server
    import threading

    class Pages(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            name = self.path.partition("?")[0].strip("/")
            known = name in ("a", "b", "c")
            title, after = f"Page {name.upper()}", {"a": "b", "b": "c"}.get(name, "a")
            body = (f"<!doctype html><title>{title}</title><body style='font:20px system-ui;margin:40px'><h1>{title}</h1>"
                    f"<p><a href=/{after}>Go to page {after.upper()}</a></p><form action=/{after}><input name=user placeholder=Name> "
                    "<input name=password type=password placeholder=Password> <button>Send</button></form>") if known else "[]"
            self.send_response(200 if known else 404)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.end_headers()
            self.wfile.write(body.encode())

        def log_message(self, *said):
            pass

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pages)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return f"http://127.0.0.1:{server.server_port}"


def serve(folder):
    app = App()
    app.dir, app.run = folder, os.path.join(folder, "run")
    app.root = os.path.join(app.run, "root")
    write(app.at("owner"), f"{os.getpid()} {start_of(os.getpid())}\n")
    ends = []
    for s in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
        signal.signal(s, lambda *_: ends.append("down"))
    pages = serve_pages()
    write(app.at("pages"), pages)
    # walk.sh runs a flow beside the app and ends with it. Here each ./dev qa command drives the app,
    # so the flow only lasts as long as the app does.
    flow = app.at("flow")
    write(flow, '#!/bin/sh\nwhile kill -0 "$2" 2>/dev/null; do sleep 2; done\n')
    os.chmod(flow, 0o755)
    claude = app.at("chat-cli")
    write(claude, f'#!/bin/sh\nexport CLAUDE_CONFIG_DIR="${{CLAUDE_CONFIG_DIR:-{app.at("home")}/.claude}}"\n. "{app.at("chat")}"\nexec /usr/bin/python3 -I "{REPO}/plugins/agents/test/claude.py" "$@"\n')
    os.chmod(claude, 0o755)
    home = app.at("home")
    os.makedirs(f"{home}/.claude", exist_ok=True)
    # GitHub Copilot, signed out until `copilot login` has run in a terminal.
    others = app.at("others")
    os.makedirs(f"{others}/real", exist_ok=True)
    if not os.path.islink(f"{others}/real/copilot"):
        os.symlink(f"{REPO}/plugins/agents/test/others/grok", f"{others}/real/copilot")
    out = app.at("copilot-signed-out")
    write(out, "")
    # A chat that starts a copy has the installed app's folder, and its `intra`, on PATH: a copy's `intra` is its own.
    installed = os.path.join(pwd.getpwuid(os.getuid()).pw_dir, ".intra")
    path = ":".join(folder for folder in os.environ["PATH"].split(":") if not folder.startswith(installed))
    write(f"{others}/copilot", f"""#!/bin/sh
if [ "$1" = login ]; then
  printf 'To sign in, open https://github.example/login/device\\nand enter the code 1A2B-3C4D.\\n\\nPress Enter once that is done. '
  read -r _ && /bin/rm -f "{out}" && echo "Signed in as ada."
  exit
fi
GROK_FAKE_SIGNED_OUT="{out}" exec /usr/bin/python3 "{others}/real/copilot" "$@"
""")
    os.chmod(f"{others}/copilot", 0o755)
    env = {k: v for k, v in os.environ.items() if not k.startswith(("INTRA_", "DRIVE_", "DEV_", "RUNE_", "CLAUDE"))}
    env.update(
        HOME=home, PATH=f"{others}:{path}", XDG_CONFIG_HOME=f"{home}/.config", XDG_DATA_HOME=f"{home}/.local/share", INTRA_HUB_PORT="0", DEV_HUB_PORT="0", TMPDIR=app.dir,
        ENGINE_DIR=REPO, APP=os.path.realpath(read(app.at("app"))), NO_SIGN="1",
        DRIVE=flow, DRIVE_URLS="", DRIVE_KEEP="1", WALK_EXIT_GRACE="0",
        DRIVE_FLAGS="--disable-gpu --intra-test-auto-confirm --intra-test-widevine-prompt",
        DRIVE_ENV=f"INTRA_AGENTS_MOCK= INTRA_CLAUDE_MANIFEST_URL= INTRA_CLAUDE_BINARY={claude} INTRA_OPENCODE_BINARY={REPO}/plugins/agents/test/opencode.py INTRA_ANTIGRAVITY_BINARY={REPO}/plugins/agents/test/antigravity.py INTRA_KIRO_BINARY=/nonexistent/kiro-cli INTRA_CURSOR_BINARY=/nonexistent/cursor-agent INTRA_FX_BINARY=/nonexistent/fx INTRA_MUSE_BINARY=/nonexistent/muse INTRA_PI_BINARY=/nonexistent/pi INTRA_OTHER_AGENTS={others} INTRA_CODEX_BINARY={REPO}/plugins/agents/test/codex.py CODEX_RECORDING={REPO}/plugins/agents/test/recordings/codex_chat.ndjson CLAUDE_CODE_TMPDIR={app.at("claude-tmp")} INTRA_SUGGEST_URL={pages}/suggest?q=",
    )
    if os.path.exists(app.at("new")):
        # Only the stand-in Claude is on it: the rest are looked for where nothing is, never on this Mac.
        nowhere = " ".join(f"INTRA_{one}_BINARY={home}/none" for one in ("CODEX", "OPENCODE", "ANTIGRAVITY"))
        env.update(DRIVE_NEW="1", DRIVE_ENV=f"{env['DRIVE_ENV']} {nowhere} INTRA_OTHER_AGENTS={home}/none CLAUDE_ACCOUNTS=1")
    why = ""
    while not why:
        made = subprocess.run([os.path.join(REPO, "scripts/drive-lib.sh")], capture_output=True, text=True)
        env["DRIVE_LIB"] = made.stdout.strip()
        # Without it the app would run with nobody to drive it.
        if made.returncode or not env["DRIVE_LIB"]:
            why = "its driver does not compile: " + " / ".join([l for l in made.stderr.splitlines() if "error:" in l][:3])
            break
        child = subprocess.Popen([sys.executable, os.path.join(REPO, "scripts/dev-launch.py"), "wait", "0", "-", "--", os.path.join(REPO, "ui/host/try/walk.sh"), app.run],
                                 env={**env, "DRIVE_REUSE": "1" if os.path.isdir(app.run) else "0"}, stdin=subprocess.DEVNULL)
        while True:
            time.sleep(0.05 if os.path.exists(app.at("restart")) else 0.2)
            if child.poll() is not None:
                why = f"it stopped by itself (rc {child.returncode}): " + " / ".join(read(app.at("log")).splitlines()[-3:])
            elif ends:
                why = "down"
            elif os.path.exists(app.at("restart")):
                pass
            elif time.time() - os.stat(app.at("last-command")).st_mtime > IDLE:
                why = "idle"
            else:
                continue
            break
        stop(child, app)
        if not why:
            os.unlink(app.at("restart"))
    if why in ("down", "idle"):
        shutil.rmtree(folder, ignore_errors=True)
    else:
        write(app.at("ended"), f"{why}\nits logs: {keep_logs(app, why)}\n")


def keep_logs(app, why):
    """What an app that ended by itself wrote, kept when its folder goes: the last ten."""
    kept = os.path.join(VOLUME if os.path.isdir(VOLUME) else tempfile.gettempdir(), "runs/keep/qa-ended")
    to = os.path.join(kept, f"{time.strftime('%Y%m%d-%H%M%S')}-{os.path.basename(app.dir)}")
    os.makedirs(to, exist_ok=True)
    write(os.path.join(to, "why"), f"{why}\n{REPO}\n")
    for name in ("log", "run/browser.log", "run/sock.in", "run/out", "run/visible", "run/root/hub.log"):
        if os.path.exists(app.at(name)):
            shutil.copy(app.at(name), os.path.join(to, os.path.basename(name)))
    for old in sorted(os.listdir(kept))[:-10]:
        shutil.rmtree(os.path.join(kept, old), ignore_errors=True)
    return to


def stop(child, app):
    """Ends the app (walk.sh ends its hub and helpers), then the hub had walk.sh been cut short."""
    if child.poll() is None:
        child.terminate()
    child.wait()
    hub = re.sub(r"\D", "", read(os.path.join(app.root, "hub.launched")))
    if hub and f"--root={app.root}" in subprocess.run(["ps", "-o", "command=", "-p", hub], capture_output=True, text=True).stdout:
        kids = subprocess.run(["pgrep", "-P", hub], capture_output=True, text=True).stdout.split()
        for pid in [hub, *kids]:
            try:
                os.kill(int(pid), signal.SIGKILL)
            except OSError:
                pass
    # A hub that stops itself takes its address file with it; one killed leaves a dead address.
    for left in (os.path.join(app.run, "d.sock"), os.path.join(app.root, "hub")):
        if os.path.exists(left):
            os.unlink(left)


if __name__ == "__main__" and sys.argv[1:2] == ["serve"]:
    serve(sys.argv[2])
