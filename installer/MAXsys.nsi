Target amd64-unicode
Unicode true
RequestExecutionLevel user

!include "MUI2.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"
!include "WordFunc.nsh"

!ifndef INPUT_DIR
  !define INPUT_DIR "..\dist"
!endif
!ifndef VERSION
  !define VERSION "1.2.0"
!endif
!ifndef OUTPUT_EXE
  !define OUTPUT_EXE "..\dist\MAXsys-Setup-v${VERSION}.exe"
!endif
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXsys"

Var UpdatePID
Var UpdateFolder
Var UpdateFile

Name "MAXsys"
OutFile "${OUTPUT_EXE}"
InstallDir "$LOCALAPPDATA\Programs\MAXsys"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
SetCompressor /SOLID lzma
Icon "MAXsys.ico"
UninstallIcon "MAXsys.ico"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "MAXsys"
VIAddVersionKey "CompanyName" "Max Belbin"
VIAddVersionKey "LegalCopyright" "MAXsys by Max Belbin"
VIAddVersionKey "FileDescription" "MAXsys vatSys Mod Manager Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"

!define MUI_ABORTWARNING
!define MUI_ICON "MAXsys.ico"
!define MUI_UNICON "MAXsys.ico"
!define MUI_WELCOMEPAGE_TITLE "Install MAXsys"
!define MUI_WELCOMEPAGE_TEXT "MAXsys installs and removes plug-ins for your chosen vatSys profile.$\r$\n$\r$\nSetup adds MAXsys to your Start menu. Open it after setup to choose which plug-ins to install.$\r$\n$\r$\nCreated by Max Belbin."
!define MUI_FINISHPAGE_RUN "$INSTDIR\MAXsys.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open MAXsys"
!define MUI_UNCONFIRMPAGE_TEXT_TOP "Uninstall the MAXsys mod manager. You can remove plug-ins from MAXsys before uninstalling it."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "MAXsys requires 64-bit Windows."
    Abort
  ${EndIf}
  SetShellVarContext current

  ${GetParameters} $0
  ${GetOptions} $0 "/MAXSYSUPDATE=" $UpdatePID
  IfErrors setup_lock
  IfSilent verify_update
  Abort

verify_update:
  ReadRegStr $INSTDIR HKCU "${UNINSTALL_KEY}" "InstallLocation"
  StrCmp $INSTDIR "" reject_update
  IfFileExists "$INSTDIR\MAXsys.exe" 0 reject_update
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "DisplayVersion"
  StrCmp $0 "" reject_update
  IntCmp $UpdatePID 0 reject_update reject_update
  System::Call 'kernel32::OpenProcess(i 0x100000, i 0, i $UpdatePID) p.r1 ?e'
  Pop $2
  StrCmp $1 0 update_process_missing
  System::Call 'kernel32::WaitForSingleObject(p r1, i 20000) i.r2'
  System::Call 'kernel32::CloseHandle(p r1)'
  StrCmp $2 0 setup_lock reject_update

update_process_missing:
  StrCmp $2 87 setup_lock reject_update

setup_lock:
  # Holding this handle keeps setup and the automatic updater mutually exclusive.
  System::Call 'kernel32::CreateMutexW(p 0, i 1, w "Local\MAXsysSetup") p.r1 ?e'
  Pop $2
  StrCmp $1 0 reject_update
  ${If} $2 == 183
    MessageBox MB_OK|MB_ICONINFORMATION "MAXsys Setup is already running. Open MAXsys when setup finishes."
    Abort
  ${EndIf}
  StrCmp $UpdatePID "" ready
  # Recheck after waiting in case a newer setup completed in the meantime.
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "DisplayVersion"
  StrCmp $0 "" reject_update
  ${VersionCompare} $0 "${VERSION}" $1
  StrCmp $1 2 ready stale_update

stale_update:
  Call RestartAfterUpdate
  Abort

reject_update:
  MessageBox MB_OK|MB_ICONEXCLAMATION "MAXsys Setup could not open the installed copy. Close any other MAXsys windows and try again."
  Abort

ready:
FunctionEnd

