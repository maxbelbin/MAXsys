Target amd64-unicode
Unicode true
RequestExecutionLevel user

!include "MUI2.nsh"
!include "x64.nsh"

!ifndef INPUT_DIR
  !define INPUT_DIR "..\dist"
!endif
!ifndef OUTPUT_EXE
  !define OUTPUT_EXE "..\dist\MAXsys-Setup-v1.1.0.exe"
!endif
!define VERSION "1.1.0"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXsys"

Name "MAXsys"
OutFile "${OUTPUT_EXE}"
InstallDir "$LOCALAPPDATA\Programs\MAXsys"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
SetCompressor /SOLID lzma
Icon "MAXsys.ico"
UninstallIcon "MAXsys.ico"
VIProductVersion "1.1.0.0"
VIAddVersionKey "ProductName" "MAXsys"
VIAddVersionKey "FileDescription" "MAXsys vatSys Mod Manager Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"

!define MUI_ABORTWARNING
!define MUI_ICON "MAXsys.ico"
!define MUI_UNICON "MAXsys.ico"
!define MUI_WELCOMEPAGE_TITLE "Install MAXsys"
!define MUI_WELCOMEPAGE_TEXT "MAXsys installs and removes Max's vatSys plug-ins for your chosen profile.$\r$\n$\r$\nSetup adds MAXsys to your Start menu. Open it after setup to choose which plug-ins to install."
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
FunctionEnd

Section "MAXsys" SEC_MAXSYS
  SetOutPath "$INSTDIR"
  File "${INPUT_DIR}\MAXsys.exe"
  File "MAXsys.ico"
  File /oname=README.txt "${INPUT_DIR}\README.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\MAXsys.lnk" "$INSTDIR\MAXsys.exe" "" "$INSTDIR\MAXsys.ico" 0
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "MAXsys"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\MAXsys.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '$\"$INSTDIR\Uninstall.exe$\" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  SectionGetSize ${SEC_MAXSYS} $0
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $0
SectionEnd

Function un.onInit
  SetShellVarContext current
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
