# run-as-person.ps1 <exe> <folder> [arguments]: runs a program on the Windows PC as the person without administrator rights
# (SSH gives an administrator's), with no window, and prints what it said. Used over SSH by the platforms lead.
param([string]$Exe,[string]$Folder,[string]$Arguments='',[int]$Seconds=100)
$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'
$name="IntraTry-$([guid]::NewGuid().ToString('N').Substring(0,8))"; $log=Join-Path $Folder "$name.log"
$run=Join-Path $Folder "$name.cmd"
Set-Content $run "@echo off`r`n`"$Exe`" $Arguments > `"$log`" 2>&1`r`n>> `"$log`" echo EXIT %ERRORLEVEL%" -Encoding ascii
# In the person's own session, as only that token is without administrator rights; conhost --headless shows no window.
$a=New-ScheduledTaskAction -Execute 'conhost.exe' -Argument "--headless cmd.exe /d /c `"$run`"" -WorkingDirectory $Folder
$p=New-ScheduledTaskPrincipal -UserId "$env:COMPUTERNAME\$env:USERNAME" -LogonType Interactive -RunLevel Limited
$s=New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName $name -Action $a -Principal $p -Settings $s | Out-Null
try { Start-ScheduledTask $name; $end=(Get-Date).AddSeconds($Seconds)
  do { Start-Sleep -Milliseconds 300; $t=(Test-Path $log) -and ((Get-Content $log -Raw) -match 'EXIT -?\d+') } until ($t -or (Get-Date) -gt $end)
  if(!$t){ 'TIMED OUT'; Stop-ScheduledTask $name }; Get-Content $log } finally { Unregister-ScheduledTask $name -Confirm:$false; Remove-Item $log,$run -EA SilentlyContinue }
