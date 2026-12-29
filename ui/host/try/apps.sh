#!/usr/bin/env zsh
# ui/host/try/apps.sh: what the small app of an MCP server can reach (apps_test.m), with two servers on this Mac's own
# address: one it declares and one it doesn't. No window is shown.
set -eu
here="${0:A:h}" out="$(mktemp -d)"
server=
trap '[[ -n $server ]] && kill $server 2>/dev/null; rm -rf "$out"' EXIT
clang -std=c23 -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework AppKit -framework QuartzCore -framework WebKit \
  "$here/apps_test.m" "$here/../mac/apps.m" "$here/../mac/pages.m" -o "$out/apps"
python3 -I "$here/apps.py" "$out" & server=$!
for _ in {1..100}; do [[ -s $out/ports ]] && break; sleep 0.05; done
"$out/apps" $(<"$out/ports") "$out/asked" "$here/../../../plugins/agents/test/apps"
