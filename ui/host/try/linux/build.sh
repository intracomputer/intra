#!/bin/sh
# build.sh <out>: the window program (window.blood) as <out>, built from this checkout's ui/ with wgpu-native v29, which has to
# be in /usr/local, and with clang 19 or newer (ui/blood-ui/linux/AGENTS.md). The fonts it wants are written beside it, in <out>.fonts.
set -eu
[ "$(uname -s)" = Linux ] || { echo "build.sh: this is for a Linux machine" >&2; exit 2; }
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../../../.." && pwd)"
out="$(realpath -m "${1:?usage: build.sh <out>}")"
[ -f /usr/local/include/webgpu/webgpu.h ] || { echo "build.sh: no wgpu-native in /usr/local" >&2; exit 2; }
"$repo/scripts/blood.sh" stage "$repo/ui"
# The renderer takes its shaders in with `#embed`, which clang has from 19 on.
if [ "$(clang -dumpversion | cut -d. -f1)" -lt 19 ]; then
  newer="$(command -v clang-19)" || { echo "build.sh: clang 19 or newer is needed" >&2; exit 2; }
  mkdir -p "$out.clang" && ln -sf "$newer" "$out.clang/clang"
  PATH="$out.clang:$PATH"
fi
caches="$HOME/Library/Caches/intra-blood"
copy=""
for from in "$caches"/work/ui.reload-*/.from; do
  [ "$(cat "$from")" != "$repo/ui" ] || copy="$(dirname "$from")"
done
[ -n "$copy" ] || { echo "build.sh: blood.sh staged no copy" >&2; exit 1; }
mkdir -p "$copy/linuxwindow"
cp "$here/window.package" "$copy/linuxwindow/package.blood"
cp "$here/window.blood" "$copy/linuxwindow/window.blood"
sed -i 's/^    members: \[$/&\n        "linuxwindow",/' "$copy/workspace.blood"
"$repo/scripts/app-fonts.sh" "$out.fonts"
cd "$copy"
BLOOD_PKG_CACHE="$caches/pkgs" BLOOD_DEV_BACKEND=llvm "${BLOOD_HOME:-$HOME/.blood}/toolchains/v$(cat "$repo/plugins/blood-sdk/VERSION")/blood" \
  build linuxwindow.main --dev -o "$out"
