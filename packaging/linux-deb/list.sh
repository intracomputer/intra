#!/bin/sh
# Intra's own list of the system's updates, as Google Chrome's package keeps its one (chrome/installer/linux:
# common/apt.include and common/repo.cron). The package runs this as root when it is installed or upgraded, and once a
# day (/etc/cron.daily/intra). It is in the package only when the package was built with the list's address and key.
# It downloads nothing and reads only root's files.
#
# /etc/default/intra, as Chrome's: repo_add_once="false" (or an empty file) before the first install adds no list, and
# repo_reenable_on_distupgrade="false" leaves a list that is off as it is. A list that was removed stays removed, and one
# the person switched off stays off. One a system upgrade switched off is switched on again: that is a list that is off
# on another release of the system than the one it was last on.
set -e
umask 022

from=/opt/intra/apt
defaults=/etc/default/intra
key=/usr/share/keyrings/intra.gpg
[ -f "$from/intra.sources" ] || exit 0
eval "$(apt-config shell parts 'Dir::Etc::sourceparts/d')"
sources="$parts/intra.sources"
release="$(. /etc/os-release && echo "${VERSION_CODENAME:-$VERSION_ID}")"
# A step that fails, as on a full disk, leaves no half of a file behind.
trap 'rm -f "$defaults.$$.tmp" "$sources.$$.tmp" "$key.$$.tmp"' EXIT

get() { sed -n "s/^[[:space:]]*$1=[[:space:]]*[\"']\{0,1\}\([^\"']*\).*/\1/p" "$defaults" | tail -n1; }
set_to() {
  if grep -q "^[[:space:]]*$1=" "$defaults"; then sed -i "s/^[[:space:]]*$1=.*/$1=\"$2\"/" "$defaults"
  else echo "$1=\"$2\"" >>"$defaults"; fi
}
# put <file> <at>: whole or not at all.
put() { mkdir -p "${2%/*}"; cp "$1" "$2.$$.tmp"; chmod 644 "$2.$$.tmp"; mv "$2.$$.tmp" "$2"; }
write() {
  put "$from/intra.sources" "$sources"
  set_to repo_add_once false
  set_to repo_release "$release"
}

if [ ! -e "$defaults" ]; then
  # Whole or not at all: an empty file says no list, and for good.
  printf 'repo_add_once="true"\nrepo_reenable_on_distupgrade="true"\n' >"$defaults.$$.tmp"
  chmod 644 "$defaults.$$.tmp"
  mv "$defaults.$$.tmp" "$defaults"
fi
# The key is the package's newest, whatever the list's state: it is what the list is held to.
put "$from/intra.gpg" "$key"

if [ "$(get repo_add_once)" = true ]; then
  write
elif [ -f "$sources" ]; then
  if ! grep -qiE '^Enabled:[[:space:]]*(no|false|off|0|disable|without)[[:space:]]*$' "$sources"; then
    write
  elif [ "$(get repo_reenable_on_distupgrade)" = true ]; then
    was="$(get repo_release)"
    if [ -n "$was" ] && [ "$was" != "$release" ]; then
      write
    elif [ -n "$was" ]; then
      # Off on the same release: the person's own doing, which no later upgrade undoes.
      set_to repo_release ""
    fi
  fi
fi
