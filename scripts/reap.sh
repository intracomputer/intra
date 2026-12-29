#!/usr/bin/env zsh
# reap.sh [<branch>]: removes merged worktrees, branch apps and old entries of the shared caches, the heavy
# leftovers nothing used to remove (~170 GB piled up in a day and filled the disk to 13 GB free, 2026-12-12).
# Called by ./dev in the background or on its disk-budget path. No watcher, no locks: a concurrent reap is safe
# because renaming to a trash name is the claim: whoever wins the rename removes it, the loser sees it gone.
#
#   scripts/reap.sh            merged idle worktrees, branch apps whose branch is merged or gone, then the caches below
#   scripts/reap.sh <branch>   only that branch's worktree (strict: only when nothing at all runs in it) and branch apps
#   scripts/reap.sh --worktrees  merged, clean worktrees idle an hour, and their branch apps, no cache
#   scripts/reap.sh --sizes    prints every cache's size and removes nothing
#   scripts/reap.sh --dry-run  print every removal the full reap would make, with sizes, and remove nothing. The
#                              list is the reviewable record before anyone deletes (2026-12-17).
#
# A worktree nobody touched for three days goes too when it is unmerged or changed (199 of them held 75 GB, 2026-12-26): what it holds
# is first saved as refs/attic/<its folder's name>, a commit with every change and untracked file. Back: git worktree add <folder> refs/attic/<name>.
#
# Never removed: a worktree with such work before those three days, and anything a live
# process is using (a cwd or a command line under it), and nothing of a checkout that is git-locked. A folder others run a
# program from is asked about once more, of macOS and as it is moved (scripts/claim.py). Session infrastructure
# sitting in a worktree (the host shell, the Pen/intra MCP servers, the agent harness) is not use. ~/.intra and the installed app are refused by name.
# Removal renames to a hidden .reap-trash-* name in the same parent first (a rename cannot cross disks), then
# scripts/trash-drain.py deletes it in the background, so nobody sees a half-deleted folder. What a reap has renamed
# and not yet handed over is listed in <work root>/.reap-pending.<pid>; a reap that died has its list finished by the next.
#
# Budgets on the work root (/Volumes/IntraWork):
#   intra-bundles-v2: newest 4. intra-apps-v2: newest 10, plus anything staging or the installed app points at; an
#     older stable app joins the pool of checked app folders (.stable-pool), which keeps 10 of its own.
#   In all three nothing under 30 minutes old and nothing a live process runs from; stale .tmp-* publish dirs (>30m) go.
#   runs: run folders older than a day, or than three hours while under INTRA_DISK_WARN_GB (40) is free, except runs/keep and a
#     run whose owner is still alive.
#   runs/keep and the agents' scratch folders, once a day (once an hour while little is free): what drives, builds and test apps
#     left beside their pictures, films, logs and notes goes when it is a day old (scripts/lib/thin.py).
#     Pictures and logs in runs/keep go after three days; notes (.md) and the stories' kept frames stay.
#   what a killed test left in the system's temp folder, and Go's build cache, a day old: once a day (reap_temp).
#   a killed browser's clone of its app, in the system's temp folder, once nothing runs its program (reap_clones).
#   published browsers (browser-builds.sh): the snapshot `current` points at, the newest three, and any the installed or staged app came
#     from (Contents/Resources/chromium-snapshot in each) stay.
# Branch apps are the siblings scripts/branch-app-dir.sh builds beside a checkout: branch-app-<worktree>.
#
# Test overrides: INTRA_WORK_ROOT, INTRA_BRANCH_APP_PARENT, INTRA_WORKTREE_PARENT, CHROMIUM_BUILDS, INTRA_STAGING_DIR,
# INSTALLED_APP, INTRA_CLONES, INTRA_RUN_ROOT, INTRA_SCRATCH_ROOT, INTRA_TEMP_ROOT, INTRA_GO_CACHE, INTRA_WORKTREE_LEFT_SECS, INTRA_DISK_FREE_GB, INTRA_CHECK_CACHE, INTRA_TRASH_ROOT (trash-drain.py), DEV_REAP_REPO (the git repo whose
# branches/worktrees decide; default this script's repo), DEV_REAP_MAIN, REAP_DU_SECS (size measurement deadline).
set -u
setopt no_bg_nice
script_dir=${0:A:h}
repo=${DEV_REAP_REPO:-${script_dir:h}}
repo="${repo:A}"
# Branches fork from intra/main and land there; a stale main ref would mark merged
# branches unmerged and keep their worktrees forever (2026-12-17). Either spelling can
# be the stale one (local main sat ahead of intra/main at ce3f89ab while main was
# 04d65c0c, 2026-12-17), so take whichever contains the other; diverged refs keep the
# previous intra/main preference.
main_ref=${DEV_REAP_MAIN:-}
if [[ -z $main_ref ]]; then
  main_ref=main
  if git -C "$repo" rev-parse -q --verify intra/main^{commit} >/dev/null 2>&1 \
     && git -C "$repo" rev-parse -q --verify main^{commit} >/dev/null 2>&1; then
    if git -C "$repo" merge-base --is-ancestor intra/main main 2>/dev/null; then
      main_ref=main
    else
      main_ref=intra/main
    fi
  elif git -C "$repo" rev-parse -q --verify intra/main^{commit} >/dev/null 2>&1; then
    main_ref=intra/main
  fi
fi

