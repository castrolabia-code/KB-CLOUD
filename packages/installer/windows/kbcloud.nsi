; KB-CLOUD VALHALLA — Windows installer (NSIS 3, Unicode).
; Built by scripts/build-installer.sh, which publishes the apps into $%KB_DIST%
; and generates strings.nsh from packages/i18n/locales (installer.*).
;
; Data safety (project rules): the installer and uninstaller never touch user
; files, storage folders, the server data directory (ProgramData\KB-CLOUD) or
; saved sessions; they only add/remove program files, shortcuts and, for the
; server, its Windows service and its LAN-only firewall rule.

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma
RequestExecutionLevel admin

!define PRODUCT "KB-CLOUD VALHALLA"
!define PUBLISHER "Castro Labs"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KB-CLOUD"
!ifndef VERSION
  !define VERSION "0.0.0-dev"
!endif
!ifndef OUTFILE
  !define OUTFILE "KB-CLOUD-Setup.exe"
!endif

Name "${PRODUCT}"
OutFile "${OUTFILE}"
InstallDir "$PROGRAMFILES64\KB-CLOUD"
InstallDirRegKey HKLM "${UNINST_KEY}" "InstallLocation"
BrandingText "${PRODUCT} ${VERSION}"

!include "MUI2.nsh"
!include "x64.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"

!define MUI_ICON "${ASSETS}\kb-cloud.ico"
!define MUI_UNICON "${ASSETS}\kb-cloud.ico"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_SMALLDESC

!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "$(T_runClient)"
!define MUI_FINISHPAGE_RUN_FUNCTION RunClient
!define MUI_FINISHPAGE_SHOWREADME
!define MUI_FINISHPAGE_SHOWREADME_TEXT "$(T_runSetup)"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION RunSetup
!define MUI_PAGE_CUSTOMFUNCTION_SHOW FinishShow

!insertmacro MUI_PAGE_LICENSE "${ASSETS}\LICENSE.txt"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

; The first language is the fallback; NSIS picks the one matching Windows.
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "PortugueseBR"
!include "${STRINGS}"

VIProductVersion "${VIVERSION}"
VIAddVersionKey /LANG=${LANG_SPANISH} "ProductName" "${PRODUCT}"
VIAddVersionKey /LANG=${LANG_SPANISH} "CompanyName" "${PUBLISHER}"
VIAddVersionKey /LANG=${LANG_SPANISH} "FileDescription" "${PRODUCT} Setup"
VIAddVersionKey /LANG=${LANG_SPANISH} "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=${LANG_SPANISH} "LegalCopyright" "Apache-2.0 — ${PUBLISHER}"

Function un.onInit
  SetRegView 64
  SetShellVarContext all
  MessageBox MB_YESNO|MB_ICONQUESTION "$(T_keepData)" IDYES +2
  Abort
FunctionEnd

!ifndef OFFLINE
; The apps need the .NET 10 Desktop Runtime. When Windows does not have it, it is downloaded from
; Microsoft (official aka.ms link, as used by dotnet-install), its Authenticode signature is checked
; to be Microsoft's, and it is installed silently. The offline build (-DOFFLINE) carries the runtime instead.
Section "-runtime"
  FindFirst $0 $1 "$PROGRAMFILES64\dotnet\shared\Microsoft.WindowsDesktop.App\10.*"
  FindClose $0
  ${If} $1 != ""
    Return
  ${EndIf}
  DetailPrint "$(T_runtimeDownloading)"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "get-runtime.ps1"
  StrCpy $2 "$PLUGINSDIR\windowsdesktop-runtime-win-x64.exe"
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$PLUGINSDIR\get-runtime.ps1" -Out "$2"'
  Pop $0
  ${If} $0 == 2
    MessageBox MB_ICONSTOP "$(T_runtimeBadSignature)"
    Abort
  ${ElseIf} $0 != 0
    MessageBox MB_ICONSTOP "$(T_runtimeFailed)"
    Abort
  ${EndIf}
  ExecWait '"$2" /install /quiet /norestart' $0
  Delete "$2"
  ; 0 = installed, 3010 = installed, restart pending (the apps run anyway), 1638 = newer already present.
  ${If} $0 != 0
  ${AndIf} $0 != 3010
  ${AndIf} $0 != 1638
    MessageBox MB_ICONSTOP "$(T_runtimeFailed)"
    Abort
  ${EndIf}
