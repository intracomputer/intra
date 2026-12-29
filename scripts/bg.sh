#!/bin/sh
# bg: run a command as OS background work, so it never delays the person's engine,
# front or app. One wrapper for every spawn point of ours (builds, walks, copies,
# tests, browsers); never wrap the installed engine/front/app or a throwaway engine standing
# in for it in a proof.
#
#   bg.sh <command> [args...]
#
# Policy (measured on this machine at load ~135, victim = a request doing real work
# behind 4 CPU burners): nice 19 + taskpolicy -d throttle. taskpolicy -b
# (PRIO_DARWIN_BG) and -c background (QoS clamp) were rejected: at that load they
# starve even /bin/echo past 15s (the machine is never idle enough for them), while
# nice 19 still progresses and -d throttle only deprioritises disk I/O. Burner
# throughput stayed within noise of unprioritised; victim p90 fell from 198ms.
#
# Already wrapped (INTRA_BG=1, inherited by children, who also inherit the nice
# value and I/O policy) or opted out (INTRA_BG=off): runs the command as-is.
# INTRA_BG_NICE overrides the nice value (default 19).
#
# A builder's shell script puts this guarded line first (the guard stops a loop):
#   [ -z "${INTRA_BG-}" ] && exec "${0:A:h}/bg.sh" "$0" "$@"
# An interactive builder shell instead:  exec scripts/bg.sh zsh -i
# Guard and wrapper are one pair in this repo: exec'ing a foreign bg.sh that sets a
# different variable loops forever, silently (2026-12-12: a foreign bg.sh still set
# the old variable after the rename, and a boot check hung 900s with no output).

if [ $# -eq 0 ]; then
  echo "usage: bg.sh <command> [args...]" >&2
  exit 2
fi
case "${INTRA_BG:-}" in
  1|off) exec "$@" ;;
esac

export INTRA_BG=1
nice_n="${INTRA_BG_NICE:-19}"
if command -v nice >/dev/null 2>&1 && command -v taskpolicy >/dev/null 2>&1; then
  exec nice -n "$nice_n" taskpolicy -d throttle "$@"
elif command -v nice >/dev/null 2>&1; then
  exec nice -n "$nice_n" "$@"
elif command -v taskpolicy >/dev/null 2>&1; then
  exec taskpolicy -d throttle "$@"
else
  exec "$@"
fi
