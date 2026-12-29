"""Replays a recording (record.py's, or one of T3 Code's) for the stand-ins of the providers' CLIs.

A recording is one JSON object a line: a header that names the provider and the version of its CLI,
then what the app sent (`expect_outbound`) and what the CLI said (`emit_inbound`), in order. What a
message is, and how one is sent, is the provider's own and stays in its stand-in.

`Replay` finds its place by what it is sent, whatever else a test does with the chat. `Play` holds
the app to the recording: each message it sends must be the one recorded next.
"""
import json
import os
import queue
import re
import sys
import time


# How long a command that printed something still runs, in seconds. In a play whose output is watched: until it was seen (Play.shown).
SEEN = 0.3


class Replay:
    def __init__(self, path, rewrite=lambda line: line):
        with open(path) as lines:
            entries = [json.loads(rewrite(line)) for line in lines]
        self.entries = [e for e in entries if e["type"] in self.READ]
        self.at = 0

    READ = ("expect_outbound", "emit_inbound")

    def hear(self, matches):
        """Goes past the next message of the app that matches, and gives it as it was recorded."""
        for at in range(self.at, len(self.entries)):
            entry = self.entries[at]
            if entry["type"] == "expect_outbound" and matches(entry["frame"]):
                self.at = at + 1
                return entry["frame"]
        return None

    def said(self):
        """What the CLI said before it was sent anything more."""
        while self.at < len(self.entries) and self.entries[self.at]["type"] == "emit_inbound":
            self.at += 1
            yield self.entries[self.at - 1]["frame"]

    def expects(self):
        """The app's message the recording is at."""
        return self.entries[self.at]["frame"] if self.at < len(self.entries) else None


class Play(Replay):
    """A chat of recorded.ts, which works in a folder with the play's name. REPLAY_PLAYS holds, for each:

    <name>.json    the recording's path, and the labels it is held at
    <name>.at      where it is, and this run's ids for the recorded ones: a CLI started again goes on from there
    <name>.fault   the first thing the app did that is not in the recording
    <name>.seen    where the output of its commands is watched: what of the running one was seen
    <name>.held    the label it waits at, until there is a file named <name>.<label>, a slash in it as _
    """

    READ = ("expect_outbound", "emit_inbound", "runtime_exit")
    FOLDER = os.environ.get("REPLAY_PLAYS", "")

    @classmethod
    def at_folder(cls, folder):
        name = os.path.basename(folder.rstrip("/")) if folder else ""
        return cls(name) if cls.FOLDER and name and os.path.exists(cls.file(name, "json")) else None

    @classmethod
    def that_knows(cls, native):
        """The play whose recording names this id of the provider's."""
        for file in sorted(os.listdir(cls.FOLDER)) if cls.FOLDER else ():
            if file.endswith(".json"):
                play = cls(file[:-len(".json")])
                if any(native in json.dumps(entry) for entry in play.entries):
                    return play
        return None

    @classmethod
    def file(cls, name, kind):
        return os.path.join(cls.FOLDER, f"{name}.{kind}")

    def __init__(self, name):
        with open(self.file(name, "json")) as file:
            self.asked = json.load(file)
        super().__init__(self.asked["recording"])
        through = self.asked.get("through")
        if through:
            last = next(at for at, entry in enumerate(self.entries) if entry.get("label") == through)
            del self.entries[last + 1:]
        self.name = name
        self.own = {}
        self.sent = queue.Queue()
        if os.path.exists(self.file(name, "at")):
            with open(self.file(name, "at")) as file:
                self.at, self.own = json.load(file)
        # The end of the run before this one, which was killed before it came to it.
        if self.at < len(self.entries) and self.entries[self.at]["type"] == "runtime_exit":
            self.at += 1

    def go_on(self):
        self.at += 1
        with open(self.file(self.name, "at.new"), "w") as file:
            json.dump([self.at, self.own], file)
        os.replace(file.name, self.file(self.name, "at"))

    def fault(self, why):
        if not os.path.exists(self.file(self.name, "fault")):
            with open(self.file(self.name, "fault"), "w") as file:
                file.write(f"at entry {self.at + 1} of the recording: {why}")

    def ours(self, frame):
        """A recorded frame with this run's ids for the recorded ones."""
        text = json.dumps(frame)
        for recorded, own in self.own.items():
            text = text.replace(recorded, own)
        return json.loads(text)

    def hold(self, label):
        if label not in self.asked["held"]:
            return
        with open(self.file(self.name, "held"), "w") as file:
            file.write(label)
        self.wait(lambda: os.path.exists(self.file(self.name, label.replace("/", "_"))))

    def wait(self, is_so):
        while not is_so():
            if None in self.sent.queue:
                sys.exit()  # The app is gone, so nobody lets it go on: the CLI ends when its input does.
            time.sleep(0.005)

    def shown(self, printed):
        """A command that printed this runs until who watches it has seen the last line: on a busy Mac no time is enough."""
        if not self.asked.get("watched"):
            return time.sleep(SEEN)
        lines = re.split(r"[\r\n]+", re.sub(r"\x1b\[[0-9;]*m", "", printed).strip())
        seen = self.file(self.name, "seen")

        def is_seen():
            try:
                with open(seen) as file:
                    return lines[-1] in file.read()
            except FileNotFoundError:
                return False
        self.wait(is_seen)

    def run(self, say, differs, aside=lambda entry: False):
        """Plays on, saying what was said, and gives how the CLI ended; None when the app sends no more.

        `differs(recorded, sent)` tells how a message is another one than the recorded, or None.
        `aside` are the entries the stand-in answers by itself, whenever it is asked."""
        while self.at < len(self.entries):
            entry = self.entries[self.at]
            if entry["type"] == "runtime_exit":
                self.go_on()
                return entry["status"]
            if aside(entry):
                self.go_on()
            elif entry["type"] == "emit_inbound":
                self.hold(entry.get("label"))
                self.go_on()
                say(entry["frame"])
            else:
                sent = self.sent.get()
                if sent is None:
                    return None
                why = differs(entry["frame"], sent)
                if why:
                    self.fault(why)
                    return None
                self.go_on()
        sent = self.sent.get()
        if sent is not None:
            self.fault(f"it is over, and the app sent {json.dumps(sent)[:600]}")
        return None


def unlike(recorded, sent, at=""):
    """Where a message lacks what was recorded; "<any>" stands for anything, and what is more is not looked at."""
    if recorded in ("<any>", "<workspace>"):
        return None
    if isinstance(recorded, dict) and isinstance(sent, dict):
        return next(filter(None, (unlike(value, sent.get(key), f"{at}.{key}") for key, value in recorded.items())), None)
    if isinstance(recorded, list) and isinstance(sent, list) and len(recorded) == len(sent):
        return next(filter(None, (unlike(one, other, f"{at}[{i}]") for i, (one, other) in enumerate(zip(recorded, sent)))), None)
    if recorded == sent and type(recorded) is type(sent):
        return None
    return f"{at or 'the message'} is {json.dumps(sent)[:600]}, recorded {json.dumps(recorded)[:600]}"
