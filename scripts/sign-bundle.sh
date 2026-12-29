#!/usr/bin/env zsh
# Signs every Mach-O in an intra bundle with the Developer ID (sign-app.sh's identity), then checks
# each passes `codesign --verify --strict` as signed by that team.
# The hub starts nothing from a bundle whose programs its own signer did not sign (hub/blood/trust),
# so an unsigned delivery is refused.
#
#   scripts/sign-bundle.sh <bundle>          sign, then check
#   scripts/sign-bundle.sh --check <bundle>  check only
[ -z "${INTRA_BG-}" ] && exec "${0:A:h}/bg.sh" "$0" "$@"
set -eu

check_only=0
if [[ "${1-}" == --check ]]; then
  check_only=1
  shift
fi
bundle="${1:?usage: scripts/sign-bundle.sh [--check] <bundle>}"
[[ -d "$bundle" ]] || { echo "sign-bundle: no bundle at $bundle" >&2; exit 1; }
bundle="${bundle:A}"

# The identity is passed by its hash: its name has an accent that does not survive every shell locale.
line="$(security find-identity -v -p codesigning | awk '/Developer ID Application/ {print; exit}')"
id="$(awk '{print $2}' <<< "$line")"
team="$(sed -nE 's/.*\(([A-Z0-9]{10})\)".*/\1/p' <<< "$line")"
[[ -n "$id" && -n "$team" ]] || { echo "sign-bundle: no Developer ID Application identity in the keychain" >&2; exit 1; }

# Mach-O files by their magic number (`file` takes minutes over node_modules), deepest first.
machos=( ${(f)"$(find "$bundle" -type f -print0 | perl -0ne '
  chomp; open(my $f, "<", $_) or next; binmode $f; read($f, my $h, 8) == 8 or next;
  my ($m, $n) = unpack("NN", $h);
  print "$_\n" if $m == 0xfeedface || $m == 0xfeedfacf || $m == 0xcefaedfe || $m == 0xcffaedfe
    || (($m == 0xcafebabe || $m == 0xcafebabf) && $n < 45);
' | awk '{print gsub("/","/") "\t" $0}' | sort -rn | cut -f2-)"} )
(( ${#machos} )) || { echo "sign-bundle: no Mach-O in $bundle" >&2; exit 1; }

if (( ! check_only )); then
  for f in "${machos[@]}"; do
    codesign --force --timestamp=none --options runtime --preserve-metadata=entitlements --sign "$id" "$f"
  done 2> >(grep -v ': replacing existing signature$' >&2)
fi

codesign --verify --strict -R="anchor apple generic and certificate leaf[subject.OU] = \"$team\"" "${machos[@]}"
# An entitlement opens something in a program: the app of computer use alone has one, to send another app a script.
for f in "${machos[@]}"; do
  has="$(codesign -d --entitlements - --xml "$f" 2>/dev/null | plutil -convert json -o - - 2>/dev/null || true)"
  [[ $f != */plugins/computer/*.app/* ]] || { [[ $has == '{"com.apple.security.automation.apple-events":true}' ]] || { echo "sign-bundle: $f has not its one entitlement: $has" >&2; exit 1; }; continue; }
  [[ -z $has || $has == '{}' ]] || { echo "sign-bundle: $f has an entitlement: $has" >&2; exit 1; }
done
echo "sign-bundle: ${#machos[@]} Mach-O files in $bundle verify as signed by $team"
