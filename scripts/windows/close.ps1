# close.ps1 <app folder> [-Wait <s>]: closes the Intra of that folder the way its Exit does, so that every window comes back, and
# leaves no program of the folder running. -Wait: gives it that long to leave by itself first (an update, where it already is).
# Exit 1: it stayed open, and nothing was ended.
param([Parameter(Mandatory)][string]$App, [int]$Wait = 0)
$ErrorActionPreference = 'Stop'
Add-Type @'
using System; using System.Collections.Generic; using System.Runtime.InteropServices; using System.Text;
public static class IntraWindows {
    delegate bool Each(IntPtr h, IntPtr l);
    [DllImport("user32.dll")] static extern bool EnumWindows(Each f, IntPtr l);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
    public static IntPtr[] Of(uint[] pids) {
        var found = new List<IntPtr>();
        EnumWindows((h, l) => { uint pid; GetWindowThreadProcessId(h, out pid); var name = new StringBuilder(64); GetClassName(h, name, 64);
            if (Array.IndexOf(pids, pid) >= 0 && IsWindowVisible(h) && name.ToString() == "Chrome_WidgetWin_1") found.Add(h); return true; }, IntPtr.Zero);
        return found.ToArray();
    }
}
'@
$folder = $App.TrimEnd('\') + '\'
function mine { @(Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($folder, 'OrdinalIgnoreCase') }) }
function browser { @(mine | Where-Object Name -eq 'chrome.exe') }
function gone([int]$seconds) { foreach ($i in 1..($seconds * 4)) { if (-not (browser)) { return $true }; Start-Sleep -Milliseconds 250 }; -not (browser) }

if ($Wait -gt 0) { $null = gone $Wait }
if (browser) {
    $windows = [IntraWindows]::Of([uint32[]]@((browser).ProcessId))
    # WM_SYSCOMMAND with Chromium's IDC_EXIT: all windows at once, as Exit in its menu.
    if ($windows.Length) { $null = [IntraWindows]::PostMessage($windows[0], 0x112, [IntPtr]34031, [IntPtr]::Zero) }
    if (-not (gone 20)) {
        foreach ($w in [IntraWindows]::Of([uint32[]]@((browser).ProcessId))) { $null = [IntraWindows]::PostMessage($w, 0x112, [IntPtr]0xF060, [IntPtr]::Zero) }
        if (-not (gone 20)) { 'Intra stayed open'; exit 1 }
    }
}
# The hub goes once its shell is gone; what is left after that is ended.
foreach ($i in 1..20) { if (-not (mine)) { exit 0 }; Start-Sleep -Milliseconds 500 }
mine | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
Start-Sleep 2
if (mine) { 'a program of Intra stayed running'; exit 1 }
