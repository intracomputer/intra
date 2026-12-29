#!/usr/bin/env zsh
# ui/host/try/sites.sh: what Code's Preview may open (sites_test.m), with a server on this Mac's own address. No window.
set -eu
here="${0:A:h}" out="$(mktemp -d)"
server=
trap '[[ -n $server ]] && kill $server 2>/dev/null; rm -rf "$out"' EXIT
clang -std=c23 -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework AppKit -framework QuartzCore -framework WebKit \
  "$here/sites_test.m" "$here/../mac/sites.m" "$here/../mac/pages.m" -o "$out/sites"
python3 -I "$here/sites.py" "$out" & server=$!
for _ in {1..100}; do [[ -s $out/port ]] && break; sleep 0.05; done
"$out/sites" "$(<"$out/port")" "$out/asked"
