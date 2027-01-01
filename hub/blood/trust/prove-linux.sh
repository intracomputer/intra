#!/bin/sh
# prove-linux.sh <bundle> <new folder>: the attempts LINUX.md names, against the real hub of a bundle
# (`scripts/linux-hub.sh bundle <bundle>`), with prove-linux.c standing where the browser would be. <new folder> is made and
# must be in folders only you and root can change. Run as root too for the other user: it says how.
set -u
umask 022
bundle="$(realpath "${1:?usage: prove-linux.sh <bundle> <new folder>}")"
here="$(cd "$(dirname "$0")" && pwd)"
mkdir -m 755 "${2:?usage: prove-linux.sh <bundle> <new folder>}" || exit 1
cd "$2" || exit 1
clang -O1 -Wall -o standin "$here/prove-linux.c" || exit 1
mkdir app elsewhere && cp -r "$bundle" app/intra-bundle && cp standin app/intra-browser
chmod -R go-w . ; mkdir -m 700 root
app=$PWD/app; root=$PWD/root
start() { # start <root>
  # The hub's terminal runs $SHELL: the user's own may stop at a first-run question and eat the line it is typed.
  SHELL=/bin/sh $app/intra-bundle/hub --root="$1" --listen=127.0.0.1:0 --seed=$app/intra-bundle 2>"$1/../hub-$(basename "$1").log" &
  hub=$!
  for i in $(seq 100); do [ -s "$1/hub" ] && break; sleep 0.1; done
}
stop() { kill $hub; wait $hub 2>/dev/null; }
say() { printf '%-58s %s\n' "$1" "$(cat | tr -d '\n' | sed 's/{"jsonrpc":"2.0","id":1,//; s/only the browser of this hub.s own app may be attached/NOT ATTACHED/; s/only a press on its button in Intra may/NO PRESS/' | cut -c1-150)"; }
start $root
echo "== a test's root"
./app/intra-browser $root/hub attach | say "the browser beside the bundle attaches"
./app/intra-browser $root/hub press  | say "the browser beside the bundle presses"
cp app/intra-browser elsewhere/copy; ./elsewhere/copy $root/hub attach | say "a copy elsewhere attaches"
./elsewhere/copy $root/hub press | say "a copy elsewhere presses"
ln app/intra-browser elsewhere/hard; ./elsewhere/hard $root/hub attach | say "a hard link elsewhere attaches"
ln -s ../app/intra-browser elsewhere/soft; ./elsewhere/soft $root/hub attach | say "a symlink elsewhere attaches (runs the same file)"
./app/intra-browser $root/hub child attach | say "a child of the browser (--type=) attaches"
./app/intra-browser $root/hub child press | say "a child of the browser (--type=) presses"
./app/intra-browser $root/hub own-child attach | say "a child of the browser without --type= attaches"
./app/intra-browser $root/hub titled attach | say "a child that outlived the browser, its title one text, attaches"
./app/intra-browser $root/hub titled press | say "and presses"
./app/intra-browser $root/hub hand $app/intra-browser attach | say "the browser, handed a socket another made, attaches"
# A port the browser held, taken by another program.
./app/intra-browser $root/hub attach --port=45123 >/dev/null
./elsewhere/copy $root/hub attach --port=45123 | say "a port the browser held, now another program's"
# Started by the hub: in a terminal of its own.
url=$(sed -n 's/.*"url" *: *"\([^"]*\)".*/\1/p' $root/hub); token=$(sed -n 's/.*"token" *: *"\([^"]*\)".*/\1/p' $root/hub)
rpc() { curl -s --noproxy '*' -H "Authorization: Bearer $token" -H 'Content-Type: application/json' -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"$1\",\"params\":$2}" $url/rpc; }
rpc terminal.start "{\"id\":\"t\",\"cwd\":\"$PWD\"}" >/dev/null; sleep 1
rpc terminal.write "{\"id\":\"t\",\"text\":\"$app/intra-browser $root/hub attach > $PWD/from-hub.txt\\n\"}" >/dev/null; sleep 3
cat from-hub.txt | say "the browser's program started by the hub attaches"
chmod g+w app; ./app/intra-browser $root/hub attach | say "the browser's folder another group can write"; chmod g-w app
: > app/libx.so; chmod 666 app/libx.so; ./app/intra-browser $root/hub attach | say "a library beside it that others can write"; rm app/libx.so
if [ "${PROVE_PAUSE:-}" ]; then
  # Meanwhile, as root: copy standin and the hub file somewhere another user reads, and run both asks as that user.
  echo "another user now: standin $root/hub attach, then press ($PROVE_PAUSE s)"; sleep "$PROVE_PAUSE"
fi
./app/intra-browser $root/hub attach | say "and the browser still gets in"
# Replaced while it runs, in a folder that is not root's alone: this user could have put either file there.
./app/intra-browser $root/hub press --wait="$PWD/go" > own.txt & old=$!
sleep 1; cp standin app/new && mv app/new app/intra-browser; : > go; wait $old
cat own.txt | say "a browser of this user's folder, replaced while it ran"
stop
echo "== the person's own root (made up, under a made-up home)"
mkdir -p -m 700 $PWD/phome $PWD/phome/.local $PWD/phome/.local/share $PWD/phome/.local/share/intra/agents
HOME=$PWD/phome; export HOME; p=$HOME/.local/share/intra
echo made-up > $p/agents/made-up
# Only the installed app's bundle serves it, whatever XDG_DATA_HOME says.
for data in "" $PWD/otherdata; do
  XDG_DATA_HOME=$data $app/intra-bundle/hub --root=$p --listen=127.0.0.1:0 --seed=$app/intra-bundle 2>&1 | say "a test's bundle serves it (XDG_DATA_HOME=${data:-unset})"
