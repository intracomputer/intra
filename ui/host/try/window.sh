#!/usr/bin/env zsh
# ui/host/try/window.sh <folder>: builds the off-screen window (window.m) into <folder>, with the kit's fonts beside it.
set -eu
here="${0:A:h}" out="${1:?usage: window.sh <folder>}"
repo="${here:h:h:h}"
mkdir -p "$out"
clang -std=c23 -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework AppKit -framework QuartzCore "$here/away_test.m" -o "$out/away_test"
# Nothing is shown before the guard holds, and it ends a run whose window comes back. It says of each window it catches, and here
# five are put out on purpose.
"$out/away_test" 2>/dev/null
if "$out/away_test" back 2>/dev/null; then
  print -u2 "window.sh: the guard let a window onto a display"
  exit 1
fi
# macOS swaps the calls below AppKit only for a library, so the hold on the front is one beside the program.
clang -std=c23 -fobjc-arc -Wall -Wextra -Wno-unused-parameter -Wno-pragma-once-outside-header -framework AppKit -framework Carbon \
  -dynamiclib -undefined dynamic_lookup -install_name @loader_path/front.dylib -x objective-c "$here/front.h" -o "$out/front.dylib"
clang -std=c23 -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework AppKit -framework QuartzCore -framework Carbon "$here/front_test.m" "$out/front.dylib" -o "$out/front_test"
"$out/front_test" "$out/front.log"
clang -std=c23 -fobjc-arc -Wall -Wextra -Wno-unused-parameter -framework AppKit -framework QuartzCore -framework WebKit -framework Carbon "$here/window.m" "$out/front.dylib" -o "$out/window"
"$repo/scripts/app-fonts.sh" "$out/fonts"