SectionEnd
!endif

; Both apps (and, in the offline build, one shared copy of the .NET runtime).
Section "-apps"
  SetOutPath "$INSTDIR"
  File /r "${DIST}\apps\*.*"
  File "${ASSETS}\LICENSE.txt"
  File "${ASSETS}\NOTICE.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayName" "${PRODUCT}"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINST_KEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\KbCloud.exe"
  WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section "$(T_client)" SecClient
  CreateShortcut "$SMPROGRAMS\KB-CLOUD.lnk" "$INSTDIR\KbCloud.exe"
SectionEnd

Section /o "$(T_desktop)" SecDesktop
  CreateShortcut "$DESKTOP\KB-CLOUD.lnk" "$INSTDIR\KbCloud.exe"
SectionEnd

Section /o "$(T_server)" SecServer
  ; Update: stop the running service so its executable can be replaced, restart it afterwards.
  StrCpy $0 1
  ${If} ${FileExists} "$INSTDIR\kbcloud-server.exe"
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service stop'
    Pop $0
    Sleep 2000
  ${EndIf}
  SetOutPath "$INSTDIR"
  File "${DIST}\kbcloud-server.exe"
  ${If} $0 == 0
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service start'
    Pop $1
  ${EndIf}
  CreateShortcut "$SMPROGRAMS\KB-CLOUD Admin.lnk" "$INSTDIR\KbCloudAdmin.exe"
SectionEnd

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "64-bit Windows 10/11 required."
    Abort
  ${EndIf}
  SetRegView 64
  ; Shortcuts for every account on the PC, not only the one that approved the elevation.
  SetShellVarContext all
  ; An existing server install is updated by default.
  ${If} ${FileExists} "$INSTDIR\kbcloud-server.exe"
    !insertmacro SelectSection ${SecServer}
  ${EndIf}
FunctionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecClient} "$(T_clientDesc)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "$(T_desktopDesc)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecServer} "$(T_serverDesc)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Function FinishShow
  ; Offer each follow-up only when its component was installed.
  ${IfNot} ${SectionIsSelected} ${SecServer}
    ShowWindow $mui.FinishPage.ShowReadme ${SW_HIDE}
  ${Else}
    ${NSD_Uncheck} $mui.FinishPage.Run
  ${EndIf}
  ${IfNot} ${SectionIsSelected} ${SecClient}
    ShowWindow $mui.FinishPage.Run ${SW_HIDE}
  ${EndIf}
FunctionEnd

; The installer runs elevated; the apps themselves must not (they use the user's profile).
Function RunClient
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\KbCloud.exe"'
FunctionEnd

Function RunSetup
  ; The setup wizard needs administrator rights, which this process already has.
  Exec '"$INSTDIR\KbCloudAdmin.exe" --setup'
FunctionEnd

Section "Uninstall"
  ${If} ${FileExists} "$INSTDIR\kbcloud-server.exe"
    ; The service would point to a missing program: stop and remove it (its data stays).
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service stop'
    Pop $0
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service uninstall'
    Pop $0
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" firewall remove --yes'
    Pop $0
  ${EndIf}
  Delete "$SMPROGRAMS\KB-CLOUD.lnk"
  Delete "$SMPROGRAMS\KB-CLOUD Admin.lnk"
  Delete "$DESKTOP\KB-CLOUD.lnk"
  ; Only the files this installer put here (listed at build time), never the whole folder blindly.
  !include "${UNINSTALL_LIST}"
  Delete "$INSTDIR\kbcloud-server.exe"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\NOTICE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR" ; only if empty
  DeleteRegKey HKLM "${UNINST_KEY}"
SectionEnd
