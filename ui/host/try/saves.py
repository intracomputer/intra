#!/usr/bin/env python3
"""saves.py <run> <pid>: a walk for chromium.sh (TRY=saves.py). What is done with a picture and a film of a chat, in the real app: kept as a
file, beside one that has its name, and copied as a picture and as a file. They are kept in the
Downloads of the walk's own home. It needs ffmpeg."""
import os, subprocess, sys, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app
from app import ask, call, done, middle, part, press, say, shot
from filmed import chat, dark, expect, go, key, named, sees, silent, work
PARTS = ("saved", "copied", "large")  # chromium.sh fails a walk of which one was never played

subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:d=1", "-frames:v", "1", f"{work}/map.png"], check=True)
chat("Chart the bay", f"/say The map:\n\n![Map]({work}/map.png)\n\nThe tide:\n\n![The tide]({work}/tide.mp4)\n\nBoth.")
dark(); go("Chart the bay"); expect(8, lambda: named("Download The tide"), "a film has its download in its bar")
same = lambda name, of: os.path.exists(f"{app.run}/home/Downloads/{name}") and open(f"{app.run}/home/Downloads/{name}", "rb").read() == open(f"{work}/{of}", "rb").read()
def menu(name, line):
    x, y = middle(name); ask(f"move {x} {y}"); ask(f"rclick {x} {y}"); expect(4, lambda: named(line), f"its menu has {line}"); shot("menu-" + line.replace(" ", "-")); press(line); time.sleep(0.5)

press("Download The tide"); expect(6, lambda: same("tide.mp4", "tide.mp4"), "the film is kept whole"); expect(4, lambda: sees("Saved to Downloads"), "and the corner says so"); shot("saved")
press("Download The tide"); expect(6, lambda: same("tide (1).mp4", "tide.mp4") and same("tide.mp4", "tide.mp4"), "again, it stands beside the first")
menu("Preview Map", "Save image"); expect(6, lambda: same("map.png", "map.png"), "a picture is kept from its menu"); part("saved")

board, kinds = lambda: ask("pb")[3:], lambda: ask("pb-types")[3:]
ask("pb nothing"); menu("Preview Map", "Copy full path"); expect(3, lambda: board() == f"{work}/map.png", f"its path: {board()}")
menu("Preview Map", "Copy relative path"); expect(3, lambda: board() == "map.png", f"from the chat's folder: {board()}")
menu("Preview Map", "Copy image"); expect(4, lambda: "public.png" in kinds(), f"copied as a picture: {kinds()}")
menu("Play The tide", "Copy file"); expect(4, lambda: "public.file-url" in kinds(), f"copied as a file: {kinds()}"); part("copied")

press("Preview Map"); expect(6, lambda: named("Download map.png") or named("Download Map"), "large, it has its download in its head"); shot("large")
press("Download Map"); expect(6, lambda: same("map (1).png", "map.png"), "which keeps it too"); expect(4, lambda: sees("map (1).png"), "and says so over the sheet"); shot("large-saved"); part("large")
done()
