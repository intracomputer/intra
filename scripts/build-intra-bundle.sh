#!/usr/bin/env zsh
# Builds the folder Intra.app ships at Contents/Resources/intra/ from this checkout:
#
#   hub                     the hub (hub/blood)
#   intra                   the intra command (hub/blood/command); the hub links ~/.intra/bin/intra to it
#   plugins/<id>/<id>-program  each plug-in's program, in Blood; computer use's is in an app of its own (plugin-app.sh)
#   contract/generated/     each set's catalogue.json, which the hub loads
#   plugins/<id>/           plugin.json and what it runs or serves
#   licences.html           whose code the app holds, with every licence (scripts/lib/licences.py, from NOTICE)
#   app-version             the app's own version, from VERSION
#   version                 "<sha> <commit time>": the newer bundle is served
#   digests.json            the engine's (hub, contract) and each plug-in's content digest
#   files.sha256.gz         each file's and link's digest, by which a delivery clones what is unchanged (hub/blood/deliver)
#
# The shell runs: hub --root ~/.intra --listen 127.0.0.1:0 --seed <intra>. The hub serves
# ~/.intra/plugins/current, a copy of this folder or a newer delivery (scripts/deliver-plugins.sh).
#
#   scripts/build-intra-bundle.sh <out-dir>
# part() below backgrounds every build part: without no_bg_nice zsh nices each one and
# prints "part:3: nice(5) failed: operation not permitted" per part.
{  # Read whole before it starts: zsh reads a script while it runs it, so one changed meanwhile skipped a line and lost a build.
setopt no_bg_nice
set -eu

out="${1-}"
if [[ -z "$out" ]]; then
  echo "usage: scripts/build-intra-bundle.sh <out-dir>" >&2
  exit 2
fi
if [[ -e "$out" && -n "$(ls -A "$out")" ]]; then
  echo "build-intra-bundle: $out is not empty" >&2
  exit 1
fi
repo="${0:A:h:h}"
mkdir -p "$out"
out="${out:A}"
cd "$repo"

started=$(date +%s)
step() { echo "build-intra-bundle: $1 ($(( $(date +%s) - started ))s)"; }
REAL_HOME=$(dscl . -read /Users/$USER NFSHomeDirectory 2>/dev/null | awk '{print $NF}')
[ -n "$REAL_HOME" ] && [ -d "$REAL_HOME" ] || REAL_HOME=$HOME
with_timeout=""
for cand in "$REAL_HOME/Development/intra/ops/bin/with-timeout" "$HOME/Development/intra/ops/bin/with-timeout"; do
  [ -x "$cand" ] && { with_timeout=$cand; break; }
done
run_bounded() {
  local label=$1 cap=$2; shift 2
  if [ -n "$with_timeout" ]; then
    "$with_timeout" --step "build-intra-bundle: $label" "$cap" "$@"
  else
    "$@"
  fi
}

# The parts below write disjoint folders of $out, so they build at once: part <label> <cmd...>
# starts one in the background and parts_done waits for every one, failing on the first that
# failed (a lane waits on this bundle; serially it was ~5 s per plug-in under load).
typeset -a part_pids=() part_labels=()
part() {
  local label=$1; shift
  # errexit holds inside the part (a command on the left of && would run with it off).
  ( set -e; "$@"; step "$label" ) &
  part_pids+=($!); part_labels+=("$label")
}
parts_done() {
  local i bad=0
  for i in {1..${#part_pids}}; do
    wait ${part_pids[$i]} || { echo "build-intra-bundle: part ${part_labels[$i]} failed (above)" >&2; bad=1; }
  done
  part_pids=(); part_labels=()
  (( ! bad )) || exit 1
}

# contract/generated is a gitignored build product: regenerate it (hash-fast) before
# the hub build and the catalogue copy below read it, so a clean clone bundles current.
node "$repo/scripts/gen-contract.mjs"

# The hub.
echo "build-intra-bundle: building hub and intra"
build_hub() { run_bounded "build hub" 900 scripts/blood.sh build hub "$out/hub" && run_bounded "build intra" 900 scripts/blood.sh build hub "$out/intra" command; }
part "hub and intra" build_hub

# The contract: only what the hub reads.
for set in contract/generated/*/; do
  [ -f "$set/catalogue.json" ] || continue  # manifest is types only
  mkdir -p "$out/$set"
  cp "$set/catalogue.json" "$out/$set"
done
step contract

# Every plug-in found in the folder, by reading each plugins/*/plugin.json, never a hand-kept list, so a new
# plug-in reaches the app with no edit here: its manifest, its contract.json and routes.json when it has them,
# every plain file its commands name, and its Blood program. A manifest with none of those (theme, kit) ships
# alone: the hub serves the theme set itself (hub/blood/state), and other plug-ins' tokens keep their theme
# permissions through it. The app update refuses an app that loses an id it carries.
build_plugin() {
  local src_dir="${1:h}" id="${1:h:t}" f
  mkdir -p "$out/plugins/$id"
  for f in plugin.json contract.json routes.json; do [[ ! -f "$src_dir/$f" ]] || cp "$src_dir/$f" "$out/plugins/$id/"; done
  node -e 'const m = JSON.parse(require("node:fs").readFileSync(process.argv[1], "utf8")); for (const p of Object.values(m.programs ?? {})) for (const w of p.command ?? []) console.log(w);' "$1" |
    while read -r f; do [[ ! -f "$src_dir/$f" ]] || cp "$src_dir/$f" "$out/plugins/$id/"; done
  if [[ -f "$src_dir/program/package.blood" || -f "$src_dir/blood/workspace.blood" ]]; then scripts/blood.sh build "$src_dir" "$out/plugins/$id/$id-program"; fi
  [[ ! -d "$src_dir/app" ]] || scripts/plugin-app.sh "$src_dir" "$out/plugins/$id/$id-program" "$out/plugins/$id" >/dev/null
}
for manifest_file in plugins/*/plugin.json; do
  part "plug-in ${manifest_file:h:t}" build_plugin "$manifest_file"
done
parts_done

# A manifest that names a program the bundle lacks is a feature gone from the app without a word.
python3 -I scripts/lib/bundle-programs.py "$out/plugins"

# Nothing goes out whose licence is not known.
python3 -I scripts/lib/licences.py "$repo" "$out" "${BLOOD_HOME:-$HOME/.blood}/toolchains/v$(<plugins/blood-sdk/VERSION)" "$out/licences.html"

# The app's own version, for the hub to tell and for build-app.sh to write into the app.
cp VERSION "$out/app-version"

# The hub admits (verifies, and clears the quarantine of) hub, intra and each plug-in's folder
# (hub/blood/trust). Anything runnable elsewhere stays quarantined, and macOS stops it with a dialog.
stray=("$out"/*(.Nx) "$out"/contract/**/*(.Nx) "$out"/plugins/*(.Nx))
stray=("${stray[@]:#$out/(hub|intra)}")
[[ -z "${stray[*]}" ]] || { print -u2 "build-intra-bundle: runnable files the hub never admits; put each in its plug-in's folder: ${stray[*]}"; exit 1; }

# Files are hashed on every core (268 MB, ~17 s on one under load), links by their target;
# the list stays in path order.
(cd "$out" && {
  find hub intra contract plugins licences.html app-version -type f -print0 | xargs -0 -n 8 -P "$(sysctl -n hw.ncpu)" shasum -a 256
  find hub intra contract plugins -type l -print0 | perl -0 -MDigest::SHA -ne 'chomp; print Digest::SHA::sha256_hex("link:" . readlink $_), "  $_\n"'
} | LC_ALL=C perl -e 'print sort { substr($a, 66) cmp substr($b, 66) } <STDIN>') > "$out/files.sha256"
digest() { grep -E "^[0-9a-f]{64}  ($1)(/|\$)" "$out/files.sha256" | shasum -a 256 | cut -c1-16; }
{
  printf '{"engine":"%s","plugins":{' "$(digest 'hub|contract')"
  first=1
  for dir in "$out"/plugins/*/; do
    id="$(basename "$dir")"
    (( first )) || printf ','
    first=0
    printf '"%s":"%s"' "$id" "$(digest "plugins/$id")"
  done
  printf '}}\n'
} > "$out/digests.json"
gzip -9 "$out/files.sha256"
echo "$(git rev-parse --short=12 HEAD) $(git log -1 --format=%ct HEAD)" > "$out/version"
step "version $(cat "$out/version")"

size() { du -sh "$1" | cut -f1; }
echo "bundle $out: $(size "$out")"
for part in hub intra contract; do
  printf '  %-36s %s\n' "$part" "$(size "$out/$part")"
done
for dir in "$out"/plugins/*/; do
  printf '  %-36s %s\n' "plugins/$(basename "$dir")" "$(size "$dir")"
done
exit; }
