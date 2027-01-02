#!/usr/bin/env bash
# Makes intra_<version>_<arch>.deb from the folder pack.sh makes. It is published only as part of a release that has been approved.
#   packaging/linux-deb/deb.sh <intra-linux-x64 folder or its .tar.xz> <out folder>
# With INTRA_APT_URL (where the list is served) and INTRA_APT_KEY (the file of the public key that signs it),
# the package adds its own list of the system's updates (list.sh). Without them it adds none.
# Where files go, the menu entry, the sandbox and what postinst and postrm do are Chromium's
# (chrome/installer/linux), with Helium's menu actions.
# Wants dpkg-dev (dpkg-shlibdeps, dpkg-deb). Build it on the oldest system it is to run on: Ubuntu 24.04.
set -euo pipefail

url="${INTRA_APT_URL:-}" key="${INTRA_APT_KEY:-}"
if [ -n "$url$key" ]; then
  [ -n "$url" ] && [ -f "$key" ] || { echo "deb: INTRA_APT_URL and INTRA_APT_KEY, a file, go together" >&2; exit 2; }
  [[ "$url" =~ ^https?://[^[:space:]]+$ ]] || { echo "deb: INTRA_APT_URL is not an http or https address" >&2; exit 2; }
  key="$(realpath "$key")"
fi
from="$(realpath "${1:?usage: deb.sh <folder or tar.xz> <out folder>}")"
mkdir -p "${2:?usage: deb.sh <folder or tar.xz> <out folder>}"
out="$(realpath "$2")"
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
root="$work/root"
app="$root/opt/intra"
mkdir -p "$app" "$root/DEBIAN" "$work/debian"

if [ -d "$from" ]; then cp -a "$from/." "$app/"; else tar -xf "$from" -C "$app" --strip-components=1; fi
for one in intra intra-browser chrome-sandbox librune_window.so libwgpu_native.so intra.desktop intra-bundle/hub intra-bundle/version intra-bundle/licences.html; do
  [ -e "$app/$one" ] || { echo "deb: the folder has no $one: make it with packaging/linux-browser/pack.sh" >&2; exit 1; }
done

# The app's version, then the time of the commit its hub was built from: the hub takes a newer bundle by that time, so a
# package that is higher for dpkg is also newer for the hub.
version="$(cat "$repo/VERSION")+$(cut -d' ' -f2 "$app/intra-bundle/version")"
arch="$(dpkg --print-architecture)"

# In the path, in the menu, with its icons.
mkdir -p "$root/usr/bin" "$root/usr/share/applications" "$root/usr/share/doc/intra"
ln -s /opt/intra/intra "$root/usr/bin/intra"
cp "$app/intra.desktop" "$root/usr/share/applications/intra.desktop"
rm "$app/intra.desktop"
for icon in "$app"/intra-[0-9]*.png; do
  size="${icon##*-}"
  size="${size%.png}"
  mkdir -p "$root/usr/share/icons/hicolor/${size}x$size/apps"
  mv "$icon" "$root/usr/share/icons/hicolor/${size}x$size/apps/intra.png"
done
cp "$repo/LICENSE" "$repo/NOTICE" "$here/README.Debian" "$root/usr/share/doc/intra/"
mkdir -p "$app/apparmor.d"
cp "$here/apparmor" "$app/apparmor.d/intra"

# Intra's own list of updates: what list.sh puts in place, and the day's run of it.
if [ -n "$url" ]; then
  mkdir -p "$app/apt" "$app/cron" "$root/etc/cron.daily"
  # Through a keyring of its own, so that only public keys can come out, in the binary form apt reads.
  mkdir -m 700 "$work/gpg"
  gpg --homedir "$work/gpg" --batch --quiet --import "$key"
  gpg --homedir "$work/gpg" --batch --export >"$app/apt/intra.gpg"
  gpgconf --homedir "$work/gpg" --kill all
  [ -s "$app/apt/intra.gpg" ] || { echo "deb: INTRA_APT_KEY holds no public key" >&2; exit 1; }
  cat >"$app/apt/intra.sources" <<SOURCES
### THIS FILE IS AUTOMATICALLY CONFIGURED ###
# Changes to this file will not be preserved, but for "Enabled: no", which switches updates off.
# This file will not be recreated if removed.
X-Repolib-Name: Intra
Types: deb
URIs: $url
Suites: stable
Components: main
Architectures: $arch
Signed-By: /usr/share/keyrings/intra.gpg
SOURCES
  cp "$here/list.sh" "$app/cron/intra"
  ln -s /opt/intra/cron/intra "$root/etc/cron.daily/intra"
fi

# All of it root's and written by root alone: the hub starts nothing that another user can write.
find "$root" -type d -exec chmod 755 {} +
find "$root" -type f -exec chmod go-w,a+r {} +
chmod 755 "$app/intra" "$app/intra-browser" "$app/chrome_crashpad_handler"
[ -z "$url" ] || chmod 755 "$app/cron/intra"
# The sandbox helper, as Chrome ships it.
chmod 4755 "$app/chrome-sandbox"

# What the files link to, asked of the files, and what they only open when they run (depends).
printf 'Source: intra\n\nPackage: intra\nArchitecture: %s\n' "$arch" > "$work/debian/control"
elves=()
while IFS= read -r -d '' one; do
  [ "$(head -c4 "$one" | tr -d '\0')" != $'\x7fELF' ] || elves+=("-e$one")
done < <(find "$app" -type f -print0)
linked="$(cd "$work" && dpkg-shlibdeps -O -l"$app" "${elves[@]}" | sed -n 's/^shlibs:Depends=//p')"
[ -n "$linked" ] || { echo "deb: dpkg-shlibdeps named nothing" >&2; exit 1; }
opened="$(grep -v -e '^#' -e '^$' "$here/depends" | paste -sd, | sed 's/,/, /g')"

cat > "$root/DEBIAN/control" <<CONTROL
Package: intra
Version: $version
Section: web
Priority: optional
Architecture: $arch
Maintainer: Intra <332071708+intracomputer[bot]@users.noreply.github.com>
Installed-Size: $(du -sk --exclude=DEBIAN "$root" | cut -f1)
Depends: $linked, $opened
Provides: www-browser, gnome-www-browser
Description: Browser and workspace for coding agents
 Intra is a web browser and an agentic workspace in one app.
CONTROL
cp "$here/postinst" "$here/prerm" "$here/postrm" "$root/DEBIAN/"
chmod 755 "$root/DEBIAN/postinst" "$root/DEBIAN/prerm" "$root/DEBIAN/postrm"

deb="$out/intra_${version}_$arch.deb"
dpkg-deb --root-owner-group -Zxz --build "$root" "$deb" >/dev/null
echo "$deb"
