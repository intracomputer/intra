#!/usr/bin/env zsh
# programs-build.sh: builds the Blood programs of this checkout into its own plug-in folders
# (gitignored), where the hub starts them in dev and in its tests. A bundle's are built by build-intra-bundle.sh.
set -eu
repo="${0:A:h:h}"
for manifest in "$repo"/plugins/*/program/package.blood(N) "$repo"/plugins/*/blood/workspace.blood(N); do
  # The browser's and computer use's programs are the Mac's alone.
  [[ $OSTYPE != darwin* && ${manifest:h:h:t} == (browser|computer) ]] || "$repo/scripts/blood.sh" build "${manifest:h:h}"
done
