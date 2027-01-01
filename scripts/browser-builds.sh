#!/bin/sh
# browser-builds.sh: prints the one folder of published browsers: <commit>/Chromium.app each, and `current`, a link to the
# one to use. This is the only place its name stands (browser-builds-guard.mjs): everything that publishes, reads or
# clears browsers asks here. chromium/build-release.sh, outside this repo, reads this file from intra/main.
# A browser that is not safe with older checkouts gets a folder of a new name, published to from the main that has what it needs:
# every other checkout stays with the browser it knows. `-pages`: the browser places a list of pages and no longer
# hears a window that sends one rectangle. Before it, `-panel`: a page's Choose File is a real macOS panel there, also under
# test, and only the driver since #2930 keeps it off the display (#2933).
# CHROMIUM_BUILDS is another folder, for a test or a rehearsal; INTRA_WORK_ROOT is another disk.
printf '%s\n' "${CHROMIUM_BUILDS:-${INTRA_WORK_ROOT:-/Volumes/IntraWork}/chromium-builds-pages}"
