#!/usr/bin/env zsh
# The proof that nothing is made twice (scripts/lib/blood-kept.py), on two made-up checkouts with two small programs
# each: what one made the other takes, what changed is made again and nothing else, and nothing broken is ever taken.
set -eu
setopt extended_glob
repo="${0:A:h:h}"
at="$(mktemp -d "${TMPDIR:-/tmp}/blood-kept.XXXXXX")"
trap 'rm -rf "$at"' EXIT
fail() { print -u2 "blood-kept-test: $1"; [[ -f $at/said ]] && cat "$at/said" >&2; exit 1; }
pass() { print "PASS $1"; }
cp -cR "${INTRA_BLOOD_PKG_CACHE:-$HOME/Library/Caches/intra-blood/pkgs}" "$at/pkgs"
export INTRA_BLOOD_PKG_CACHE="$at/pkgs" INTRA_CHECK_CACHE="$at/passes" INTRA_BLOOD_STORE_MB=100000
export INTRA_BLOOD_SPARE_GB=0  # two small programs wait for no other
unset DEV_CACHE

mkdir -p "$at/one/plugins" "$at/one/contract"
cp -cR "$repo/plugins/"blood-{sdk,git} "$at/one/plugins/"
rsync -a --exclude=node_modules --exclude=dev "$repo/scripts" "$at/one/"
for id in left right; do
  mkdir -p "$at/one/plugins/$id/program" "$at/one/plugins/$id/test"
  print -r 'Package {
    name: "program"
    entry: "program.main"
    deps: [Dep { name: "intra", source: .Path { path: "../sdk" }, allow_ffi: true, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler, .Env, .Stdio] }]
}' > "$at/one/plugins/$id/program/package.blood"
  print -r 'namespace program
fn word() -> str { "one" }
pub fn main() { provide { std.sys.Host } { std.sys.Stdio.eprintln(word()) } }' > "$at/one/plugins/$id/program/main.blood"
  print -r 'namespace program
test "the word is short" { assert word().len() < 5 }' > "$at/one/plugins/$id/program/main_tests.blood"
  print "// $id" >> "$at/one/plugins/$id/program/main.blood"  # two of the same content would be one
done
cp -cR "$at/one" "$at/two"

