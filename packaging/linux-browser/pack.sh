#!/usr/bin/env bash
# Packs a built Chromium as intra-linux-x64.tar.xz. It is published only inside a release that has been approved.
#   packaging/linux-browser/pack.sh <src> <librune folder> <hub bundle> <out folder>
# <librune folder> is what ui/host/try/linux/app.sh makes, <hub bundle> what `scripts/linux-hub.sh bundle` makes.
# It wants python3, and Blood where `scripts/cloud-setup.sh` puts it, for the licences page.
# <src> is the Chromium tree that was built, or a folder this packed before, whose browser is taken again with a new
# window, hub and programs (docs/CLOUD.md). WGPU names libwgpu_native.so when it is not in /usr/local/lib.
set -euo pipefail

src="$(realpath "${1:?usage: pack.sh <src> <librune folder> <hub bundle> <out folder>}")"
lib="$(realpath "${2:?}")"
hub="$(realpath "${3:?}")"
mkdir -p "${4:?}"
out="$(realpath "$4")"
if [ -x "$src/intra-browser" ]; then
  built="$src" browser="$src/intra-browser" sandbox="$src/chrome-sandbox"
  strip="$(command -v llvm-strip || command -v llvm-strip-19)" || { echo "pack: llvm-strip is not in the path" >&2; exit 1; }
else
  built="$src/out/Default" browser="$src/out/Default/chrome" sandbox="$src/out/Default/chrome_sandbox"
  strip="$src/third_party/llvm-build/Release+Asserts/bin/llvm-strip"
fi
wgpu="${WGPU:-/usr/local/lib/libwgpu_native.so}"
[ -f "$wgpu" ] || { echo "pack: $wgpu is not there (scripts/cloud-setup.sh puts it there)" >&2; exit 1; }
command -v patchelf >/dev/null || { echo "pack: patchelf is not in the path" >&2; exit 1; }
into="$out/intra-linux-x64"
[ ! -e "$into" ] || { echo "pack: $into is already there" >&2; exit 1; }
mkdir -p "$into/locales"

# The program is Intra's, never `chrome`. `intra-browser` is the browser itself, the name the hub knows it by, beside
# intra-bundle/ (hub/blood/trust/LINUX.md). `intra` opens it on the person's own folder: without --intra-root there is
# no hub and Chromium's own window stays.
cp "$browser" "$into/intra-browser"
cat > "$into/intra" <<'SH'
#!/bin/sh
data="${XDG_DATA_HOME:-}"
case "$data" in /*) ;; *) data="$HOME/.local/share" ;; esac
# What Chromium calls to start itself again, and writes into a shortcut of a web app.
export CHROME_WRAPPER="$(readlink -f "$0")"
# Under a hub, `intra` with a word is the hub's command, as agents are told to run it (`intra browser run`). With no
# word, a switch, an address or a file it is the app, as a link opened from there is.
if [ -n "${INTRA_CLI:-}" ]; then
  case "${1:-}" in
    --help | --root | --root=*) exec "$INTRA_CLI" "$@" ;;
    "" | -* | *[:/.]*) ;;
    *) exec "$INTRA_CLI" "$@" ;;
  esac
fi
# The hub takes no folder that others can write, and Ubuntu's usual umask, 002, makes one. So each folder of this
# person's below their home, on the way to Intra's own, loses that right and nothing else. The home itself is left as it
# is, as is what a link leads to, and the hub goes on refusing both.
home="${HOME%/}"
case "$home:$data/" in
  /*:"$home"/*)
    at="$home" rest="${data#"$home"}/intra"
    while [ -n "$rest" ]; do
      name="${rest%%/*}"
      case "$rest" in */*) rest="${rest#*/}" ;; *) rest="" ;; esac
      case "$name" in "" | .) continue ;; ..) break ;; esac
      at="$at/$name"
      [ -d "$at" ] && [ ! -L "$at" ] || break
      [ ! -O "$at" ] || chmod go-w "$at"
    done
    ;;
