#!/usr/bin/env zsh
# Runs the served hub's `share` over a building bundle, then puts back every runnable file share
# changed: an older hub's share matches by declared digest and can link its own re-signed program
# over this version's, which the new hub's trust then refuses. Runnable means an
# exec bit or a Mach-O magic; their built bytes are cloned (APFS, `cp -c`) and sha256-recorded
# first, and a changed one is unlinked and cloned back (never written through a hard-link, which
# would corrupt the served file).
#   scripts/share-guard.sh <served bundle> <building bundle>
[ -z "${INTRA_BG-}" ] && exec "${0:A:h}/bg.sh" "$0" "$@"
set -eu
served="${1:?usage: scripts/share-guard.sh <served> <building>}"
served="${served:A}"
building="${2:?usage: scripts/share-guard.sh <served> <building>}"
building="${building:A}"

# Listed by the shell: under ./dev `find` refuses the volume a version is built on, and the list was empty without a word.
runnable=( ${(f)"$(print -rN -- "$building"/**/*(.ND) | perl -0ne '
  chomp; open(my $f, "<", $_) or next; binmode $f; read($f, my $h, 8) == 8 or next;
  my ($m, $n) = unpack("NN", $h);
  print "$_\n" if -x $_ || $m == 0xfeedface || $m == 0xfeedfacf || $m == 0xcefaedfe || $m == 0xcffaedfe
    || (($m == 0xcafebabe || $m == 0xcafebabf) && $n < 45);
')"} )
(( ${#runnable} )) || { echo "share-guard: nothing in $building can run, so it is no bundle" >&2; exit 1; }

clones="$(mktemp -d "${TMPDIR:-/tmp}/share-guard.XXXXXX")"
trap 'rm -rf "$clones"' EXIT
typeset -A built=()
for f in "${runnable[@]}"; do
  rel="${f#$building/}"
  built[$rel]="$(shasum -a 256 "$f" | cut -d' ' -f1)"
  mkdir -p "$clones/${rel:h}"
  cp -c "$f" "$clones/$rel"
done

if [[ -x "$served/hub" ]]; then
  "$served/hub" share "$served" "$building" || echo "share-guard: the served hub cannot share; this version is whole" >&2
fi

for rel hash in "${(@kv)built}"; do
  dest="$building/$rel"
  now=""
  [[ -f "$dest" ]] && now="$(shasum -a 256 "$dest" | cut -d' ' -f1)"
  if [[ "$now" != "$hash" ]]; then
    rm -f "$dest"
    mkdir -p "${dest:h}"
    cp -c "$clones/$rel" "$dest"
    echo "share-guard: restored $rel, which the served hub shared over" >&2
  fi
  [[ "$(shasum -a 256 "$dest" | cut -d' ' -f1)" == "$hash" ]] || { echo "share-guard: $rel is not the built bytes after restoring" >&2; exit 1; }
done
