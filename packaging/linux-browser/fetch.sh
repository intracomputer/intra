#!/usr/bin/env bash
# Chromium with our fork and the Linux changes, ready to build, in <folder>/src. It ends at gn gen.
#   packaging/linux-browser/fetch.sh <new folder>
# Run from a checkout of this repo. It needs ~25 GB, python3, git, curl, xz, pkg-config, bison, Go and the GLib headers.
# Our fork of Chromium comes from a repository of its own, INTRA_FORK. What a release holds of it is published beside that release.
set -euo pipefail

version=159.0.8154.112
sum=3a8baafad4d3c8d02d4be08255a64494e5f00487aaeb678a1a15f33b91d8b9ba

here="$(cd "$(dirname "$0")" && pwd)"
repo="$(git -C "$here" rev-parse --show-toplevel)"
into="${1:?the folder to make}"
[ ! -e "$into/src" ] || { echo "fetch: $into/src is already there" >&2; exit 1; }
mkdir -p "$into/src"
into="$(cd "$into" && pwd)"
src="$into/src"
gcs=https://commondatastorage.googleapis.com

# get <url> <file> [sha256]
get() {
  curl -fsSL --retry 3 -o "$2" "$1"
  [ -z "${3:-}" ] || echo "$3  $2" | sha256sum --quiet -c
}
# dep <path in DEPS> <object name contains>: its bucket/object and sha256, as this Chromium pins them.
dep() {
  python3 -I - "$src/DEPS" "$1" "$2" <<'PY'
import sys
scope = {'Var': lambda n: scope['vars'][n], 'Str': str}
exec(open(sys.argv[1]).read(), scope)
entry = scope['deps'][sys.argv[2]]
for o in entry['objects']:
    if sys.argv[3] in o['object_name'] or sys.argv[3] in o.get('output_file', ''):
        print(entry['bucket'] + '/' + o['object_name'], o['sha256sum'])
        break
else:
    sys.exit('fetch: DEPS names no ' + sys.argv[3])
PY
}

echo "fetch: the source (0.98 GB, 8.5 GB unpacked)"
get "$gcs/chromium-browser-official/chromium-$version-lite.tar.xz" "$into/chromium.tar.xz" "$sum"
tar -xf "$into/chromium.tar.xz" -C "$src" --strip-components=1
rm "$into/chromium.tar.xz"

echo "fetch: our fork, then Linux"
git -C "$repo" fetch -q --no-tags "${INTRA_FORK:-https://github.com/intracomputer/intra-ops.git}" wip/browser-source
git -C "$repo" show "FETCH_HEAD:$version/fork.patch.xz" | xz -d > "$into/fork.patch"
# A repository of its own, so that git apply does not look for one above it.
git -C "$src" init -q
git -C "$src" apply --whitespace=nowarn "$into/fork.patch"
git -C "$src" apply --directory=v8 "$src"/intra/patches/v8/*.patch
# Our changes inside the repositories nested in the source: nested/<path with + for />.patch.
for patch in $(git -C "$repo" ls-tree --name-only FETCH_HEAD nested/); do
  inside="${patch#nested/}"; inside="${inside%.patch}"; inside="${inside//+//}"
  git -C "$repo" show "FETCH_HEAD:$patch" > "$into/nested.patch"
  git -C "$src" apply --whitespace=nowarn --directory="$inside" "$into/nested.patch"
done
git -C "$src" apply --whitespace=nowarn "$here/linux.patch"
# Intra's own version, which the build writes into the program (linux.patch).
printf 'INTRA_VERSION=%s\n' "$(cat "$repo/VERSION")" > "$src/chrome/INTRA_VERSION"

echo "fetch: the toolchains Google pins for this version"
cd "$src"
python3 build/linux/sysroot_scripts/install-sysroot.py --arch=amd64
python3 tools/clang/scripts/update.py
python3 tools/rust/update_rust.py
read -r object hash <<<"$(dep src/third_party/node/linux node-linux-x64)"
mkdir -p third_party/node/linux
get "$gcs/$object" "$into/node.tar.gz" "$hash"
tar -xzf "$into/node.tar.gz" -C third_party/node/linux
read -r object hash <<<"$(dep src/third_party/llvm-libclang Linux_x64)"
mkdir -p third_party/llvm-libclang
get "$gcs/$object" "$into/libclang.tar.xz" "$hash"
tar -xJf "$into/libclang.tar.xz" -C third_party/llvm-libclang
rm "$into/node.tar.gz" "$into/libclang.tar.xz"
# Dawn generates sources with Go. It pins one from chrome-infra-packages; this takes the machine's.
command -v go >/dev/null || { echo "fetch: install Go 1.26 or newer" >&2; exit 1; }
mkdir -p third_party/dawn/tools/golang
ln -s "$(go env GOROOT)" third_party/dawn/tools/golang/linux-amd64

mkdir -p out/Default
cp "$here/args.gn" out/Default/args.gn
buildtools/linux64/gn gen out/Default --fail-on-unused-args
echo "fetch: ready. In $src: third_party/ninja/ninja -C out/Default chrome"
