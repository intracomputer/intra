; The Windows installer (app.py --installer): Intra for this person alone, no administrator, into the one folder its hub serves
; the person's own data from (hub/blood/trust/WINDOWS.md). It never writes in that data, and neither does its uninstaller.
; /S /UPDATE is the app updating itself: only a higher build goes in, and Intra opens again.
Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"
; Given by app.py: APP (the folder of the app), OUT, VERSION (x.y.z), BUILD (the commit's time), SIZE (KB).
!define REG "Software\Microsoft\Windows\CurrentVersion\Uninstall\Intra"
!define KEPT "Your tabs, chats and sign-ins stay on this computer, in %LOCALAPPDATA%\Intra and %LOCALAPPDATA%\Intra Browser."
Name "Intra"
OutFile "${OUT}"
RequestExecutionLevel user
SetCompressor /SOLID lzma
InstallDir "$LOCALAPPDATA\Programs\Intra"
BrandingText " "
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Intra"
VIAddVersionKey "FileDescription" "Intra Setup"
VIAddVersionKey "CompanyName" "The Intra Authors"
VIAddVersionKey "LegalCopyright" "The Intra Authors, GPL-3.0"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
!define MUI_ICON "intra.ico"
!define MUI_UNICON "intra.ico"
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open Intra"
!define MUI_FINISHPAGE_RUN_FUNCTION Open
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!define MUI_UNCONFIRMPAGE_TEXT_TOP "${KEPT}"
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Var Updating

!macro Close folder wait
  InitPluginsDir
  File "/oname=$PLUGINSDIR\close.ps1" "close.ps1"
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\close.ps1" -App "${folder}" -Wait ${wait}'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONEXCLAMATION "Intra is still open. Close it, then try again." /SD IDOK
    SetErrorLevel 3
    Abort "Intra is still open"
  ${EndIf}
!macroend

Function Reopen
  ExecShell "" "$INSTDIR\chrome.exe" '--intra-root="$LOCALAPPDATA\Intra" --restore-last-session'
FunctionEnd

Function .onInit
  StrCpy $INSTDIR "$LOCALAPPDATA\Programs\Intra"
  StrCpy $Updating 0
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  ${IfNot} ${Errors}
    StrCpy $Updating 1
    ReadRegStr $2 HKCU "${REG}" "InstallBuild"
    ${If} ${BUILD} <= $2
      ; Intra has already quit for this update: it is opened again as it was.
      !insertmacro Close "$INSTDIR" 60
      Call Reopen
      SetErrorLevel 2
      Abort
    ${EndIf}
  ${EndIf}
FunctionEnd

Function Open
  ExecShell "" "$SMPROGRAMS\Intra.lnk"
FunctionEnd

; The new app is laid out beside the old one and takes its place by two renames, so that a cut or failed install leaves the
; old one working.
Section
  SetDetailsPrint textonly
  RMDir /r "$INSTDIR.new"
  SetOutPath "$INSTDIR.new"
  ClearErrors
  File /r "${APP}\*.*"
  WriteUninstaller "$INSTDIR.new\uninstall.exe"
  ${If} ${Errors}
    SetOutPath $TEMP
    RMDir /r "$INSTDIR.new"
    SetErrorLevel 4
    Abort "Intra could not be unpacked. Nothing was changed."
  ${EndIf}
  SetOutPath $TEMP
  ${If} $Updating == 1
    !insertmacro Close "$INSTDIR" 60
  ${Else}
    !insertmacro Close "$INSTDIR" 0
  ${EndIf}
  RMDir /r "$INSTDIR.old"
  ${If} ${FileExists} "$INSTDIR\*.*"
    ClearErrors
    Rename "$INSTDIR" "$INSTDIR.old"
    ${If} ${Errors}
      RMDir /r "$INSTDIR.new"
      MessageBox MB_OK|MB_ICONEXCLAMATION "A file of Intra is in use. Restart the computer, then try again." /SD IDOK
      SetErrorLevel 5
      Abort "Intra's folder is in use. Nothing was changed."
    ${EndIf}
  ${EndIf}
  ClearErrors
  Rename "$INSTDIR.new" "$INSTDIR"
  ${If} ${Errors}
    Rename "$INSTDIR.old" "$INSTDIR"
    SetErrorLevel 5
    Abort "Intra could not be put in place. The version before stays."
  ${EndIf}
  RMDir /r "$INSTDIR.old"

  ; Without --intra-root the browser on Windows starts no hub (IsStray in its intra_hub.cc).
  SetOutPath "$INSTDIR"
  CreateShortCut "$SMPROGRAMS\Intra.lnk" "$INSTDIR\chrome.exe" '--intra-root="$LOCALAPPDATA\Intra"'
  SetOutPath $TEMP
  WriteRegStr HKCU "${REG}" "DisplayName" "Intra"
  WriteRegStr HKCU "${REG}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${REG}" "InstallBuild" "${BUILD}"
  WriteRegStr HKCU "${REG}" "Publisher" "The Intra Authors"
  WriteRegStr HKCU "${REG}" "DisplayIcon" "$INSTDIR\chrome.exe,0"
  WriteRegStr HKCU "${REG}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${REG}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${REG}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${REG}" "EstimatedSize" ${SIZE}
  WriteRegDWORD HKCU "${REG}" "NoModify" 1
  WriteRegDWORD HKCU "${REG}" "NoRepair" 1
SectionEnd

; An update opens Intra again with the windows it had, whether it went in or not.
Function .onInstSuccess
  ${If} $Updating == 1
    Call Reopen
  ${EndIf}
FunctionEnd
Function .onInstFailed
  ${If} $Updating == 1
    Call Reopen
  ${EndIf}
FunctionEnd

; In an uninstaller $INSTDIR is the folder it stands in: a copy run from another one must delete and close nothing there.
Function un.onInit
  ${If} $INSTDIR != "$LOCALAPPDATA\Programs\Intra"
    MessageBox MB_OK|MB_ICONEXCLAMATION "This only removes Intra from $LOCALAPPDATA\Programs\Intra. Nothing was changed." /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
FunctionEnd

Section "Uninstall"
  SetDetailsPrint textonly
  SetOutPath $TEMP
  !insertmacro Close "$INSTDIR" 0
  Delete "$SMPROGRAMS\Intra.lnk"
  RMDir /r "$INSTDIR.new"
  RMDir /r "$INSTDIR.old"
  RMDir /r "$INSTDIR"
  DeleteRegKey HKCU "${REG}"
SectionEnd