Section "MAXsys" SEC_MAXSYS
  ${If} $UpdatePID != ""
    # Stage on the same volume so file moves can preserve the previous copy.
    ClearErrors
    GetTempFileName $UpdateFolder "$INSTDIR"
    IfErrors update_stage_failed
    Delete "$UpdateFolder"
    IfErrors update_stage_failed
    CreateDirectory "$UpdateFolder\backup"
    IfErrors update_stage_failed
    SetOutPath "$UpdateFolder"
  ${Else}
    SetOutPath "$INSTDIR"
  ${EndIf}

  ClearErrors
  File "${INPUT_DIR}\MAXsys.exe"
  File "MAXsys.ico"
  File /oname=README.txt "${INPUT_DIR}\README.txt"
  WriteUninstaller "$OUTDIR\Uninstall.exe"
  ${If} $UpdatePID != ""
    IfErrors update_stage_failed

    StrCpy $UpdateFile "MAXsys.ico"
    Call MoveUpdateFile
    IfErrors update_replace_failed
    StrCpy $UpdateFile "README.txt"
    Call MoveUpdateFile
    IfErrors update_replace_failed
    StrCpy $UpdateFile "Uninstall.exe"
    Call MoveUpdateFile
    IfErrors update_replace_failed
    StrCpy $UpdateFile "MAXsys.exe"
    Call MoveUpdateFile
    IfErrors update_replace_failed

    SetOutPath "$INSTDIR"
  ${EndIf}

  CreateShortcut "$SMPROGRAMS\MAXsys.lnk" "$INSTDIR\MAXsys.exe" "" "$INSTDIR\MAXsys.ico" 0
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "MAXsys"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "Max Belbin"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\MAXsys.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '$\"$INSTDIR\Uninstall.exe$\" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  SectionGetSize ${SEC_MAXSYS} $0
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $0
  Goto installed

update_replace_failed:
  SetOutPath "$INSTDIR"
  StrCpy $UpdateFile "MAXsys.exe"
  Call RestoreUpdateFile
  StrCpy $UpdateFile "Uninstall.exe"
  Call RestoreUpdateFile
  StrCpy $UpdateFile "README.txt"
  Call RestoreUpdateFile
  StrCpy $UpdateFile "MAXsys.ico"
  Call RestoreUpdateFile

update_stage_failed:
  SetOutPath "$INSTDIR"
  Call CleanUpdateFolder
  MessageBox MB_OK|MB_ICONEXCLAMATION "MAXsys could not apply the update. Close any other MAXsys windows and try again."
  Call RestartAfterUpdate
  SetErrorLevel 1
  Quit

installed:
SectionEnd

Function MoveUpdateFile
  ClearErrors
  IfFileExists "$INSTDIR\$UpdateFile" 0 copy_new
  System::Call 'kernel32::ReplaceFileW(w "$INSTDIR\$UpdateFile", w "$UpdateFolder\$UpdateFile", w "$UpdateFolder\backup\$UpdateFile", i 0, p 0, p 0) i.r0'
  StrCmp $0 0 0 done
  SetErrors
  Return
copy_new:
  Rename "$UpdateFolder\$UpdateFile" "$INSTDIR\$UpdateFile"
done:
FunctionEnd

Function RestoreUpdateFile
  IfFileExists "$UpdateFolder\backup\$UpdateFile" restore_old
  IfFileExists "$UpdateFolder\$UpdateFile" unchanged
  Delete "$INSTDIR\$UpdateFile"
  Return
restore_old:
  Delete "$INSTDIR\$UpdateFile"
  Rename "$UpdateFolder\backup\$UpdateFile" "$INSTDIR\$UpdateFile"
unchanged:
FunctionEnd

Function CleanUpdateFolder
  ${If} $UpdateFolder != ""
    Delete "$UpdateFolder\MAXsys.exe"
    Delete "$UpdateFolder\Uninstall.exe"
    Delete "$UpdateFolder\README.txt"
    Delete "$UpdateFolder\MAXsys.ico"
    RMDir "$UpdateFolder\backup"
    RMDir "$UpdateFolder"
  ${EndIf}
FunctionEnd

Function RestartAfterUpdate
  IfFileExists "$INSTDIR\MAXsys.exe" 0 done
  SetOutPath "$INSTDIR"
  Exec '"$INSTDIR\MAXsys.exe" --maxsys-update-attempted "$EXEPATH"'
done:
FunctionEnd

Function .onInstSuccess
  ${If} $UpdatePID != ""
    # Only a MAXsys-initiated silent update restarts the launcher.
    Delete "$UpdateFolder\backup\MAXsys.exe"
    Delete "$UpdateFolder\backup\Uninstall.exe"
    Delete "$UpdateFolder\backup\README.txt"
    Delete "$UpdateFolder\backup\MAXsys.ico"
    Call CleanUpdateFolder
    Call RestartAfterUpdate
  ${EndIf}
FunctionEnd

Function un.onInit
  SetShellVarContext current
  System::Call 'kernel32::CreateMutexW(p 0, i 1, w "Local\MAXsysSetup") p.r1 ?e'
  Pop $2
  ${If} $1 == 0
  ${OrIf} $2 == 183
    MessageBox MB_OK|MB_ICONINFORMATION "Close MAXsys Setup before uninstalling MAXsys." /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Section "Uninstall"
  Delete "$SMPROGRAMS\MAXsys.lnk"
  Delete "$INSTDIR\MAXsys.exe"
  Delete "$INSTDIR\MAXsys.ico"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
