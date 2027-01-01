#!/usr/bin/env zsh
# linux-hub.sh: the hub and its programs on a Linux machine, with no window (docs/CLOUD.md).
#
#   scripts/linux-hub.sh bundle <out>       builds into <out>, which is empty, all that a machine or an image needs to run
#                                           it: the hub, the `intra` command, the contract and the plug-ins' programs
#   scripts/linux-hub.sh serve [<bundle> [<root>]]
#                                           starts the hub from <bundle> (built into a throwaway folder when none is
#                                           given) on <root> (a throwaway one when none is given), on a free port of
#                                           127.0.0.1, until Ctrl-C or SIGTERM. The address and the person's token are in
#                                           <root>/hub, which `INTRA_ROOT=<root> <bundle>/intra …` reads; neither is printed.
#
# The browser's and computer use's programs are the Mac's alone, so their plug-ins are left out.
set -eu
[[ $OSTYPE == linux* ]] || { print -u2 "linux-hub: this is for a Linux machine; on a Mac: ./dev serve"; exit 2; }
repo="${0:A:h:h}"
usage() { print -u2 "usage: scripts/linux-hub.sh bundle <out> | serve [<bundle> [<root>]]"; exit 2; }

bundle() {
  local out=$1 id dir
  [[ ! -e $out || -z "$(ls -A $out)" ]] || { print -u2 "linux-hub: $out is not empty"; exit 1; }
  mkdir -p $out
  out=${out:A}
  # The hub starts nothing that another user can write.
  umask 022
  cd $repo
  node scripts/gen-contract.mjs >&2
  scripts/blood.sh build hub $out/hub >&2
  scripts/blood.sh build hub $out/intra command >&2
  for set in contract/generated/*(/); do
    [[ ! -f $set/catalogue.json ]] || { mkdir -p $out/$set && cp $set/catalogue.json $out/$set }
  done
  # Every plug-in, as scripts/build-intra-bundle.sh takes them, but computer use, which is the Mac's.
  for id in plugins/*/plugin.json(:h:t); do
    [[ $id != computer ]] || continue
    dir=$out/plugins/$id
    mkdir -p $dir
    for one in plugins/$id/{plugin,contract,routes}.json(N); do cp $one $dir/; done
    [[ ! -f plugins/$id/program/package.blood && ! -f plugins/$id/blood/workspace.blood ]] || scripts/blood.sh build plugins/$id $dir/$id-program >&2
  done
  print -r -- "$(git rev-parse --short=12 HEAD) $(git log -1 --format=%ct HEAD)" > $out/version
  chmod -R go-w $out
}

serve() {
  local from=${1:-} root=${2:-} made=""
  if [[ -z $from || -z $root ]]; then
    made="$(mktemp -d ${TMPDIR:-/tmp}/intra.XXXXXX)"
    [[ -n $from ]] || { from=$made/bundle; bundle $from }
    [[ -n $root ]] || root=$made/root
  fi
  from=${from:A} root=${root:A}
  [[ -x $from/hub ]] || { print -u2 "linux-hub: no hub in $from"; exit 1; }
  # A hub that was killed leaves its address there: the new one's is another, as its token is.
  local before=""
  [[ ! -f $root/hub ]] || before="$(<$root/hub)"
  # A child, never `exec`: a hub that is process 1, as a container's first program is, would be taken by its programs for
  # the one that takes over orphans.
  $from/hub --root=$root --listen=127.0.0.1:0 --seed=$from &
  local hub=$!
  trap "kill -TERM $hub 2>/dev/null; wait $hub 2>/dev/null; [[ -z '$made' ]] || rm -rf -- ${(q)made}; exit 0" TERM INT HUP
  local tries=0
  until [[ -f $root/hub && "$(<$root/hub)" != "$before" ]] 2>/dev/null; do
    kill -0 $hub 2>/dev/null || { print -u2 "linux-hub: the hub ended"; exit 1; }
    (( ++tries < 600 )) || { kill -TERM $hub; print -u2 "linux-hub: the hub did not serve within 30 s"; exit 1; }
    sleep 0.05
  done
  print "linux-hub: serving. root $root, intra: INTRA_ROOT=$root $from/intra"
  local rc=0
  wait $hub || rc=$?
  [[ -z $made ]] || rm -rf -- $made
  exit $rc
}

case ${1:-} in
  bundle) (( $# == 2 )) || usage; bundle $2 ;;
  serve) (( $# <= 3 )) || usage; serve "${2:-}" "${3:-}" ;;
  *) usage ;;
esac
