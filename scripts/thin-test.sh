#!/bin/zsh
# thin-test.sh: proves scripts/lib/thin.py on made-up folders. Of what a drive, a build or a test app left, all goes but pictures, films,
# logs and notes; what a person put beside it stays, as does what is young, in use, or holds a repository that is not the drive's own.
set -u
repo=${0:A:h:h}
T=$(mktemp -d "${TMPDIR:-/tmp}/thin-test.XXXXXX"); T=${T:A}
fails=0
trap 'kill $lived $linked 2>/dev/null; chmod -R u+rw "$T"; rm -rf "${T:?}"' EXIT
ok() { print "PASS $1"; }
bad() { print "FAIL $1"; fails=$(( fails + 1 )); }
stays() { for one; do [[ -e $T/$one ]] && ok "$one stays" || bad "$one went"; done; }
goes() { for one; do [[ -e $T/$one ]] && bad "$one stayed" || ok "$one goes"; done; }
says() { [[ $2 == *"$3"* ]] && ok "$1" || bad "$1: did not say \"$3\""; }
put() { for one; do mkdir -p "$T/$one:h"; print x > "$T/$one"; done; }
thin() { python3 -I "$repo/scripts/lib/thin.py" "$@" "$T/keep" "$T/scratch" 2>&1; }

gone=(keep/walk/run/home/profile keep/walk/run/home/made-up/.git/config scratch/lane/walk/shards/1/state.json scratch/lane/ws/.blood/store-main/one
  scratch/lane/try/Intra.app/Contents/one.png)
kept=(keep/walk/pages.log keep/walk/run/shots/1.png scratch/lane/walk/shards/1/film.mp4 keep/by-hand/flow.json scratch/lane/mine/plan.json scratch/lane/ws/main.blood)
git init -q $T/keep/walk/run/home/made-up
put keep/walk/flows.zsh $gone[1] $gone[3,-1] $kept scratch/lane/lived/shards/state.json
( cd $T/scratch/lane/lived && exec sleep 600 ) & lived=$!
# An app that runs, started by a link to its folder and from elsewhere: neither its command line nor its own folder names it.
put scratch/lane/runs/Intra.app/Contents/Resources/one
print '#include <unistd.h>\nint main(void) { return sleep(600); }' | clang -x c - -o $T/scratch/lane/runs/Intra.app/Contents/program
mkdir $T/link; ln -s $T/scratch/lane/runs/Intra.app $T/link/Intra.app; ( cd / && exec $T/link/Intra.app/Contents/program ) & linked=$!

# A drive's folder with each kind of repository in it.
mkdir -p $T/out
real() { put keep/$1/shards/state.json; git init -q $T/keep/$1/shards/clone; [[ -z ${2:-} ]] || git -C $T/keep/$1/shards/clone remote add origin $2; }
real ssh git@example.test:one/two; real https https://example.test/one/two; real file file://$T/out; real path $T/out; real up ../../../../out; real unread
real none; real sibling ../origin; real self file://$T/keep/self/shards/origin
chmod 000 $T/keep/unread/shards/clone/.git/config
git init -q $T/out/main; git -C $T/out/main -c user.name=a -c user.email=a@example.test -c commit.gpgsign=false commit -q --allow-empty -m x
put keep/tree/shards/state.json; git -C $T/out/main worktree add -q $T/keep/tree/shards/clone

touch $T/stamp; before=$(find $T | sort)
thin > /dev/null; [[ $(find $T | sort) == $before ]] && ok "what is a minute old stays" || bad "something young went"
export INTRA_THIN_SECS=0
thin --dry-run > /dev/null; [[ $(find $T | sort) == $before ]] && ok "a dry run takes nothing" || bad "a dry run took something"
thin --unless-since 24 $T/stamp > /dev/null; [[ $(find $T | sort) == $before ]] && ok "not twice a day" || bad "twice a day"
touch -t $(date -v-2H +%Y%m%d%H%M) $T/stamp; out=$(thin --unless-since 1 $T/stamp)
goes $gone keep/{none,sibling,self}/shards/state.json
stays $kept scratch/lane/lived/shards/state.json scratch/lane/runs/Intra.app/Contents/{program,Resources/one} keep/{ssh,https,file,path,up,unread,tree}/shards/{state.json,clone/.git}
for one in ssh https file path up unread tree; do says "it names the repository in $one" "$out" "keeping $T/keep/$one ("; done
says "it says how much it took" "$out" "GB beside pictures, films, logs and notes"
[[ -n $(find $T/stamp -mmin -1) ]] && ok "its time is written down" || bad "its time is not written down"

(( fails == 0 )) || { print "thin-test: $fails failure(s)"; exit 1; }
print "thin-test: all pass"
