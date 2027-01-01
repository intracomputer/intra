# windows-prove.ps1: every refusal of the Windows hub and its programs, tried on this machine (trust/WINDOWS.md).
#
#   .\windows-prove.ps1 <bundle>
#
# <bundle> is the folder `LLVM_MINGW=<dir> hub/blood/windows-check.sh prove <out>` makes on a Linux machine: copy it here.
# Run it as the person, not as Administrator. It starts its own hub on a throwaway root in %LOCALAPPDATA% and removes it,
# stops only what it started, and prints one line for each check.
param([Parameter(Mandatory = $true)][string]$Bundle)
$ErrorActionPreference = 'Stop'
$folder = (Resolve-Path $Bundle).Path
& (Join-Path $folder 'windows-prove.exe') $folder
exit $LASTEXITCODE