esac
exec "$(dirname "$CHROME_WRAPPER")/intra-browser" --intra-root="$data/intra" "$@"
SH
chmod 755 "$into/intra"
cp "$built/chrome_crashpad_handler" "$into/"
# Set-user-ID root once installed, for a system that lets no user make a namespace. It is not set here.
cp "$sandbox" "$into/chrome-sandbox"
for one in chrome_100_percent.pak chrome_200_percent.pak resources.pak icudtl.dat v8_context_snapshot.bin \
    libEGL.so libGLESv2.so libvk_swiftshader.so libvulkan.so.1 vk_swiftshader_icd.json; do
  cp "$built/$one" "$into/"
done
cp "$built"/locales/*.pak "$into/locales/"
[ ! -d "$built/MEIPreload" ] || cp -r "$built/MEIPreload" "$into/"
[ ! -d "$built/resources" ] || cp -r "$built/resources" "$into/"

# Our window, its fonts, and the hub with its programs, where the browser looks for them.
cp "$lib/librune_window.so" "$into/"
cp -r "$lib/fonts" "$into/fonts"
cp -r "$hub" "$into/intra-bundle"
# The app's own version, which the hub tells (Settings > About), as scripts/build-intra-bundle.sh writes it.
cp "$(dirname "$0")/../../VERSION" "$into/intra-bundle/app-version"
# The window draws with wgpu, which no distribution ships: it travels beside it.
cp "$wgpu" "$into/libwgpu_native.so"

# Intra's icon, never the Chromium tree's: the sizes Windows' icon file already holds as PNG.
python3 -I - "$(dirname "$0")/../../scripts/windows/intra.ico" "$into" <<'PY'
import struct, sys
ico = open(sys.argv[1], "rb").read()
found = {}
for at in range(6, 6 + 16 * struct.unpack_from("<H", ico, 4)[0], 16):
    size, length, start = ico[at] or 256, *struct.unpack_from("<II", ico, at + 8)
    found[size] = ico[start:start + length]
for size in (24, 48, 64, 128, 256):
    if not found.get(size, b"").startswith(b"\x89PNG"):
        sys.exit(f"pack: {sys.argv[1]} has no PNG of {size}")
    with open(f"{sys.argv[2]}/intra-{size}.png", "wb") as file:
        file.write(found[size])
PY
# X11's class is the desktop file's name with a capital; Wayland's app_id is the name itself.
cat > "$into/intra.desktop" <<'DESKTOP'
[Desktop Entry]
Version=1.0
Type=Application
Name=Intra
GenericName=Web Browser
Exec=intra %U
Icon=intra
Terminal=false
StartupWMClass=Intra
Categories=Network;WebBrowser;
MimeType=text/html;application/xhtml+xml;x-scheme-handler/http;x-scheme-handler/https;
Actions=new-window;new-private-window;

[Desktop Action new-window]
Name=New Window
Exec=intra

[Desktop Action new-private-window]
Name=New Private Window
Exec=intra --incognito
DESKTOP

"$strip" "$into/intra-browser" "$into/chrome_crashpad_handler" "$into/chrome-sandbox" "$into"/*.so "$into/libvulkan.so.1"
# The window finds wgpu beside itself, never in a folder of the machine it was built on.
patchelf --set-rpath '$ORIGIN' "$into/librune_window.so"
# The hub starts nothing that another user can write.
chmod -R go-w "$into"
# Whose code all of it is, as the page Settings > About opens (scripts/lib/licences.py, from NOTICE). Nothing is packed
# whose licence is not known.
repo="$(cd "$(dirname "$0")/../.." && pwd)"
python3 -I "$repo/scripts/lib/licences.py" "$repo" "$into" \
  "${BLOOD_HOME:-$HOME/.blood}/toolchains/v$(cat "$repo/plugins/blood-sdk/VERSION")" "$into/intra-bundle/licences.html"
tar -C "$out" -I 'xz -T0 -6' --owner=0 --group=0 -cf "$out/intra-linux-x64.tar.xz" intra-linux-x64
du -sh "$into" "$out/intra-linux-x64.tar.xz"
