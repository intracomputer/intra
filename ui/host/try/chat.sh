#!/usr/bin/env zsh
# ui/host/try/chat.sh <library> <folder> <Intra.app>: a long chat in the window over a real hub of its own, whose engine
# <Intra.app> brings (scripts/dev-serve.sh: a throwaway root and home, and only the scripted provider). Pictures of it dark and
# light land in <folder>, and how long the frames take is printed: while it scrolls, and while a reply streams.
set -eu
here="${0:A:h}"
if [[ "${1:-}" != --seed ]]; then
  usage="usage: chat.sh <library> <folder> <Intra.app>"
  lib="${1:?$usage}" out="${2:?$usage}" app="${3:?$usage}"
  "$here/window.sh" "$out"
  exec "${here:h:h:h}/scripts/dev-serve.sh" --app "$app" -- "${0:A}" --seed "${lib:A}" "${out:A}"
fi
work="${INTRA_ROOT:h}/work/tides"
mkdir -p "$work"
chat=$(python3 -I - "$INTRA_BIN" "$work" <<'PY'
import json, subprocess, sys, time
bin, cwd = sys.argv[1:]
def hub(*args): return json.loads(subprocess.run([bin, "providers", *args], check=True, capture_output=True, text=True).stdout or "{}")
def rests(id):
    for _ in range(400):
        if any(t["id"] == id and t["status"] == "idle" for t in hub("threads.list")["threads"]): return
        time.sleep(0.05)
    sys.exit("the scripted provider never rested")
SAY = """/say ## Tide {n}

The water at the **pier** stood {n} centimetres over the mark, and `height_{n}` gives the same. See [the chart](https://example.com/{n}).

- The low tide came first
- Then the wind turned, and the boats with it

```rust
pub fn height_{n}(range: f32) -> f32 {{
    let turn = {n} as f32 / 12.42; // one tide
    range * (1.0 - turn.cos()) / 2.0
}}
```

| Hour | Height |
| ---- | ------ |
| {n}  | 2.4 m  |
"""
chat = hub("threads.start", "--provider", "mock", "--cwd", cwd, "--title", "The long chat", "--text", SAY.format(n=0))["thread"]["id"]
for n in range(1, 60):
    rests(chat)
    hub("threads.send", "--threadId", chat, "--text", SAY.format(n=n) if n % 5 else "Look at the chart")
rests(chat)
print(chat)
PY
)
mkdir -p "$3/stream"
"$3/window" "$2" "$3" "The long chat" time:scroll
"$INTRA_BIN" providers threads.send --threadId "$chat" --text "/stream 30" >/dev/null
"$3/window" "$2" "$3/stream" "The long chat" time:stream
