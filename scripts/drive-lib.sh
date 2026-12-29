#!/bin/zsh
# drive-lib.sh: prints the path of the in-process driver (ui/host/try/drive.m) as a library,
# compiled when it or what it includes changed: to a temp path, then renamed, so runs side by side never see half
# of one. ./dev qa loads it into the app it starts.
set -eu
try=${0:A:h:h}/ui/host/try src=${0:A:h:h}/ui/host/try/drive.m keys=${0:A:h:h}/ui/stories/mac/keyboard.h
# ./dev replaces HOME with a throwaway profile: the cache is the real home's.
home=$(dscl . -read /Users/$USER NFSHomeDirectory 2>/dev/null | awk '{print $NF}')
[[ -n $home && -d $home ]] || home=$HOME
cache=$home/Library/Caches/intra-drive; mkdir -p $cache
lib=$cache/drive-$(cat $src $try/away.h $try/drop.h $try/front.h $try/panel.h $keys | shasum | cut -c1-12).dylib
if [[ ! -f $lib ]]; then
  print -u2 "drive: compiling the driver (budget 60s)"
  tmp=$lib.tmp.$$.$RANDOM
  trap 'rm -f $tmp' EXIT
  perl -e 'alarm 60; exec @ARGV' clang -dynamiclib -fobjc-arc -fmodules -O1 -mmacosx-version-min=13.0 \
    -framework AppKit -framework Carbon -framework AudioToolbox -framework AVFoundation -framework Vision -framework QuartzCore -framework ImageIO -lz \
    -Wl,-U,_CGSSetWindowAlpha,-U,_CGSSetWindowListAlpha,-U,_SLSTransactionSetWindowAlpha $(sed -n 's/^BELOW(\(.*\)).*/-Wl,-U,_\1/p' $try/front.h) -o $tmp $src
  mv -f $tmp $lib
fi
print -r -- $lib
