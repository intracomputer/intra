#!/bin/zsh
# end-hubs.sh <root>: ends every hub of this run's own root with its programs, by the whole path in its arguments: hub.launched names the
# last one started, and that one may have given way to one that stays (2026-12-25). walk.sh calls it as it ends, and chromium.sh once more:
# at its time limit a walk has three seconds, and on a busy Mac the browser alone took them, so its hub stayed.
root=${1:?usage: end-hubs.sh <root>}
for hub in $(ps -axo pid=,command= | awk -v own="--root=$root" '$2 ~ "/hub$" { for (i = 3; i <= NF; i++) if ($i == own) { print $1; next } }'); do
  # Its programs run in groups of their own: take them by parent pid first.
  kids=($(pgrep -P $hub || true)); grand=(); for k in $kids; do grand+=($(pgrep -P $k || true)); done
  kill -KILL $hub $kids $grand 2>/dev/null
  echo "$(date +%H:%M:%S) killed hub $hub and its children ${kids} ${grand} (argv names $root)" >> ${KILLS_LOG:-$HOME/Development/intra/ops/kills.log}
done
exit 0