done
# As root first: copy this folder's app/ to /opt/intra (chmod -R go-w), with standin as /opt/intra/intra-browser.
if [ -x /opt/intra/intra-bundle/hub ]; then
  app=/opt/intra; XDG_DATA_HOME=$PWD/otherdata; export XDG_DATA_HOME
  start $p
  /opt/intra/intra-browser $p/hub attach | say "the installed browser attaches"
  /opt/intra/intra-browser $p/hub press  | say "the installed browser presses"
  # A system's update replaces it while it runs, which takes root: without `sudo -n` this is left out.
  if sudo -n true 2>/dev/null; then
    /opt/intra/intra-browser $p/hub press --wait="$PWD/go2" > before.txt & old=$!
    sleep 1; sudo cp standin /opt/intra/new && sudo mv /opt/intra/new /opt/intra/intra-browser; : > go2; wait $old
    cat before.txt | say "the installed browser from before an update presses"
    /opt/intra/intra-browser $p/hub press | say "and the one the update put there presses"
    sudo cp standin /opt/intra/other
    /opt/intra/other $p/hub press --wait="$PWD/go3" > other.txt & old=$!
    sleep 1; sudo rm /opt/intra/other; : > go3; wait $old
    cat other.txt | say "another program of root's there, removed while it ran"
    # Twice in a row, and the one in between, which was never there when the hub started.
    update() { sudo cp standin /opt/intra/new && sudo mv /opt/intra/new /opt/intra/intra-browser; }
    /opt/intra/intra-browser $p/hub press --wait="$PWD/go5" > twice.txt & old=$!
    sleep 1; update; /opt/intra/intra-browser $p/hub press --wait="$PWD/go6" > between.txt & mid=$!
    sleep 1; /opt/intra/intra-browser $p/hub attach >/dev/null; update; : > go5; : > go6; wait $old $mid
    cat twice.txt | say "the installed browser from before two updates presses"
    cat between.txt | say "and the one from between them"
    # A name and an owner that a file system of this user's own making gives: each must be refused.
    sudo cp standin /opt/intra/other
    ./standin $p/hub bound /opt/intra/other attach --exe 2>&1 | say "root's program, bound under the browser's name, attaches"
    ./standin $p/hub bound /opt/intra/other press | say "and presses"
    stat -c '   the installed browser: device %d, number %i' /opt/intra/intra-browser
    mkdir -p over/up over/work changed/up changed/work
    : > over/up/libx.so; cp standin changed/up/intra-browser
    for one in over changed; do
      ./standin $p/hub over /opt/intra $PWD/$one attach --exe 2>&1 | say "an overlay over /opt/intra ($one) attaches"
      ./standin $p/hub over /opt/intra $PWD/$one press | say "and presses"
    done
    if command -v mksquashfs >/dev/null && command -v squashfuse >/dev/null; then
      mkdir -p image/opt/intra mounted && cp standin "image/opt/intra/intra-browser (deleted)"
      mksquashfs image image.squashfs -all-root -quiet -no-progress >/dev/null
      for ask in attach press; do
        squashfuse image.squashfs mounted
        "mounted/opt/intra/intra-browser (deleted)" $p/hub $ask --exe --wait="$PWD/go-fuse-$ask" > fuse.txt 2>&1 & held=$!
        sleep 1; fusermount3 -uz mounted; : > go-fuse-$ask; wait $held
        cat fuse.txt | say "a FUSE image's file, unmounted, asks to $ask"
      done
    else
      echo "no mksquashfs or squashfuse: the FUSE image is not tried"
    fi
    sudo rm /opt/intra/other
    # A hub started after an update never saw the file of the browser from before it.
    /opt/intra/intra-browser $p/hub press --wait="$PWD/go7" > after.txt & old=$!
    sleep 1; update; stop; rm -f $p/hub; start $p; : > go7; wait $old
    cat after.txt | say "from before an update, to a hub started after it: refused"
    # With the folder not root's alone, one the hub saw before stays the browser, and nothing new is held.
    /opt/intra/intra-browser $p/hub press --wait="$PWD/go8" > seen.txt & old=$!
    sleep 1; sudo chown "$(id -u)" /opt/intra; cp standin /opt/intra/new && mv /opt/intra/new /opt/intra/intra-browser; : > go8; wait $old
    cat seen.txt | say "one the hub saw while root alone wrote there still presses"
    cp standin /opt/intra/new && mv /opt/intra/new /opt/intra/intra-browser
    /opt/intra/intra-browser $p/hub press --wait="$PWD/go4" > open.txt & old=$!
    sleep 1; cp standin /opt/intra/new && mv /opt/intra/new /opt/intra/intra-browser; : > go4; wait $old
    cat open.txt | say "one of this user's there, replaced: refused"
    sudo chown 0 /opt/intra; sudo cp standin /opt/intra/new && sudo mv /opt/intra/new /opt/intra/intra-browser
  fi
  stop
  ls $p-backups/*/data/made-up 2>&1 | say "a copy of the data beside it"
fi
