#!/usr/bin/env zsh
# ui/host/try/real.sh <library> <folder> [<chat> [<press>...]]: the window over a real hub of its own (scripts/dev-serve.sh: a throwaway root
# and home, and only the scripted provider), with chats made there. Pictures land in <folder>, dark and light:
# of the window, with <chat> open, and after each <press>, a button or a row by its name.
set -eu
here="${0:A:h}"
if [[ "${1:-}" != --seed ]]; then
  lib="${1:?usage: real.sh <library> <folder>}" out="${2:?usage: real.sh <library> <folder>}"
  "$here/window.sh" "$out"
  exec "${here:h:h:h}/scripts/dev-serve.sh" -- "${0:A}" --seed "${lib:A}" "${out:A}" "${@:3}"
fi

work="${INTRA_ROOT:h}/work"
field() { python3 -I -c 'import json,sys; v=json.load(sys.stdin)
for k in sys.argv[1].split("."): v=v[k]
print(v)' "$1"; }
# <folder> <title> <what the scripted provider is told>
start() { mkdir -p "$work/$1"; "$INTRA_BIN" providers threads.start --provider mock --cwd "$work/$1" --title "$2" --text "$3" | field thread.id; }
idle() { for i in {1..50}; do "$INTRA_BIN" providers threads.list | python3 -I -c 'import json,sys; sys.exit(not any(t["id"] == sys.argv[1] and t["status"] == "idle" for t in json.load(sys.stdin)["threads"]))' "$1" && return; sleep 0.1; done; echo "still busy: $1" >&2; return 1; }

main=$(start atlas "Main" "/say Ready.")
idle "$main"
fork() { local id=$("$INTRA_BIN" providers threads.fork --threadId "$main" | field thread.id); "$INTRA_BIN" providers threads.rename --threadId "$id" --title "$1" >/dev/null; echo "$id"; }
for job in "Weigh the parts|/wait" "Drop the old loader|/ask rm loader.js"; do
  id=$(fork "${job%%|*}")
  "$INTRA_BIN" providers threads.send --threadId "$id" --text "${job#*|}" >/dev/null
done
for title in "Read the river" "Warm the tea" "Tie the knots" "Fold the paper" "Name the colours"; do start river "$title" "/say Done." >/dev/null; done
start birds "Sort the bird calls" "/error The calls are missing." >/dev/null
# A repository with changes, for the right panel.
mkdir -p "$work/tides/src/draw"
python3 -I - "$work/tides" <<'PY'
import sys
from pathlib import Path
from subprocess import run
root = Path(sys.argv[1])
row = "/// The height of the water {n} hours after the last low tide, in metres.\npub fn height_{n}(range: f32) -> f32 {{\n    let turn = {n} as f32 / 12.4; // one tide is a little over twelve hours\n    range * (1.0 - (turn * std::f32::consts::TAU).cos()) / 2.0\n}}\n\n"
was = "".join(row.format(n=n) for n in range(40))
(root / "src/draw/chart.rs").write_text(was)
(root / "README.md").write_text("# Tides\n\nA chart of the water at the pier.\n")
git = ["git", "-C", str(root), "-c", "user.name=Tides", "-c", "user.email=tides@example.invalid", "-c", "commit.gpgsign=false"]
for args in (["init", "-q", "-b", "main"], ["add", "."], ["commit", "-qm", "The chart"]): run(git + args, check=True)
(root / "src/draw/chart.rs").write_text(was.replace("12.4; // one tide is a little over twelve hours", "12.42; // one tide", 3).replace("pub fn height_9(range: f32)", "pub fn height_9(range: f32, wind: f32)"))
(root / "src/moon.rs").write_text("pub const PHASES: [&str; 4] = [\"new\", \"first\", \"full\", \"last\"];\n")
PY
start tides "Draw the tide chart" "/wait" >/dev/null
"$3/window" "$2" "$3" "${4:-Draw the tide chart}" "${@:5}"
