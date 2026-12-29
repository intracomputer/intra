#!/usr/bin/env zsh
# The proof that no app is built with something whose licence is not known (scripts/lib/licences.py): this checkout as it
# is passes, and with one made-up thing at a time in a copy of it, it does not, and names that thing.
set -eu
repo="${0:A:h:h}"
at="$(mktemp -d "${TMPDIR:-/tmp}/licences.XXXXXX")"
trap 'rm -rf "$at"' EXIT
blood="${BLOOD_HOME:-$HOME/.blood}/toolchains/v$(<"$repo/plugins/blood-sdk/VERSION")"
fail() { print -u2 "licences-test: $1"; [[ ! -f $at/said ]] || cat "$at/said" >&2; exit 1; }

# The files git knows or would add, and a bundle of two small programs.
cd "$repo"
mkdir -p "$at/repo" "$at/bundle/plugins/git"
git ls-files -z --cached --others --exclude-standard --deduplicate -- NOTICE LICENSE ui plugins hub/blood scripts/lib |
  perl -0 -ne 'chomp; print "$_\0" if -e' | rsync -a --from0 --files-from=- "$repo/" "$at/repo/"
git -C "$at/repo" init -q && git -C "$at/repo" add -A
print 'int main(void) { return 0; }' > "$at/main.c"
xcrun clang -o "$at/bundle/hub" "$at/main.c"
cp "$at/bundle/hub" "$at/bundle/plugins/git/git-program"

page() { python3 -I "$repo/scripts/lib/licences.py" "$at/repo" "$at/bundle" "$blood" "$at/licences.html" > "$at/said" 2>&1; }
refuses() {
  rm -f "$at/licences.html"
  ! page || fail "$1: the page was written"
  grep -qF -- "$2" "$at/said" || fail "$1: it does not name $2"
  [[ ! -f $at/licences.html ]] || fail "$1: a page is there"
  print "PASS $1"
}
# with <file> <perl>: the file changed so, until `back`.
with() { cp "$at/repo/$1" "$at/kept"; changed="$1"; perl -0pi -e "$2" "$at/repo/$1"; ! cmp -s "$at/kept" "$at/repo/$1" || fail "nothing changed in $1"; }
back() { cp "$at/kept" "$at/repo/$changed"; }

page || fail "this checkout"
for words in "comes with no warranty" "END OF TERMS AND CONDITIONS" "Permission is hereby granted" "cytoscape" "Zstandard" "The Melon Authors"; do grep -qF -- "$words" "$at/licences.html" || fail "the page lacks: $words"; done
print "PASS this checkout"

with plugins/blood-sdk/package.lock 's/(deps: \[\n)/$1    LockedDep {\n      name: "madeup"\n      url: "https:\/\/example.com\/madeup.git"\n    }\n/'
refuses "a package of Blood nobody named" "madeup (plugins/blood-sdk/package.lock): from https://example.com/madeup.git"; back
with NOTICE 's/  Licence: ui\/kit\/LICENSE-arene\n//'
refuses "a project with no licence" "arene: its entry in NOTICE has no"; back
with NOTICE 's/arene\), MIT/arene), AGPL-3.0/'
refuses "a licence that asks for more" "arene: GPL-3.0 cannot take AGPL-3.0"; back
with NOTICE 's/arene\), MIT/arene), BSD-4-Clause/'
refuses "a licence GPL-3.0 cannot take" "arene: GPL-3.0 cannot take BSD-4-Clause"; back
with NOTICE 's/arene\), MIT/arene), GPL-2.0-only/'
refuses "the GPL of one other version alone" "arene: GPL-3.0 cannot take GPL-2.0-only"; back
with ui/kit/LICENSE-arene 's/$/\nAll advertising materials mentioning features of this software must display a line.\n/'
refuses "a text that says more than its name" "arene: GPL-3.0 cannot take it: its licence asks for a line"; back
with LICENSE 's/Version 3, 29 June 2007/Version 2, June 1991/'
refuses "another licence of our own" "LICENSE is not the text of GPL-3.0"; back
with NOTICE 's/arene\), MIT/arene), MPL-2.0/'
page || fail "a licence GPL-3.0 can take"
print "PASS a licence GPL-3.0 can take"; back
with NOTICE 's/arene\), MIT/arene), Madeup-1.0/'
refuses "a licence nobody knows" "arene: no licence is named"; back
with ui/assets/mermaid/licences.json 's/"licence": "ISC"/"licence": "EPL-2.0"/'
refuses "a package inside mermaid" "(in Mermaid): GPL-3.0 cannot take EPL-2.0"; back
with ui/assets/mermaid/licences.json 's/"of": "./"of": "x/'
refuses "another mermaid than the list is of" "was written for another copy"; back

print x > "$at/repo/ui/assets/fonts/Madeup.ttf"
refuses "a font" "ui/assets/fonts/Madeup.ttf"; rm "$at/repo/ui/assets/fonts/Madeup.ttf"
print '// Copyright (c) 2020 Some One\nint madeup;' > "$at/repo/ui/host/mac/madeup.m"
refuses "a copied source file" "ui/host/mac/madeup.m: it says a copyright"; rm "$at/repo/ui/host/mac/madeup.m"
cp "$at/bundle/hub" "$at/repo/plugins/blood-sdk/madeup.a"
refuses "a library beside what every program takes in" "plugins/blood-sdk/madeup.a"; rm "$at/repo/plugins/blood-sdk/madeup.a"
cp "$at/bundle/hub" "$at/repo/ui/kit/madeup.a"
refuses "a library in the tree" "ui/kit/madeup.a"; rm "$at/repo/ui/kit/madeup.a"
print x > "$at/repo/ui/kit/LICENSE-madeup"; git -C "$at/repo" add -A
refuses "a licence beside code nobody named" "ui/kit/LICENSE-madeup"; rm "$at/repo/ui/kit/LICENSE-madeup"; git -C "$at/repo" add -A
cp "$at/bundle/hub" "$at/bundle/plugins/git/madeup-tool"
refuses "a command-line tool in the bundle" "plugins/git/madeup-tool"; rm "$at/bundle/plugins/git/madeup-tool"
print 'int madeup(void) { return 0; }' > "$at/madeup.c"
xcrun clang -dynamiclib -install_name /opt/madeup/libmadeup.dylib -o "$at/libmadeup.dylib" "$at/madeup.c"
xcrun clang -o "$at/bundle/hub" "$at/main.c" "$at/libmadeup.dylib"
refuses "a library a program links" "/opt/madeup/libmadeup.dylib"
print x > "$at/bundle/hub"
refuses "a program that cannot be read" "cannot be read"
