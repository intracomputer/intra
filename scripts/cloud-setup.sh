#!/bin/sh
# cloud-setup.sh: puts a new Linux machine in order for this repo (docs/CLOUD.md): zsh and rsync for our scripts, clang, the libraries
# the kit's Linux host draws words with, Blood at the version plugins/blood-sdk/VERSION pins, and the packages the locks pin. Run again,
# it does only what is missing. It asks for no secret.
set -eu
[ "$(uname -s)" = Linux ] || { echo "cloud-setup: this is for a Linux machine; on a Mac: ./dev setup" >&2; exit 2; }
repo="$(cd "$(dirname "$0")/.." && pwd)"
version="$(cat "$repo/plugins/blood-sdk/VERSION")"

want="zsh rsync perl python3 clang pkg-config libfreetype-dev libharfbuzz-dev libfontconfig-dev libxkbcommon-dev libwayland-dev libxcb1-dev libxcb-randr0-dev libdbus-1-dev"
missing=""
for one in $want; do
  dpkg-query -W -f '${Status}' "$one" 2>/dev/null | grep -q 'install ok installed' || missing="$missing $one"
done
if [ -n "$missing" ]; then
  root=""
  [ "$(id -u)" = 0 ] || root=sudo
  # A list that is a few days old names files that are gone.
  $root apt-get update -qq || echo "cloud-setup: a package list did not load; going on with the others" >&2
  $root env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq $missing >/dev/null
fi
major="$(clang -dumpversion | cut -d. -f1)"
[ "$major" -ge 16 ] || { echo "cloud-setup: Blood needs clang 16 or newer, this is $major" >&2; exit 1; }

case "$(uname -m)" in
  x86_64) host=linux-x86_64 ;;
  aarch64) host=linux-arm64 ;;
  *) echo "cloud-setup: there is no Blood for $(uname -m)" >&2; exit 1 ;;
esac
tools="${BLOOD_HOME:-$HOME/.blood}/toolchains"
if [ ! -x "$tools/v$version/blood" ]; then
  file="blood-$version-$host.tar.gz"
  from="https://github.com/anomalyco/blood/releases/download/v$version"
  mkdir -p "$tools"
  new="$(mktemp -d "$tools/.new-XXXXXX")"
  trap 'rm -rf "$new"' EXIT
  curl -fsSL --retry 3 -o "$new/$file" "$from/$file"
  curl -fsSL --retry 3 -o "$new/sums" "$from/SHA256SUMS.txt"
  grep -E "^[0-9a-f]{64} [ *]$file\$" "$new/sums" > "$new/sum" || { echo "cloud-setup: the release has no checksum for $file" >&2; exit 1; }
  (cd "$new" && sha256sum --quiet -c sum) || { echo "cloud-setup: $file is not what its checksum says" >&2; exit 1; }
  mkdir "$new/out"
  tar -xzf "$new/$file" -C "$new/out" --no-same-owner
  at="$(dirname "$(find "$new/out" -maxdepth 2 -name blood -type f | head -1)")"
  [ -x "$at/blood" ] || { echo "cloud-setup: $file holds no blood" >&2; exit 1; }
  mv "$at" "$tools/v$version"
fi
"$tools/v$version/blood" --version
"$repo/scripts/blood.sh" fetch
