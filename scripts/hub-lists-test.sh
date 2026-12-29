#!/usr/bin/env zsh
# hub-lists.py at a push: refuses a commit that breaks a list and says the mend, whatever lies in the checkout, and does not
# hold a lane up for what main had wrong before. On a small repository of its own, of the files the lists read.
set -eu
here="${0:A:h}" at="$(mktemp -d -t hub-lists-test)"
trap 'rm -rf "$at"' EXIT
( cd "$here/.." && git ls-files -z -- hub/lists hub/go.mod hub/go.sum contract ':(glob)plugins/**/*.json' plugins/code/program/main.blood ':(glob)ui/**/*.blood' | tar -c --null -T - ) | tar -x -C "$at"
cd "$at"
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
git init -q; git add -A; git commit -qm one; git update-ref refs/remotes/intra/main HEAD
rc=0
push() { print "refs/heads/x $(git rev-parse ${2:-HEAD}) refs/heads/${1:-x} 0" | "$here/hub-lists.py" push intra 2>&1; }
goes() { local said; if said="$(push "${@:2}")"; then print "ok   $1"; else print "FAIL $1:\n$said"; rc=1; fi; }
stops() { local said; if said="$(push "${@:2}")"; then print "FAIL $1: it goes through"; rc=1; elif [[ $said == *TestScreenRoutesAreInTheContract:*Mend:* ]]; then print "ok   $1"; else print "FAIL $1: it names no test and mend:\n$said"; rc=1; fi; }
asks() { print "fn x() { kit.route(\"$1\", 1) }" > "ui/screens/$2.blood"; }
goes "a push that breaks nothing"
asks nobody.has a
goes "what is not committed is not pushed"
git add -A; git commit -qm bad
stops "a screen asks a route nobody has"
goes "unfinished work" wip/x
git rm -q --cached ui/screens/a.blood; rm ui/screens/a.blood; asks nobody.has b
stops "a commit that is not what lies in the checkout"
git reset -q --hard; git clean -qf; git update-ref refs/remotes/intra/main HEAD
print "// a" >> ui/kit/checkbox.blood; git add -A; git commit -qm mine
goes "main had it wrong before"
asks nobody.knows c; git add -A; git commit -qm worse
stops "main had one wrong before, and this has another"
exit $rc