# blood <checkout> <command...>: `ran` is how many Blood commands it needed.
blood() {
  local in="$1" rc=0; shift
  export INTRA_BLOOD_MEMORY="$at/memory-$in"
  rm -rf "$INTRA_BLOOD_MEMORY"
  "$at/$in/scripts/blood.sh" "$1" "$at/$in/plugins/$2" "${@:3}" > "$at/said" 2>&1 || rc=$?
  ran=( "$INTRA_BLOOD_MEMORY"/last-*(N) ); ran=${#ran}
  return $rc
}
says() { [[ "$("$at/$1/plugins/$2/$2-program" 2>&1)" == "$3" ]]; }
change() { sed -i '' "s/$3/$4/" "$at/$1/plugins/$2/program/main.blood"; }

# Two at once: the second waits for the first and takes what it made.
INTRA_BLOOD_MEMORY="$at/memory-first" "$at/one/scripts/blood.sh" build "$at/one/plugins/left" > "$at/first" 2>&1 & first=$!
until [[ -n "$at"/built/.turn-*(#qN) ]]; do kill -0 $first 2>/dev/null || { cat "$at/first" >&2; fail "the first build ended early"; }; sleep 0.05; done
blood two build left || fail "the second of two at once failed"
wait $first || { cat "$at/first" >&2; fail "the first of two at once failed"; }
(( ran == 0 )) && [[ "$(<"$at/said")" == *"takes what it makes"* ]] || fail "both of two at once built"
says one left one && says two left one && codesign --verify --strict "$at/two/plugins/left/left-program" || fail "a program is not whole"
pass "two that want the same at once: one makes it, the other takes it"

blood one build right || fail "the build failed"
(( ran )) || fail "the second program was not made"
blood two build right || fail "the build failed"
(( ! ran )) || fail "another checkout made it again"
pass "what one checkout made, another takes"

change two left one two
blood two build left && (( ran )) && says two left two || fail "a changed program was not made again"
blood two build right && (( ! ran )) || fail "the program beside it was made again"
change two left two one
blood two build left && (( ! ran )) && says two left one || fail "changed back, it was made again"
print -r '# more' >> "$at/two/plugins/left/program/main_tests.blood"
blood two build left && (( ! ran )) || fail "a changed test made the program again"
cp "$at/one/plugins/left/program/main_tests.blood" "$at/two/plugins/left/program/"
pass "a changed line makes its own program again, a changed test none"

for id in left right; do
  blood one test $id && (( ran )) || fail "the tests did not run"
  blood two test $id && (( ! ran )) && [[ "$(<"$at/said")" == *"passed=1"*"(kept)"* ]] || fail "green tests ran again in another checkout"
done
print read > "$at/two/plugins/left/test/recording"
blood two test left && (( ran )) || fail "tests did not run again when what they read outside changed"
change two left '"one"' '"three"'
for i in 1 2; do ! blood two test left && (( ran )) || fail "a red test was kept"; done
change two left '"three"' '"one"'
blood one check left && (( ran )) && blood two check left && (( ! ran )) || fail "a green check was not kept"
pass "green is green in every checkout, red is never kept"

# What a test reads outside: named, it is in the key; not named, the test never gets it, so it cannot pass on it either.
rm "$at/two/plugins/left/test/recording"
mkdir "$at/theirs"
print red > "$at/theirs/colour"
for in in one two; do
  sed -i '' 's|^    entry:|    // tests read: $KEPT_THEIRS/theirs $KEPT_WORD\n&|' "$at/$in/plugins/left/program/package.blood"
  print -r 'test "their colour is a word" { provide { std.sys.Host } { assert std.sys.Fs.read_text("${std.sys.Env.var("KEPT_THEIRS") ?? ""}/theirs/colour")?.trim() == (std.sys.Env.var("KEPT_WORD") ?? "red") } }' >> "$at/$in/plugins/left/program/main_tests.blood"
done
export KEPT_THEIRS="$at"
blood one test left && (( ran )) || fail "a test did not get the folder it named"
blood two test left && (( ! ran )) || fail "with the folder as it was the test ran again"
print blue > "$at/theirs/colour"
! blood two test left && (( ran )) || fail "a changed file outside did not run the test again"
KEPT_WORD=blue blood two test left && (( ran )) || fail "a named variable did not reach the test"
! blood two test left && (( ran )) || fail "a pass with one value of a variable was kept for another"
print red > "$at/theirs/colour"
pass "a test runs again when a folder or a variable it named changes"

print -r "test \"nobody named this\" { provide { std.sys.Host } { assert (std.sys.Fs.exists(\"$repo/AGENTS.md\") ?? false) || (std.sys.Env.var(\"KEPT_OTHER\") is .Some(_)) } }" >> "$at/two/plugins/left/program/main_tests.blood"
! KEPT_OTHER=1 blood two test left && (( ran )) && [[ "$(<"$at/said")" == *"nobody named this"* && "$(<"$at/said")" != *"does not compile"* && "$(<"$at/said")" == *"passed=2 failed=1"* ]] || fail "a test saw a file or a variable nobody named"
sed -i '' "s|// tests read: |&$repo/AGENTS.md |" "$at/two/plugins/left/program/package.blood"
blood two test left && (( ran )) || fail "a named file stayed shut"
pass "what nobody named, a test does not see"

# The keychain here is made up and in this folder. The item is `security`'s own, so where it may read, it reads and asks nobody.
ring="$at/theirs/ring.keychain-db"
keys() { env HOME="$at/theirs" /usr/bin/security "$@" > /dev/null 2>&1 }
mkdir -p "$at/theirs/Library/"{Keychains,Preferences}
keys create-keychain -p x "$ring" && keys unlock-keychain -p x "$ring" && keys add-generic-password -s "Madeup Safe Storage" -a Madeup -w x "$ring" || fail "no made-up keychain"
keys find-generic-password -s "Madeup Safe Storage" -w "$ring" || fail "the made-up key can't be read outside a test either"
print -r "test \"a key\" { provide { std.sys.Host } { assert std.sys.run_bytes(std.sys.Command { program: \"/usr/bin/security\", args: [\"find-generic-password\", \"-s\", \"Madeup Safe Storage\", \"-w\", \"$ring\"], cwd: \"/\", stdout: .Null, stderr: .Null, timeout_ns: 60_000_000_000 }, 1000)?.status is .Code { code: 0 } } }" >> "$at/two/plugins/left/program/main_tests.blood"
! blood two test left && [[ "$(<"$at/said")" == *"a key"* && "$(<"$at/said")" != *"does not compile"* && "$(<"$at/said")" == *"failed=1"* ]] || fail "a test read a key"
sed -i '' '/^test "a key"/d' "$at/two/plugins/left/program/main_tests.blood"
pass "no Blood test reaches a keychain, so none makes macOS ask"

print '// More.' >> "$at/two/plugins/blood-sdk/intra.blood"
for id in left right; do blood two build $id && (( ran )) || fail "a changed SDK left $id as it was"; done
pass "a changed SDK makes every program again"

entries() { print -rl -- "$at"/built/[0-9a-f]##(N/); }
for entry in $(entries); do print x >> "$entry/program"; done
blood one build left && (( ran )) && says one left one || fail "a broken program was taken"
blood one build left && (( ! ran )) || fail "what was made in its place was not kept"
for entry in $(entries); do rm -f "$entry/sum"; done
blood one build left && (( ran )) && says one left one || fail "a half-written program was taken"
pass "a broken or half-written program is never taken"

change one left '"one"' '"four"'
INTRA_BLOOD_BUILT_MB=0.001 blood one build left || fail "the build failed"
[[ $(entries | wc -l) -eq 1 && -z "$at"/built/.(old|new)-*(#qN) ]] || fail "past the limit the older ones stayed"
blood two build left; blood one build left && (( ! ran )) || fail "the newest went"
pass "past the limit the ones unused for longest go"
