#!/usr/bin/env zsh
# app-key.sh window|bundle [<checkout>]: the key of what that half of an app is made of, by content, committed or not:
# the names and contents of every file git knows or would add under its paths. The one place that says what the window
# and the bundle are made of. An app carries its window's key (scripts/ship-app.sh), and a bundle goes live alone
# only where the window has the same one (scripts/deploy.sh): the routes both speak are part of it.
set -eu
setopt null_glob
half="${1:?usage: app-key.sh window|bundle [<checkout>]}"
cd "${2:-${0:A:h:h}}"
case $half in
  bundle) paths=(VERSION hub contract plugins scripts/build-intra-bundle.sh scripts/programs-build.sh scripts/blood.sh scripts/lib package.json NOTICE ui/assets ui/package.lock) ;;
  window) paths=(ui contract/routes plugins/*/routes.json hub/theme-defaults.json scripts/blood.sh scripts/lib scripts/app-fonts.sh scripts/deploy.sh) ;;
  *) print -u2 "app-key: no half named $half"; exit 2 ;;
esac
# A folder that moved must be named here again, never drop out of the key unseen.
for path_ in $paths; do [[ -e $path_ ]] || { print -u2 "app-key: $path_ is not in $PWD: say here where it went"; exit 1; }; done
git ls-files -z --cached --others --exclude-standard --deduplicate -- $paths |
  perl -0 -MDigest::SHA -ne 'BEGIN { $all = Digest::SHA->new(256) } chomp; next if !-f && !-l;
    $all->add("$_\0"); -l ? $all->add("link:" . readlink) : $all->addfile($_); END { print substr($all->hexdigest, 0, 16), "\n" }'
