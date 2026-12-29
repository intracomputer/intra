#!/bin/zsh
# search-guard-test.sh: what the search guard (scripts/quiet-bin/search-guard) refuses, and what it lets through. Nothing is walked:
# each folder it names is not there. Under a second.
set -u
bin=${0:A:h}/quiet-bin no=/Volumes/IntraWork/not-there-$$ fails=0
guard() {  # guard <refused|let> <tool> <words...>
  local want=$1 got=let; shift
  [[ $("$bin/$1" "${@:2}" 2>&1 </dev/null) == *"refusing to search"* ]] && got=refused
  [[ $got == $want ]] || { print "FAIL $got, not $want: $*"; fails=1 }
}
# What is looked for is no path, whatever is in it.
guard let grep -q ' on /Volumes/IntraWork '
guard let grep -cE '^[0-9a-f]{64}  (hub|contract)(/|$)'
guard refused grep -rn word $no
guard refused grep -rn /a/word $no
guard refused grep -r -A 3 word $no
guard refused grep -rne word $no
guard refused grep -rn -e word $no
guard refused grep -rn --regexp=word $no
guard refused grep -r --file=/dev/null $no
guard refused rg word $no
guard refused rg --files $no
guard refused rg word ~
guard refused rg word /
guard refused find $no -name word
(( fails )) || print "search-guard-test: all pass"
exit $fails
