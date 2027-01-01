#!/usr/bin/env bash
# windows-check.sh: how far a program is from running on Windows, asked on a Linux machine (hub/blood/trust/WINDOWS.md).
#
#   hub/blood/windows-check.sh <plug-in> [<entry>]           emits its IR for Windows, which needs nothing of Microsoft's,
#                                                            and names the C symbols it calls that nothing has
#   LLVM_MINGW=<dir> hub/blood/windows-check.sh <plug-in> <entry> <out.exe>
#                                                            and links it with LLVM's lld and llvm-mingw's UCRT libraries,
#                                                            to try under Wine. A release links with Microsoft's.
#                                                            EXTRA_LIBS: what else to link. agents needs a winsqlite3
#                                                            (llvm-mingw has none): SQLite built into winsqlite3.dll,
#                                                            EXTRA_LIBS="-L<its folder> -lwinsqlite3".
#                                                            WINE_TRIAL=1: stand in for what Wine 9 lacks (the hub
#                                                            needs it to serve and start a chat there). Never for
#                                                            Windows. Under Wine also build its server with
#                                                            windows-wine9.diff and start that one first (`wineserver
#                                                            -p`): without it the hub refuses to serve.
#   LLVM_MINGW=<dir> hub/blood/windows-check.sh prove <out>  makes the folder windows-prove.ps1 takes: the hub, git's, files' and
#                                                            terminal's programs,
#                                                            the contract and windows-prove.exe. <out> is empty or new.
#
# <plug-in> is as for scripts/blood.sh: hub, or plugins/<id>. <entry>: main.main for hub and agents, command.main for
# `intra`, program.main for the rest. llvm-mingw: github.com/mstorsjo/llvm-mingw, the ucrt build for this machine.
set -eu
repo="$(cd "$(dirname "$0")/../.." && pwd)"
[ $# -ge 1 ] || { echo "usage: hub/blood/windows-check.sh <plug-in> [<entry> [<out.exe>]]" >&2; exit 2; }
plugin="$1"
if [ "$plugin" = prove ]; then
  [ $# = 2 ] && [ -n "${LLVM_MINGW:-}" ] || { echo "usage: LLVM_MINGW=<dir> hub/blood/windows-check.sh prove <out>" >&2; exit 2; }
  mkdir -p "$2"
  out="$(cd "$2" && pwd)"
  [ -z "$(ls -A "$out")" ] || { echo "windows-check: $out is not empty" >&2; exit 1; }
  node "$repo/scripts/gen-contract.mjs" >&2
  "$0" hub main.main "$out/hub.exe"
  for one in git files terminal; do
    mkdir -p "$out/plugins/$one"
    "$0" "plugins/$one" program.main "$out/plugins/$one/$one-program.exe"
    # What a plug-in uses of another that is not in the folder would leave it out: only its own routes are tried.
    node -e 'const fs=require("fs"),m=JSON.parse(fs.readFileSync(process.argv[1]));delete m.uses;fs.writeFileSync(process.argv[2],JSON.stringify(m))' \
      "$repo/plugins/$one/plugin.json" "$out/plugins/$one/plugin.json"
  done
  for one in "$repo"/contract/generated/*/catalogue.json; do
    set="$(basename "$(dirname "$one")")"
    mkdir -p "$out/contract/generated/$set"
    cp "$one" "$out/contract/generated/$set/"
  done
  "$LLVM_MINGW/bin/x86_64-w64-mingw32-clang" -O2 -Wall -Wextra -Werror "$repo/hub/blood/windows-prove.c" -o "$out/windows-prove.exe" \
    -lws2_32 -ladvapi32 -lbcrypt
  echo "made: $out"
  exit 0
fi
case "$plugin" in hub | */agents) entry=main.main ;; *) entry=program.main ;; esac
entry="${2:-$entry}"
out="${3:-}"
[ -z "$out" ] || out="$(realpath -m "$out")"

