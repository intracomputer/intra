#!/usr/bin/env zsh
# pairs.sh <folder> <component,…> [--theirs]: arene's docs demos beside the kit's own drawing of them (`ui/gallery/demo_*.blood`), in
# every state, dark and light, and where they differ, worst first; <folder>/diff has each pair side by side with its difference.
# --theirs draws arene's half again from its site. Their clone (INTRA_ARENE) names the demos.
set -eu
repo="${0:A:h:h:h}" out="${1:A}" list=$2; mkdir -p "$out/ours"
arene="${INTRA_ARENE:-$HOME/Development/intra/refs/arene}"
fonts="$out/.fonts"; "$repo/scripts/app-fonts.sh" "$fonts" >/dev/null
[[ ${3-} == --theirs || ! -f $out/jobs-${list%%,*}.tsv ]] && node "$repo/scripts/arene/theirs.mjs" "$out" "$list" "$fonts" "$arene"
for c in ${(s:,:)list}; do cat "$out/jobs-$c.tsv"; done > "$out/.jobs"
"$repo/scripts/blood.sh" pictures ui "$out/ours" "$out/.jobs"
python3 -I "$repo/scripts/arene/compare.py" "$out" "$list"
