# quiet-env.sh: SOURCE this (`. scripts/quiet-env.sh`, bash or zsh) from any launcher that
# starts a test app outside ./dev (e.g. ~/Development/intra/work/helium/check.sh). It exports
# the one quiet environment every ./dev launch runs under (scripts/dev-launch.py QUIET_VARS):
# refusing shims for the keychain CLI and every provider CLI first on PATH, mock providers
# only, no keychain, and no git credential helper. Nothing here is a second copy: the values
# come from `dev-launch.py env`. Pair it with the Chromium flags in INTRA_QUIET_CHROMIUM_FLAGS.
_quiet_env_dir=$(cd "$(dirname "${BASH_SOURCE[0]:-${(%):-%x}}")" && pwd)
eval "$(python3 -I "$_quiet_env_dir/dev-launch.py" env)"
unset _quiet_env_dir