# The check is what copies the sources to where they are built.
"$repo/scripts/blood.sh" check "$plugin" >&2
path="$(cd "$repo/$plugin" && pwd)"
cache="$HOME/Library/Caches/intra-blood"
copy="$cache/work/$(basename "$path")-$(printf %s "$path" | sha1sum | cut -c1-8)"
ir="$copy/.blood/windows/$entry"
rm -rf "$ir"
mkdir -p "$(dirname "$ir")"
(cd "$copy" && BLOOD_PKG_CACHE="$cache/pkgs" BLOOD_CACHE_DIR="$cache/blood" BLOOD_DB="$cache/db/$(basename "$copy")" \
  "$HOME/.blood/toolchains/v$(cat "$repo/plugins/blood-sdk/VERSION")/blood" build "$entry" --target x86_64-pc-windows-msvc --emit ir -o "$ir" >&2)
echo "IR: $ir"

[ -n "${LLVM_MINGW:-}" ] || exit 0
bin="$LLVM_MINGW/bin"
libs="$LLVM_MINGW/x86_64-w64-mingw32/lib"
obj="$ir/obj"
mkdir -p "$obj"
flags="-O2 -march=x86-64-v3 -ffp-contract=off -Wno-override-module -ffunction-sections -fdata-sections --target=x86_64-pc-windows-msvc"
find "$ir" -maxdepth 1 -name '*.ll' | xargs -P "$(nproc)" -n 1 sh -c "'$bin/clang' -c $flags \"\$0\" -o '$obj'/\$(basename \"\$0\").obj"
# The package's own C, against llvm-mingw's headers.
n=0
sed -n 's/^native-src: \([^ ]*\) [0-9].*/\1/p' "$ir/MANIFEST.txt" | while read -r c; do
  n=$((n + 1))
  "$bin/x86_64-w64-mingw32-clang" -c -O2 -Wall -Wextra -Werror "$ir/$c" -o "$obj/native-$n.obj"
done
# What clang's MSVC target asks of Microsoft's C runtime and llvm-mingw names otherwise. Only this trial needs it.
cat >"$obj/shim.c" <<'EOF'
int _fltused = 0x9875;
__asm__(".text\n.globl __chkstk\n__chkstk:\n\tjmp ___chkstk_ms\n");
EOF
# Wine 9 lacks a time zone call that Windows has, and ends the program at it. For a trial under Wine alone.
if [ -n "${WINE_TRIAL:-}" ]; then
  cat >>"$obj/shim.c" <<'EOF'
#include <windows.h>
BOOL WINAPI SystemTimeToTzSpecificLocalTimeEx(const DYNAMIC_TIME_ZONE_INFORMATION *zone, const SYSTEMTIME *utc, LPSYSTEMTIME local) {
    (void)zone;
    return SystemTimeToTzSpecificLocalTime(NULL, utc, local);
}
// And Wine 9's SetSecurityInfo drops a label without saying so. The one use of it here is the label on the hub's root
// (trust/windows.c); this sets it by the call Wine does carry out. The C calls through the import's pointer.
#include <aclapi.h>
static DWORD WINAPI set_label(HANDLE it, SE_OBJECT_TYPE kind, SECURITY_INFORMATION what, PSID owner, PSID group, PACL dacl, PACL sacl) {
    (void)kind, (void)owner, (void)group, (void)dacl;
    SECURITY_DESCRIPTOR sd;
    if (what != LABEL_SECURITY_INFORMATION || !InitializeSecurityDescriptor(&sd, SECURITY_DESCRIPTOR_REVISION)
        || !SetSecurityDescriptorSacl(&sd, TRUE, sacl, FALSE))
        return ERROR_INVALID_PARAMETER;
    return SetKernelObjectSecurity(it, what, &sd) ? ERROR_SUCCESS : GetLastError();
}
void *__imp_SetSecurityInfo = (void *)set_label;
EOF
fi
"$bin/x86_64-w64-mingw32-clang" -c -O2 "$obj/shim.c" -o "$obj/shim.obj"
if ! "$bin/x86_64-w64-mingw32-clang" -o "$out" "$obj"/*.obj "$ir/blood0.res" -Wl,--stack,8388608 \
  -lkernel32 -lsynchronization -lbcrypt -lws2_32 -ladvapi32 -liphlpapi -lcrypt32 ${EXTRA_LIBS:-} 2>"$obj/link.log"; then
  echo "missing, by the linker (of $libs):" >&2
  grep -o 'undefined symbol: .*' "$obj/link.log" | sort -u >&2 || cat "$obj/link.log" >&2
  exit 1
fi
echo "linked: $out"
