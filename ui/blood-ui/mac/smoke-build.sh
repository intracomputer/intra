#!/bin/sh
# What mac_smoke_tests.blood compiles, run where `blood-ui/` stands.
#   smoke-build.sh arc                                      the host's files and smoke_mac.m have no warning, and none compiles without ARC
#   smoke-build.sh <kind> "<host file>..." <for clang>...   a test's own file with those of the host's, as `-o` says. The kind is what
#                                                           metal_mac.m is compiled with: linear, srgb or probe (UI_METAL_TEST)
# Every test links the same host, and nearly all its time went into compiling that. Each file of it is compiled once here, side by
# side, and kept under a name made of all that goes into it, so a change makes another. Nothing waits: two tests that begin at once
# may both compile a file, and each puts it there whole.
set -eu
mac=blood-ui/mac
strict="-std=c23 -Wall -Wextra -Werror"

if [ "$1" = arc ]; then
    said=$(mktemp -d); trap 'rm -rf "$said"' EXIT
    set -- shell_mac metal_mac a11y_mac movie_mac web_film_mac smoke_mac
    for f; do
        { xcrun clang $strict -fobjc-arc -fsyntax-only "$mac/$f.m" 2>&1 || echo "it does not compile"; } > "$said/$f.with" &
        { ! xcrun clang -std=c23 -fno-objc-arc -fsyntax-only "$mac/$f.m" 2>&1 || echo "it compiles"; } > "$said/$f.without" &
    done
    wait
    bad=0
    for f; do
        [ ! -s "$said/$f.with" ] || { echo "$f.m, with ARC:"; cat "$said/$f.with"; bad=1; }
        grep -q "pkg/ui/mac requires -fobjc-arc" "$said/$f.without" && ! grep -qx "it compiles" "$said/$f.without" || { echo "$f.m is not refused without ARC:"; cat "$said/$f.without"; bad=1; }
    done
    exit $bad
fi

kind=$1 host=$2; shift 2
case $kind in
    linear) set_as= ;;
    srgb) set_as=-DUI_BLEND_SRGB=1 ;;
    probe) set_as=-DUI_METAL_TEST ;;
    *) echo "smoke-build: no kind is named $kind" >&2; exit 2 ;;
esac
kept="${TMPDIR:-/tmp}/intra-smoke-objects"
mkdir -p "$kept"
find "$kept" -type f -mtime +1 -delete 2>/dev/null || :
shared=$({ xcrun clang --version; cat "$0" blood-ui/*.h $mac/*.h $mac/*.inc $mac/*.metallib; } | shasum -a 256)
objects=
for f in $host; do
    as=
    ! grep -qE "UI_BLEND_SRGB|UI_METAL_TEST" "$mac/$f.m" blood-ui/*.h $mac/*.h || as=$set_as
    o="$kept/$f-$({ echo "$shared $as"; cat "$mac/$f.m"; } | shasum -a 256 | cut -c1-32).o"
    objects="$objects $o"
    if [ -s "$o" ]; then touch "$o"; else { xcrun clang $strict -fobjc-arc $as -c "$mac/$f.m" -o "$o.$$" && mv "$o.$$" "$o"; } & fi
done
wait
for o in $objects; do [ -s "$o" ] || { echo "smoke-build: $o was not made" >&2; exit 1; }; done
exec xcrun clang $strict -fobjc-arc $set_as -Iblood-ui -Iblood-ui/mac "$@" $objects \
    -framework Cocoa -framework Metal -framework QuartzCore -framework CoreText -framework ImageIO -framework UniformTypeIdentifiers \
    -framework Carbon -framework CoreVideo -framework IOSurface -framework AVFoundation -framework CoreMedia -framework Network \
    -framework CFNetwork -framework Security