branch_app_parent=${INTRA_BRANCH_APP_PARENT:-$HOME/.t3/worktrees/engine}
work_root=${INTRA_WORK_ROOT:-/Volumes/IntraWork}
builds_root=$(INTRA_WORK_ROOT=$work_root "$script_dir/browser-builds.sh")
runs_root=${INTRA_RUN_ROOT:-$work_root/runs}
clones=${INTRA_CLONES:-$(getconf DARWIN_USER_TEMP_DIR 2>/dev/null)../X/org.chromium.Chromium.code_sign_clone}
scratch_root=${INTRA_SCRATCH_ROOT:-/private/tmp/claude-$UID}
temp_root=${INTRA_TEMP_ROOT:-$(getconf DARWIN_USER_TEMP_DIR 2>/dev/null)}
go_cache=${INTRA_GO_CACHE:-$HOME/Library/Caches/go-build}
free_gb=${INTRA_DISK_FREE_GB:-$(df -g "$work_root" 2>/dev/null | awk 'NR==2{print $4}')}
low=$(( ${free_gb:-0} < ${INTRA_DISK_WARN_GB:-40} ))
staging_dir=${INTRA_STAGING_DIR:-$HOME/.intra-staging}
installed_app=${INSTALLED_APP:-/Applications/Intra.app}
apps_cache=$work_root/intra-apps-v2
bundles_cache=$work_root/intra-bundles-v2

dry_run=0
dry_list=""
# A branch's name as a folder spells it (branch-app-<name>).
sanitized() { print -r -- "${1//\//-}"; }

