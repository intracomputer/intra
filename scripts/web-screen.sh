#!/bin/sh
# web-screen.sh <folder>: builds the web screen (ui/webchat) into <folder>: all of it but `main.js` (web/, ui/webchat/prove*.mjs).
# surface.wasm.br beside surface.wasm is for a server that sends `content-encoding: br`.
# Needs node, and clang and wasm-ld 19 or newer: Ubuntu clang-19 lld-19, Homebrew llvm lld. LLVM=<its folder> picks another.
set -eu
[ $# = 1 ] || { echo "usage: scripts/web-screen.sh <folder>" >&2; exit 2; }
repo="$(cd "$(dirname "$0")/.." && pwd)"
# Its compiles and its compression give way to the person's apps, as every Blood command does (lib/blood-memory.py).
renice 15 -p $$ >/dev/null 2>&1 || true
mkdir -p "$1"
out="$(cd "$1" && pwd)"

first() { for at in "$@"; do [ ! -x "$at" ] || { echo "$at"; return; }; done; }
brew=/opt/homebrew/opt
clang="$(first "${LLVM:-/usr/lib/llvm-19}/bin/clang" $brew/llvm/bin/clang)"
ld="$(first "${LLVM:-/usr/lib/llvm-19}/bin/wasm-ld" $brew/lld/bin/wasm-ld)"
[ -n "$clang" ] && [ -n "$ld" ] || { echo "web-screen: no clang or wasm-ld (see the head of this file)" >&2; exit 1; }
half="$(mktemp -d)"
trap 'rm -rf "$half"' EXIT
"$clang" --target=wasm32 -O2 -ffreestanding -c "$repo/scripts/lib/wasm-half.c" -o "$half/half.o"
echo page_width > "$half/lent"
BLOOD_CC="$clang" BLOOD_WASM_LD="$repo/scripts/lib/wasm-ld.sh" INTRA_WASM_LD="$ld" INTRA_WASM_HALF="$half/half.o" INTRA_WASM_LENT="$half/lent" \
  "$repo/scripts/blood.sh" web ui "$out/surface.wasm"

# What a server sends of it: Brotli with a window as wide as the file finds what repeats across it, and halves what gzip leaves
# (12.5 MB: 4.9 by gzip, 2.6 so). wasm-opt -Oz takes a tenth off the file and makes this one larger.
node -e 'const { readFileSync, writeFileSync } = require("fs"), { brotliCompressSync, constants: c } = require("zlib"), at = process.argv[1]
writeFileSync(at + ".br", brotliCompressSync(readFileSync(at), { params: { [c.BROTLI_PARAM_QUALITY]: 11, [c.BROTLI_PARAM_LGWIN]: 24 } }))' "$out/surface.wasm"

for file in abi.js trap.js host.js window.js render.js text.js shade.js editor.js touch.js; do cp "$repo/ui/blood-ui/web/js/$file" "$out/"; done
cp "$repo/ui/webchat/web/"* "$out/"
cp "$repo/ui/blood-ui/linux/shaders.wgsl.inc" "$out/ui.wgsl"
# The app's own shaders, said for a browser.
node "$repo/scripts/lib/page-shade.mjs" "$repo" "$out/shades.js"
"$repo/scripts/app-fonts.sh" "$out/fonts"
# The window's library reads these; the page reads only the fonts and the file icons.
rm -rf "$out/fonts/empty-art"
rm -f "$out/fonts"/*.js
# The line to the hub and the road over it. `main.js` is whoever serves the folder: web/ its page, the provers their own.
cp "$repo/ui/webline/line.js" "$repo/ui/hub/road.js" "$out/"
echo "web-screen: $out"