removed=0
# Deletions run last in line (scripts/trash-drain.py: nice 19, throttled disk): an rm of
# trashed worktrees at normal priority drove fseventsd to 58% and the load to 149
# (2026-12-13). Never as a background task: on a busy Mac those get no turn at all. ./dev never stops an rm, so a deletion outlives the run that began it.
# One deleter per reap, never a second on a path already being deleted: every land re-ran
# "finish an interrupted deletion" on trash whose rm was still running, and 28 throttled rms
# piled up for 30 min (2026-12-15): starved, near-zero CPU, but each one counted in the load average. Trash is collected while the reap
# runs and handed to a single rm when it exits. The hand-off list is also durable (below):
# a reap killed outright — SIGKILL from a step timeout, or the doors' `alarm 120` SIGALRM
# before the traps under zshexit — used to orphan every folder it had renamed (680
# .reap-trash-* folders and nothing freed, 2026-12-21); the next reap now finds the dead
# owner's list and finishes those deletions first, detached, before its own work.
typeset -ga pending_trash
pending_list="$work_root/.reap-pending.$$"
bg_rm() {
  local p
  pending_trash+=("$@")
  (( dry_run )) && return 0
  for p in "$@"; do print -r -- "$p" >> "$pending_list" 2>/dev/null || true; done
}
# The one deleter: paths still present and not already being deleted, one rm at a time in
# chunks, each chunk in its own session (below). Called by zshexit for this reap's trash
# and by collect_trash for a dead reap's leftovers.
delete_detached() {
  local p todo=()
  for p in "$@"; do
    [[ -e $p ]] || continue
    pgrep -qf -- "rm -rf .*${p}" && continue
    todo+=("$p")
  done
  # The machine's one deleter (scripts/trash-drain.py): queued, deleted one at a time, last
  # in line, by whichever drain runs, in its own session so a reap's timeout cannot
  # kill a deletion in progress. Chunks of 400 keep each call under ARG_MAX.
  local i
  for (( i = 1; i <= ${#todo}; i += 400 )); do
    python3 -I "$script_dir/trash-drain.py" "${(@)todo[i,i+399]}" >/dev/null 2>&1
  done
}
zshexit() {
  delete_detached "${pending_trash[@]}"
  rm -f "$pending_list" 2>/dev/null || true
  # Dry-run sizes: parallel du over the would-remove list (bounded like print_cache_sizes'
  # caller pattern: eight at a time, killed by the alarm in the caller if the tree stalls).
  if (( dry_run )) && [[ -n $dry_list && -s $dry_list ]]; then
    print "reap: dry-run sizes (du; APFS clones share blocks, so unique bytes are less):"
    perl -e 'alarm 300; exec @ARGV' xargs -P 8 du -sk -- < "$dry_list" 2>/dev/null \
      | sort -rn | awk '{s+=$1; printf "reap:   %8.2f GiB  %s\n", $1/1048576, substr($0, index($0,$2))} END {printf "reap:   %8.2f GiB  TOTAL (logical)\n", s/1048576}'
    rm -f "$dry_list"
  fi
}
# Death by signal must still hand pending deletions to the detached deleter: the doors wrap
# reap in `perl -e 'alarm 120'` (SIGALRM) and step timeouts send SIGTERM to the group.
# Untrapped, both kill zsh before zshexit runs; trapped, the exit below runs zshexit and
# the deletions — and the pending list's removal — still happen. SIGKILL cannot be
# trapped; the durable list plus collect_trash resume covers it.
trap 'exit 143' TERM INT
trap 'exit 142' ALRM
# claim <folder> [<to>]: moves it, or without <to> asks alone, as scripts/claim.py says. Runs hold no programs, and there are
# thousands of them.
claim() {
  local used rc=0
  if [[ $1 == ${runs_root:A}/* ]]; then (( $# == 1 )) || mv -- "$1" "$2" 2>/dev/null || rc=4; return $rc; fi
  used=$(python3 -I "$script_dir/claim.py" "$@" 2>&1) || rc=$?
  (( rc == 0 || rc == 4 )) || print "reap: keeping $1 (in use: ${used:-could not ask})"
  return $rc
}
trash_dir() {
  local dir="${1:A}" trash
  [[ -e $dir ]] || return 0
  if (( dry_run )); then
    claim "$dir" || return 0
    print "reap: would remove $dir"
    print -r -- "$dir" >> "$dry_list"
    removed=$(( removed + 1 ))
    return 0
  fi
  case $dir in
    $HOME/.intra|${HOME}/.intra/*|/Applications/Intra.app|/Applications/Intra.app/*)
      print -u2 "reap: refusing to touch $dir"; return 0 ;;
  esac
  trash="${dir:h}/.reap-trash-${dir:t}-$$-$RANDOM"
  claim "$dir" "$trash"
  case $? in
    0) print "reap: removed $dir (renamed to ${trash:t}, deleting in the background)"
      bg_rm "$trash"
      removed=$(( removed + 1 )) ;;
    4) print -u2 "reap: $dir vanished under the rename (another reap took it); skipping" ;;
  esac
  return 0
}

# Leftover trash from a reap that died mid-delete (its rm now survives detached, but a rm
# killed anyway must still be collected): every reap and
# every --worktrees sweep finishes deletions older than a minute wherever we rename first.
# The pgrep guard in delete_detached keeps a second rm off a path already being deleted.
# Collected deletions run detached NOW, not through this reap's pending queue: a reap that
# dies hard again must not orphan them a second time. The pending list of a reap killed
# outright (its owner pid gone) is resumed the same way; a live owner's list is left to
# its own zshexit.
collect_trash() {
  local t f owner p
  local -A seen=()
  local -a resume=()
  if [[ -d $work_root ]]; then
    for f in "$work_root"/.reap-pending.*(N); do
      owner=${f:t}; owner=${owner#.reap-pending.}
      if [[ $owner != <-> ]]; then (( dry_run )) || rm -f "$f" 2>/dev/null || true; continue; fi
      kill -0 "$owner" 2>/dev/null && continue
      while IFS= read -r p; do
        [[ -n $p && -e $p && -z ${seen[$p]:-} ]] && { seen[$p]=1; resume+=("$p"); }
      done < "$f"
      (( dry_run )) || rm -f "$f" 2>/dev/null || true
    done
  fi
  for t in "$branch_app_parent"/.reap-trash-*(N/mh+1) "$wt_parent"/.reap-trash-*(N/mh+1) \
           "$runs_root"/.reap-trash-*(N/mh+1) "$apps_cache"/.reap-trash-*(N/mh+1) \
           "$bundles_cache"/.reap-trash-*(N/mh+1) \
           "$builds_root"/.reap-trash-*(N/mh+1) "$clones"/.reap-trash-*(N/mh+1); do
    [[ -n ${seen[$t]:-} ]] && continue
    seen[$t]=1
    resume+=("$t")
  done
  for t in "${resume[@]}"; do
    if (( dry_run )); then
      print "reap: would finish an interrupted deletion: $t"
      print -r -- "$t" >> "$dry_list"
    else
      print "reap: finishing an interrupted deletion: $t"
      removed=$(( removed + 1 ))
    fi
  done
  if (( ! dry_run && ${#resume} )); then delete_detached "${resume[@]}"; fi
}

# A stable app (scripts/build-branch-app.sh) is an evaluated bundle inode: LaunchServices
# evaluates each new inode once with a visible window, so instead of deleting one, rename it
# into the shared pool under a fresh hex name. The next checkout seeds its stable app by
# renaming a pool app and never triggers that evaluation. The pool keeps its newest 10.
pool_stable_app() {
  (( dry_run )) && return 0
  local target=${1:A} pool=$apps_cache wrapper hexdest
  wrapper=${target:h}
  [[ ${wrapper:t} == stable-* && ${wrapper:h:A} == ${pool:A} ]] || return 0
  [[ -d $target/Contents/MacOS ]] || return 0
  hexdest="$pool/$(od -An -N8 -tx1 </dev/urandom | tr -d ' \n')"
  mkdir -p "$hexdest" 2>/dev/null || return 0
  if claim "$target" "$hexdest/Intra.app"; then
    print -r -- "evaluated stable app (pool donor)" > "$hexdest/.stable-pool" 2>/dev/null || true
    rm -f "$wrapper/.synced-app-key"
    rmdir "$wrapper" 2>/dev/null || true
    print "reap: recycled stable app $target into the pool as $hexdest (evaluated inode kept for reuse)"
  else
    rmdir "$hexdest" 2>/dev/null || true
  fi
}

# A dead checkout's stable app, only from a branch-app dir about to be trashed anyway.
recycle_stable_app() {
  local dir="${1:A}"
  [[ -L $dir/Intra.app ]] && pool_stable_app "$dir/Intra.app"
  return 0
}
# Whether a branch-app dir is to stay for what it leads to: its checkout is git-locked, or a program runs from its app.
app_stays() {
  if [[ -n ${locked_app[${1:A}]:-} ]]; then print "reap: keeping $1 (its checkout is locked)"; return 0; fi
  [[ -d $1/Intra.app ]] && ! claim "${${:-$1/Intra.app}:A}"
}

# A process whose cwd or command line is under the worktree keeps it (see header) — unless
# the process is the session infrastructure that sits in every open worktree forever (the
# host shell, the Pen and intra MCP servers, the agent harness): counting those kept every
# merged branch's worktree for as long as its thread stayed open. One snapshot per run
# (every process's cwd and command line, infra filtered out), never `lsof +D`: that walks
# the whole tree, node_modules included, took minutes per call and stacked ~130 reaps that
# lagged the machine (2026-12-12). Builds are separate short-lived processes (the compiler,
# the ./dev supervisor, test binaries run from the worktree), so filtering the always-on
# harness processes never hides a build.
live_cwds=$'\n'
live_args=$'\n'
raw_cwds=$'\n'
raw_args=$'\n'
live_snapshot_ready=0
is_session_infra() {
  case $1 in
    *mcp-server-darwin*|*"/intra mcp"|*"/intra mcp "*|*" -o noprompt"*|*"--output-format stream-json"*) return 0 ;;
  esac
  return 1
}
ensure_live_snapshot() {
  (( live_snapshot_ready )) && return 0
  live_snapshot_ready=1
  local -A cwd_by_pid=() args_by_pid=() skip_pid=()
  local line cur="" pid="" a
  while IFS= read -r line; do
    case $line in
      p*) cur=${line#p} ;;
      n*) [[ -n $cur ]] && cwd_by_pid[$cur]=${line#n} ;;
    esac
  done < <(lsof -d cwd -Fn </dev/null 2>/dev/null)
  local ps_re='^[[:space:]]*([0-9]+)[[:space:]](.*)$'
  while IFS= read -r line; do
    [[ $line =~ $ps_re ]] && args_by_pid[${match[1]}]=${match[2]}
  done < <(ps -Ao pid=,args= </dev/null 2>/dev/null)
  for pid in "${(@k)args_by_pid}"; do
    a=${args_by_pid[$pid]}
    [[ $a == *"/scripts/reap.sh"* ]] || raw_args+="$a"$'\n'

    if is_session_infra "$a" || [[ $a == *"/scripts/reap.sh"* ]]; then
      skip_pid[$pid]=1
      continue
    fi
    live_args+="$a"$'\n'
  done
  for pid in "${(@k)cwd_by_pid}"; do
    [[ ${args_by_pid[$pid]:-} == *"/scripts/reap.sh"* ]] || raw_cwds+="${cwd_by_pid[$pid]}"$'\n'
    [[ -n ${skip_pid[$pid]:-} ]] && continue
    live_cwds+="${cwd_by_pid[$pid]}"$'\n'
  done
}
# Any process at all, session infrastructure included (an agent's harness, its MCP servers),
# with cwd at/under the dir or a command line naming it: the bar for removing a worktree the
# moment its branch lands, while a thread may still be open in it.
any_live() {
  local d=${1:A}
  ensure_live_snapshot
  [[ $raw_cwds == *"$d/"* || $raw_cwds == *$'\n'"$d"$'\n'* || \
     $raw_args == *"$d/"* || $raw_args == *"$d "* || $raw_args == *"$d"$'\n'* ]]
}
# Any non-infra process with cwd at/under the dir, or a command line naming it.
dir_live() {
  local d=${1:A}
  ensure_live_snapshot
  [[ $live_cwds == *"$d/"* || $live_cwds == *$'\n'"$d"$'\n'* || \
     $live_args == *"$d/"* || $live_args == *"$d "* || $live_args == *"$d"$'\n'* ]]
}
worktree_live() {
  local wt=${1:A}
  [[ -d $wt ]] || return 1
  dir_live "$wt"
}
typeset -A branch_by_sanitized wt_branch_by_base wt_path_by_branch wt_branch_by_base_path
# The git-locked checkouts, their branch-app dirs, and the names of their app folders in the cache (build-branch-app.sh's stable_key).
typeset -A wt_locked locked_app locked_stable
load_git_state() {
  local b s line list app wt_path="" block_branch=""
  list=$(git -C "$repo" worktree list --porcelain 2>/dev/null) || { print -u2 "reap: git does not say which checkouts are locked, so nothing is removed"; exit 0; }
  while IFS= read -r b; do
    [[ -n $b ]] || continue
    s=$(sanitized "$b")
    branch_by_sanitized[$s]=$b
  done < <(git -C "$repo" for-each-ref --format='%(refname:short)' refs/heads/ 2>/dev/null)

  local flush_block() {
    [[ -n $wt_path ]] || return 0
    wt_branch_by_base_path[$wt_path]=$block_branch
    wt_branch_by_base[${wt_path:t}]=$block_branch
    [[ -n $block_branch ]] && wt_path_by_branch[$block_branch]=$wt_path
  }
  while IFS= read -r line; do
    case $line in
      worktree\ *) flush_block; wt_path=${line#worktree }; block_branch="" ;;
      branch\ refs/heads/*) block_branch=${line#branch refs/heads/} ;;
      locked*) wt_locked[${wt_path:A}]=1 ;;
      "") flush_block; wt_path="" ;;
    esac
  done <<< "$list"
  flush_block
  for b in "${(@k)wt_locked}"; do
    app=$("$script_dir/branch-app-dir.sh" "$b" 2>/dev/null) || app="${b:h}/branch-app-${b:t}"  # its disk may be away
    locked_app[${app:A}]=1
    locked_stable[stable-$(print -rn -- "$app" | shasum -a 256 | cut -c1-12)]=1
  done
}

branch_merged() { git -C "$repo" merge-base --is-ancestor "$1" "$main_ref" 2>/dev/null; }

# Prints the branch a branch-app suffix belongs to: its worktree's branch, else the longest
# sanitized branch name that prefixes the suffix (branch-app-<sanitized>-<worktree hash>).
branch_app_branch() {
  local suffix=$1 b=${wt_branch_by_base[$1]:-}
  [[ -n $b ]] && { print -r -- "$b"; return 0; }
  local best="" s
  for s in "${(@k)branch_by_sanitized}"; do
    if [[ $suffix == $s || $suffix == $s-* ]] && (( ${#s} > ${#best} )); then best=$s; fi
  done
  [[ -n $best ]] && print -r -- "${branch_by_sanitized[$best]}"
}

# Any live worktree belonging to this branch-app suffix: the registered
# worktree for the branch, a same-prefixed sibling worktree dir, or the branch-app's own.
live_for() { # live_for <suffix> <branch>
  local suffix=$1 branch=${2:-} wt d
  if [[ -n $branch && -n ${wt_path_by_branch[$branch]:-} ]]; then
    wt=${wt_path_by_branch[$branch]}
    worktree_live "$wt" && return 0
  fi
  for d in "$branch_app_parent"/$suffix(N/) "$branch_app_parent"/$suffix-*(N/); do
    [[ ${d:t} == branch-app-* ]] && continue
    worktree_live "$d" && return 0
  done
  return 1
}

# Lane worktrees (~/.t3/worktrees/engine/*; INTRA_WORKTREE_PARENT) whose branch is merged into
# main: 120 of them (~300 GB, 99 merged) piled up because landing never removed one
# (2026-12-13). A worktree goes only when it is clean (no change, no untracked file: nothing
# is lost) and, at landing (strict), when no process at all runs in it; otherwise, in the
# sweep, when no process but session infrastructure runs in it and git has not touched it
# for an hour (INTRA_WORKTREE_IDLE_SECS). Removal is the same rename to trash, then `git
# worktree prune` and a background rm; the branch ref stays.
wt_parent=${INTRA_WORKTREE_PARENT:-$HOME/.t3/worktrees/engine}
worktree_idle_secs() {
  local gd newest=0 f m
  gd=$(git -C "$1" rev-parse --absolute-git-dir 2>/dev/null) || { print 0; return; }
  for f in "$gd/HEAD" "$gd/index" "$gd/logs/HEAD"; do
    m=$(stat -f '%m' "$f" 2>/dev/null) || continue
    (( m > newest )) && newest=$m
  done
  (( newest )) || { print 0; return; }
  print $(( $(date +%s) - newest ))
}
# save_worktree <path>: its commit, changes and untracked files as refs/attic/<name>, by an index of its own. Fails when it is not all there.
save_worktree() {
  local wt=$1 head tree saved name=refs/attic/${1:t} index
  head=$(git -C "$wt" rev-parse -q --verify HEAD) || return 1
  index=$(mktemp -u "${TMPDIR:-/tmp}/reap-index.XXXXXX")
  tree=$(export GIT_INDEX_FILE=$index; git -C "$wt" read-tree HEAD && git -C "$wt" add -A 2>/dev/null && git -C "$wt" write-tree)
  rm -f "$index"
  [[ -n $tree ]] || return 1
  saved=$(git -C "$wt" commit-tree "$tree" -p "$head" -m "What ${wt:t} held when it was removed") || return 1
  git -C "$repo" update-ref "$name" "$saved" && [[ $(git -C "$repo" rev-parse -q --verify "$name") == "$saved" ]]
}
# reap_worktree <path> <branch or empty> <strict 0|1>
reap_worktree() {
  local wt=${1:A} branch=$2 strict=$3 idle tip merged=1 why="merged into $main_ref"
  [[ $wt == ${wt_parent:A}/* && -d $wt && ${wt:t} != branch-app-* && ${wt:t} != .* ]] || return 0
  [[ $wt != ${repo:A} && -z ${wt_locked[$wt]:-} ]] || return 0
  if [[ -n $branch ]]; then
    [[ $branch != $main_ref ]] || return 0
    branch_merged "$branch" || merged=0
  else
    tip=$(git -C "$wt" rev-parse -q --verify HEAD 2>/dev/null) || return 0
    git -C "$repo" merge-base --is-ancestor "$tip" "$main_ref" 2>/dev/null || merged=0
  fi
  if (( strict )); then
    (( merged )) || return 0
    any_live "$wt" && { print "reap: keeping worktree $wt (a process runs in it; the sweep takes it once idle an hour)"; return 0; }
  else
    dir_live "$wt" && return 0
    idle=$(worktree_idle_secs "$wt")
    (( idle >= ${INTRA_WORKTREE_IDLE_SECS:-3600} )) || return 0
  fi
  if (( ! merged )) || [[ -n "$(git --no-optional-locks -C "$wt" status --porcelain 2>/dev/null)" ]]; then
    if (( strict || idle < ${INTRA_WORKTREE_LEFT_SECS:-259200} )); then
      (( ! merged )) || print "reap: keeping worktree $wt (uncommitted or untracked changes)"
      return 0
    fi
    why="left for three days, its work kept as refs/attic/${wt:t}"
    (( dry_run )) || save_worktree "$wt" || { print "reap: keeping worktree $wt (its work could not be saved)"; return 0; }
  fi
  if (( dry_run )); then
    print "reap: would remove worktree $wt (${branch:-detached}, $why)"
    print -r -- "$wt" >> "$dry_list"
    removed=$(( removed + 1 ))
    return 0
  fi
  local trash="${wt:h}/.reap-trash-${wt:t}-$$-$RANDOM"
  if claim "$wt" "$trash"; then
    git -C "$repo" worktree prune 2>/dev/null
    print "reap: removed worktree $wt (${branch:-detached}, $why; deleting in the background)"
    bg_rm "$trash"
    removed=$(( removed + 1 ))
  fi
}
reap_worktrees() {
  local wt
  for wt in "${(@k)wt_branch_by_base_path}"; do
    reap_worktree "$wt" "${wt_branch_by_base_path[$wt]}" 0
  done
  # Trash a stopped reap left behind (its background rm was killed): finish the deletion.
  collect_trash
  (( dry_run )) || git -C "$repo" worktree prune 2>/dev/null
}

reap_one_branch() {
  local branch=$1 s wt d suffix
  # The landed branch's own worktree first (strict: nothing may run in it), so its branch apps
  # below are no longer held by it.
  if [[ -n ${wt_path_by_branch[$branch]:-} ]]; then
    reap_worktree "${wt_path_by_branch[$branch]}" "$branch" 1
    [[ -d ${wt_path_by_branch[$branch]} ]] || unset "wt_path_by_branch[$branch]"
  fi
  s=$(sanitized "$branch")
  local -A seen=()
  local -a clones=()
  wt=${wt_path_by_branch[$branch]:-}
  [[ -n $wt && -d $branch_app_parent/branch-app-${wt:t} ]] && clones+=("$branch_app_parent/branch-app-${wt:t}")
  for d in "$branch_app_parent"/branch-app-$s(N/) "$branch_app_parent"/branch-app-$s-*(N/); do
    clones+=("$d")
  done
  for d in "${clones[@]}"; do
    [[ -n ${seen[$d]:-} ]] && continue
    seen[$d]=1
    suffix=${${d:t}#branch-app-}
    app_stays "$d" && continue
    if dir_live "$d" || live_for "$suffix" "$branch"; then
      print "reap: keeping $d (a process runs in it or in its worktree)"
    else
      recycle_stable_app "$d"
      trash_dir "$d"
    fi
  done
}

# Every cache's du total beside free space, bounded like disk-budget.sh (parallel du per
# cache, killed by captured PID after the deadline, row marked partial): a lane
# under budget must see the numbers, not wait on them.
print_cache_sizes() {
  local secs=${REAP_DU_SECS:-6}
  local -A cache_paths
  cache_paths[intra-apps-v2]=$apps_cache
  cache_paths[intra-bundles-v2]=$bundles_cache
  cache_paths[browsers]=$builds_root
  local tmpd=$(mktemp -d "${TMPDIR:-/tmp}/reap-sizes.XXXXXX") || return 0
  # One du per top-level entry, all in parallel (the disk-budget.sh pattern): a single du
  # of a whole cache outruns the deadline and would report nothing.
  local pids=() c="" i=0 entry
  for c in "${(@k)cache_paths}"; do
    : > "$tmpd/$c.list"
    [[ -d ${cache_paths[$c]} ]] || continue
    for entry in "${cache_paths[$c]}"/*(N) "${cache_paths[$c]}"/.[!.]*(N); do
      i=$(( i + 1 ))
      print -r -- "$c" > "$tmpd/$i.kind"
      du -sk -x -- "$entry" > "$tmpd/$i.du" 2>/dev/null &
      pids+=($!)
    done
  done
  typeset -F SECONDS
  local deadline=$(( SECONDS + secs )) live=0 p
  while (( SECONDS < deadline )); do
    live=0
    for p in "${pids[@]}"; do kill -0 "$p" 2>/dev/null && live=1; done
    (( live )) || break
    sleep 0.2
  done
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null; done
  wait 2>/dev/null
  local -A kb_of=() cnt_of=() got_of=()
  for c in "${(@k)cache_paths}"; do kb_of[$c]=0; cnt_of[$c]=0; got_of[$c]=0; done
  local f kk sv
  for f in "$tmpd"/*.kind; do
    kk=$(<$f); cnt_of[$kk]=$(( cnt_of[$kk] + 1 ))
    sv=$(awk '{print $1}' "${f%.kind}.du" 2>/dev/null)
    [[ $sv == <-> ]] && { kb_of[$kk]=$(( kb_of[$kk] + sv )); got_of[$kk]=$(( got_of[$kk] + 1 )); }
  done
  local total=0 kb=0 part=""
  print "reap: cache sizes (du; APFS clones share blocks, so unique bytes are less):"
  for c in intra-apps-v2 intra-bundles-v2 browsers; do
    kb=${kb_of[$c]:-0}
    if (( got_of[$c] < cnt_of[$c] )); then part=" (at least: ${got_of[$c]} of ${cnt_of[$c]} entries measured in ${secs}s)"; else part=""; fi
    total=$(( total + kb ))
    printf 'reap:   %-18s %7.1f GiB%s\n' "$c" $(( kb / 1048576.0 )) "$part"
  done
  printf 'reap:   %-18s %7.1f GiB\n' "total" $(( total / 1048576.0 ))
  print "reap: free space ${free_gb:-?} GB on $work_root (budget ${INTRA_DISK_MIN_GB:-25} GB)"
  rm -rf "$tmpd"
}

# Run folders are scratch: ./dev makes one per run (runs/<owner>-<hex>; its tmp/ is the run's TMPDIR) and removes it
# when the run passed. What a failed or killed run left, and what a script made here, goes after a day, unless its owner
# is still alive (10,900 folders had piled up by 2026-12-24). runs/keep holds output the owner or a lane asked to keep, and is
# never touched here.
reap_runs() {
  local dir name owner_pid mtime
  local cutoff=$(( $(date +%s) - 86400 ))
  [[ -d $runs_root ]] || return 0
  (( ! low )) || cutoff=$(( $(date +%s) - 10800 ))
  for dir in "$runs_root"/*(N/); do
    name=${dir:t}
    [[ $name == keep || $name == .* ]] && continue
    mtime=$(stat -f '%m' "$dir" 2>/dev/null || echo 0)
    (( mtime < cutoff )) || continue
    owner_pid=$(awk 'NR==1{print $1}' "$dir/owner" 2>/dev/null)
    if [[ $owner_pid == <-> ]] && kill -0 "$owner_pid" 2>/dev/null; then
      print "reap: keeping run $name (owner $owner_pid is alive)"
      continue
    fi
    if dir_live "$dir"; then
      print "reap: keeping run $name (a live process runs in it)"
      continue
    fi
    trash_dir "$dir"
  done
}

# A browser that runs from the system's disk clones its app there, the program itself a hard link, and takes the clone away as it
# ends by itself. A killed one leaves it, and it holds what no app folder has any more: 70 of them held 23 GB (2026-12-25).
# It goes when all of this holds, and stays at any doubt: it is half an hour old, so none that is being made; it holds an app and
# that one is Intra by its name and by what is in it, as another Chromium may use the same folder; its program is not the
# installed app's; and no process runs it. By the file's number, as a running app may go by either of its two names.
reap_clones() {
  local one app ran
  local -a programs apps
  local -a dead=( "$clones"/code_sign_clone.*(N/mm+30) )
  (( ${#dead} )) || return 0
  ran=$(lsof -w -nP -u $UID -a -d txt -Fpi 2>/dev/null)
  [[ $'\n'$ran$'\n' == *$'\n'p$$$'\n'* ]] || { print "reap: keeping the browsers' clones (could not ask what runs)"; return 0; }
  for one in $dead; do
    apps=( "$one"/*(ND) ) app=${apps[1]:-}
    programs=( "$app"/Contents/MacOS/*(N.) )
    [[ ${#apps} -eq 1 && ${#programs} -eq 1 && -d $app/Contents/Resources/intra &&
      $(plutil -extract CFBundleName raw "$app/Contents/Info.plist" 2>/dev/null) == Intra ]] || { print "reap: keeping $one (not an Intra of ours)"; continue; }
    [[ ! $programs[1] -ef $installed_app/Contents/MacOS/${programs[1]:t} ]] || { print "reap: keeping $one (the installed app's)"; continue; }
    [[ $'\n'$ran$'\n' != *$'\n'i$(stat -f %i "$programs[1]")$'\n'* ]] || { print "reap: keeping $one (its browser runs)"; continue; }
    trash_dir "$one"
  done
}

# What a killed test leaves in the system's temp folder, by the names our tools give (15 GB in 3,300 folders, 2026-12-26), and Go's
# build cache, which Go trims after five days (22 GB). Both a day old. Kept pictures and logs: three days.
temp_names=(ui-walks gostub ro-prof update-start web-film pre-push intra-hub intra-drive intra-upgrade reap- dev-quiet-keychain computer.intra.app. Test)
reap_temp() {
  local name dir trash
  (( ! dry_run )) || return 0
  [[ -d $temp_root ]] || return 0
  [[ -z $(find "$work_root/.temp-reaped" -mtime -1 2>/dev/null) ]] || return 0
  : > "$work_root/.temp-reaped"
  for name in $temp_names; do
    for dir in "$temp_root"/$name*(Nmm+1440); do
      dir_live "$dir" && continue
      trash="$temp_root/.reap-trash-${dir:t}-$$-$RANDOM"
      mv "$dir" "$trash" 2>/dev/null && bg_rm "$trash"
    done
  done
  [[ ! -d $go_cache ]] || find "$go_cache" -type f -mmin +1440 -delete 2>/dev/null
  [[ ! -d $runs_root/keep ]] || find "$runs_root/keep" -type f -mtime +3 ! -name '*.md' ! -path "$runs_root/keep/frames/*" -delete 2>/dev/null
}

reap_all() {
  local dir suffix branch
  git -C "$repo" rev-parse --show-toplevel >/dev/null 2>&1 || {
    print -u2 "reap: $repo is not a git checkout; refusing to guess which branches are gone"; exit 1; }
  git -C "$repo" rev-parse -q --verify "$main_ref^{commit}" >/dev/null 2>&1 || {
    print -u2 "reap: no main ref $main_ref in $repo; refusing (merged cannot be told from missing)"; exit 1; }
  load_git_state
  collect_trash
  reap_worktrees
  branch_by_sanitized=() wt_branch_by_base=() wt_path_by_branch=() wt_branch_by_base_path=()
  load_git_state

  # Prune old content-addressed bundle/app caches on IntraWork. Bundles: newest 4. Apps:
  # newest 10 entries (assembled app keys and per-checkout stable-* apps; an older stable app
  # joins the pool, which keeps 10 of its own), plus any entry
  # staging or the installed app resolves into, anything a live process runs from, and
  # never anything under 30 minutes old (2026-12-17: 126 GB in 156 apps). Stale publish
  # temps (.tmp-* from builds that stopped mid-publish, >30m, not live) go the same way.
  local cache_dir entry now_s=$(date +%s) cnt mtime rp
  local -i keep
  for cache_dir keep in "$bundles_cache" 4; do
    [[ -d $cache_dir ]] || continue
    cnt=0
    for entry in "$cache_dir"/[0-9a-f]*(N/om); do
      cnt=$(( cnt + 1 ))
      (( cnt <= keep )) && continue
      mtime=$(stat -f '%m' "$entry" 2>/dev/null || echo "$now_s")
      (( now_s - mtime < 1800 )) && continue
      if dir_live "$entry"; then
        print "reap: keeping $entry (a live process runs from it)"
        continue
      fi
      trash_dir "$entry"
    done
  done
  if [[ -d $apps_cache ]]; then
    local -A app_keep=()
    for rp in "$installed_app" "$staging_dir" "$staging_dir"/*(N) \
              "$installed_app"/Contents/*(N@) "$installed_app"/Contents/Frameworks/*(N@); do
      [[ -e $rp || -L $rp ]] || continue
      rp=${rp:A}
      [[ $rp == ${apps_cache:A}/* ]] || continue
      rp=${rp#${apps_cache:A}/}
      app_keep[${rp%%/*}]=1
    done
    cnt=0
    local pooled=0
    for entry in "$apps_cache"/*(N/om); do
      [[ ${entry:t} == stable-* || ${entry:t} == [0-9a-f]* ]] || continue
      if [[ -e $entry/.stable-pool && ! -d $entry/Intra.app ]]; then
        :  # its app was taken and the marker stayed: it spares nobody a check, so it goes
      elif [[ -e $entry/.stable-pool ]]; then
        pooled=$(( pooled + 1 ))
        (( pooled <= 10 )) && continue
      else
        cnt=$(( cnt + 1 ))
        (( cnt <= 10 )) && continue
      fi
      if [[ -n ${app_keep[${entry:t}]:-} ]]; then
        print "reap: keeping $entry (staging or the installed app points at it)"
        continue
      fi
      if [[ -n ${locked_stable[${entry:t}]:-} ]]; then
        print "reap: keeping $entry (its checkout is locked)"
        continue
      fi
      mtime=$(stat -f '%m' "$entry" 2>/dev/null || echo "$now_s")
      (( now_s - mtime < 1800 )) && continue
      if dir_live "$entry"; then
        print "reap: keeping $entry (a live process runs from it)"
        continue
      fi
      [[ ${entry:t} == stable-* ]] && pool_stable_app "$entry/Intra.app"
      [[ -d $entry ]] && trash_dir "$entry"
    done
  fi
  for cache_dir in "$bundles_cache" "$apps_cache"; do
    [[ -d $cache_dir ]] || continue
    for entry in "$cache_dir"/.tmp-*(N/); do
      mtime=$(stat -f '%m' "$entry" 2>/dev/null || echo "$now_s")
      (( now_s - mtime < 1800 )) && continue
      dir_live "$entry" && continue
      trash_dir "$entry"
    done
  done

  # Published browser snapshots: keep `current`, the newest three, and any snapshot the
  # installed or staged app came from (Contents/Resources/chromium-snapshot in each).
  if [[ -d $builds_root ]]; then
    local -A keep_snap recorded_snap
    local cur="" rec recorded snap_dir snap_name keep_it=0 k
    if [[ -L $builds_root/current ]]; then
      cur=$(readlink "$builds_root/current" 2>/dev/null || true); cur=${cur:t}
      [[ -n $cur ]] && keep_snap[$cur]=1
    fi
    for rec in "$installed_app" "$staging_dir/Intra.app"; do
      [[ -f $rec/Contents/Resources/chromium-snapshot ]] || continue
      recorded=$(tr -d ' \t\r\n' < "$rec/Contents/Resources/chromium-snapshot")
      [[ -n $recorded ]] && recorded_snap[$recorded]=1
    done
    cnt=0
    for snap_dir in "$builds_root"/[0-9a-f]*(N/om); do
      cnt=$(( cnt + 1 ))
      (( cnt <= 3 )) && keep_snap[${snap_dir:t}]=1
    done
    for snap_dir in "$builds_root"/[0-9a-f]*(N/); do
      snap_name=${snap_dir:t}; keep_it=0
      [[ -n ${keep_snap[$snap_name]:-} ]] && keep_it=1
      if (( ! keep_it )); then
        for k in "${(@k)recorded_snap}"; do
          if [[ $snap_name == $k || $snap_name == ${k}-* ]]; then keep_it=1; break; fi
        done
      fi
      if (( keep_it )); then
        print "reap: keeping browser snapshot $snap_name (current, newest three, or an installed/staged app's origin)"
      else
        trash_dir "$snap_dir"
      fi
    done
    # Stale publish temps: a live publish's temp dir is seconds old; past 30 minutes its
    # publisher is gone and the half-clone is trash.
    for entry in "$builds_root"/.tmp-*(N/); do
      mtime=$(stat -f '%m' "$entry" 2>/dev/null || echo "$now_s")
      (( now_s - mtime < 1800 )) && continue
      dir_live "$entry" && continue
      trash_dir "$entry"
    done
  fi

  if [[ -d $branch_app_parent ]]; then
    for dir in "$branch_app_parent"/branch-app-*(N/); do
      suffix=${${dir:t}#branch-app-}
      branch=$(branch_app_branch "$suffix")
      [[ $branch == main ]] && { print "reap: keeping $dir (main)"; continue; }
      if [[ -n $branch ]] && ! branch_merged "$branch"; then
        continue
      fi
      app_stays "$dir" && continue
      if dir_live "$dir" || live_for "$suffix" "$branch"; then
        print "reap: keeping $dir (a process runs in it or in its worktree)"
      else
        recycle_stable_app "$dir"
        trash_dir "$dir"
      fi
    done
  fi

  reap_runs
  reap_clones
  reap_temp
  local -a dry=(); (( ! dry_run )) || dry=(--dry-run)
  python3 -I "$script_dir/lib/thin.py" $dry --unless-since $(( low ? 1 : 24 )) "$work_root/.thinned" "$runs_root/keep" "$scratch_root"
  print_cache_sizes
}

# --dry-run first, then the dispatch on what remains.
if [[ ${1:-} == --dry-run ]]; then dry_run=1; shift; fi
done_word=removed
if (( dry_run )); then
  done_word="would remove"
  dry_list=$(mktemp "${TMPDIR:-/tmp}/reap-dry.XXXXXX") || dry_list=""
  [[ -n $dry_list ]] || { print -u2 "reap: cannot create the dry-run list temp; refusing"; exit 1; }
  : > "$dry_list"
fi

case $# in
  0)
    reap_all
    # Passes nobody recorded for a month (scripts/dev/program/passes.blood): their sources are gone.
    passes=( "${INTRA_CHECK_CACHE:-/Volumes/IntraWork/check-cache}"/v<->(N/) )
    (( dry_run || ! ${#passes} )) || find "${passes[@]}" -type f -mtime +30 -delete
    print "reap: done ($removed $done_word)"
    ;;
  1)
    if [[ $1 == --sizes ]]; then
      print_cache_sizes
      exit 0
    fi
    if [[ $1 == --worktrees ]]; then
      # Merged idle worktrees, then each removed one's branch apps.
      git -C "$repo" rev-parse -q --verify "$main_ref^{commit}" >/dev/null 2>&1 || exit 1
      load_git_state
      typeset -A before=()
      for d in "${(@k)wt_path_by_branch}"; do before[$d]=${wt_path_by_branch[$d]}; done
      reap_worktrees
      for d in "${(@k)before}"; do [[ -d ${before[$d]} ]] || reap_one_branch "$d"; done
      print "reap: done ($removed $done_word)"
      exit 0
    fi
    [[ -n $1 ]] || { print -u2 "usage: reap.sh [--dry-run] [<branch>|--sizes|--worktrees]"; exit 2; }
    if git -C "$repo" rev-parse --show-toplevel >/dev/null 2>&1; then load_git_state; fi
    reap_one_branch "$1"
    print "reap: done ($removed $done_word)"
    ;;
  *) print -u2 "usage: reap.sh [<branch>]"; exit 2 ;;
esac
