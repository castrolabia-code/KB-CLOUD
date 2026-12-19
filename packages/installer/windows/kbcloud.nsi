; KB-CLOUD VALHALLA — Windows installers (NSIS 3, Unicode).
; Built by scripts/build-installer.sh with -DEDITION=server or -DEDITION=client:
;   server: kbcloud-server.exe (web panel inside) + KbCloudAdmin.exe, in Program Files\KB-CLOUD
;           (the path the Windows service, the firewall rule and the admin app use).
;   client: KbCloud.exe, in Program Files\KB-CLOUD Client. Both can live on the same PC.
; strings.nsh comes from packages/i18n/locales (installer.*).
;
; Data safety (project rules): the installers and uninstallers never touch user
; files, storage folders, the server data directory (ProgramData\KB-CLOUD) or
; saved sessions; they only add/remove program files, shortcuts and, for the
; server, its Windows service and its LAN-only firewall rule.

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma
RequestExecutionLevel admin

!define PRODUCT "KB-CLOUD VALHALLA"
!define PUBLISHER "Castro Labs"
!ifndef VERSION
  !define VERSION "0.0.0-dev"
!endif
!ifndef OUTFILE
  !define OUTFILE "KB-CLOUD-Setup.exe"
!endif
!ifndef EDITION
  !error "EDITION must be server or client"
!endif

!if "${EDITION}" == "server"
  ; Same key as the former all-in-one installer: installing this over it updates it in place.
  !define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KB-CLOUD"
  !define MAIN_EXE "KbCloudAdmin.exe"
  !define SHORTCUT "KB-CLOUD Admin.lnk"
  InstallDir "$PROGRAMFILES64\KB-CLOUD"
  !define NAME_STR "T_nameServer"
  Name "$(T_nameServer)"
!else if "${EDITION}" == "client"
  !define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KB-CLOUD-Client"
  !define MAIN_EXE "KbCloud.exe"
  !define SHORTCUT "KB-CLOUD.lnk"
  InstallDir "$PROGRAMFILES64\KB-CLOUD Client"
  !define NAME_STR "T_nameClient"
  Name "$(T_nameClient)"
!else
  !error "EDITION must be server or client"
!endif

OutFile "${OUTFILE}"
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
!define MUI_FINISHPAGE_RUN_FUNCTION RunMain
!if "${EDITION}" == "server"
  !define MUI_FINISHPAGE_RUN_TEXT "$(T_runAdmin)"
  !define MUI_PAGE_CUSTOMFUNCTION_SHOW FinishShow
!else
  !define MUI_FINISHPAGE_RUN_TEXT "$(T_runClient)"
!endif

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
VIAddVersionKey /LANG=${LANG_SPANISH} "FileDescription" "${PRODUCT} Setup (${EDITION})"
VIAddVersionKey /LANG=${LANG_SPANISH} "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=${LANG_SPANISH} "LegalCopyright" "Apache-2.0 — ${PUBLISHER}"

Var Configured ; server: "1" when ProgramData\KB-CLOUD\config.json already exists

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

!if "${EDITION}" == "client"
; A former all-in-one install that only held the client app is replaced by this one: its own
; uninstaller removes its program files (it asks first and never touches data). One that also
; holds the server is left alone: the server installer takes it over.
Section "-legacy"
  StrCpy $0 "$PROGRAMFILES64\KB-CLOUD"
  ${If} ${FileExists} "$0\KbCloud.exe"
  ${AndIfNot} ${FileExists} "$0\kbcloud-server.exe"
  ${AndIf} ${FileExists} "$0\Uninstall.exe"
    ExecWait '"$0\Uninstall.exe" _?=$0'
    Delete "$0\Uninstall.exe"
    RMDir "$0" ; only if empty
  ${EndIf}
SectionEnd
!endif

Section "$(T_${EDITION})" SecMain
  SectionIn RO
!if "${EDITION}" == "server"
  ; Update: stop the running service so its executable can be replaced, restart it afterwards.
  StrCpy $3 1
  ${If} ${FileExists} "$INSTDIR\kbcloud-server.exe"
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service stop'
    Pop $3
    Sleep 2000
  ${EndIf}
!endif
  SetOutPath "$INSTDIR"
  File /r "${DIST}\apps\*.*"
  File "${ASSETS}\LICENSE.txt"
  File "${ASSETS}\NOTICE.txt"
!if "${EDITION}" == "server"
  ${If} $3 == 0
    nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service start'
    Pop $1
  ${EndIf}
  ; The former all-in-one installer also put the client app here: its files go (the client now has
  ; its own installer); the Start menu entry is pointed at the new client when that one is installed.
  ${If} ${FileExists} "$INSTDIR\KbCloud.exe"
    !include "${LEGACY_LIST}"
    Delete "$SMPROGRAMS\KB-CLOUD.lnk"
    Delete "$DESKTOP\KB-CLOUD.lnk"
    ${If} ${FileExists} "$PROGRAMFILES64\KB-CLOUD Client\KbCloud.exe"
      CreateShortcut "$SMPROGRAMS\KB-CLOUD.lnk" "$PROGRAMFILES64\KB-CLOUD Client\KbCloud.exe"
    ${EndIf}
  ${EndIf}
!endif
  CreateShortcut "$SMPROGRAMS\${SHORTCUT}" "$INSTDIR\${MAIN_EXE}"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayName" "$(${NAME_STR})"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINST_KEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${MAIN_EXE}"
  WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1
SectionEnd

!if "${EDITION}" == "client"
Section "$(T_desktop)" SecDesktop
!else
Section /o "$(T_desktop)" SecDesktop
!endif
  CreateShortcut "$DESKTOP\${SHORTCUT}" "$INSTDIR\${MAIN_EXE}"
SectionEnd

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "64-bit Windows 10/11 required."
    Abort
  ${EndIf}
  SetRegView 64
  ; Shortcuts for every account on the PC, not only the one that approved the elevation;
  ; with "all", $APPDATA is ProgramData.
  SetShellVarContext all
  StrCpy $Configured ""
  ${If} ${FileExists} "$APPDATA\KB-CLOUD\config.json"
    StrCpy $Configured "1"
  ${EndIf}
FunctionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} "$(T_${EDITION}Desc)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "$(T_desktopDesc)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

!if "${EDITION}" == "server"
Function FinishShow
  ; A new server opens the setup wizard; an update just offers the admin app.
  ${If} $Configured == ""
    SendMessage $mui.FinishPage.Run ${WM_SETTEXT} 0 "STR:$(T_runSetup)"
  ${EndIf}
FunctionEnd

Function RunMain
  ; The setup wizard needs administrator rights, which this process already has.
  ${If} $Configured == ""
    Exec '"$INSTDIR\KbCloudAdmin.exe" --setup'
  ${Else}
    Exec '"$WINDIR\explorer.exe" "$INSTDIR\KbCloudAdmin.exe"'
  ${EndIf}
FunctionEnd
!else
; The installer runs elevated; the app itself must not (it uses the user's profile).
Function RunMain
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\KbCloud.exe"'
FunctionEnd
!endif

Section "Uninstall"
!if "${EDITION}" == "server"
  ; The service would point to a missing program: stop and remove it (its data stays).
  nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service stop'
  Pop $0
  nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" service uninstall'
  Pop $0
  nsExec::ExecToLog '"$INSTDIR\kbcloud-server.exe" firewall remove --yes'
  Pop $0
!endif
  Delete "$SMPROGRAMS\${SHORTCUT}"
  Delete "$DESKTOP\${SHORTCUT}"
  ; Only the files this installer put here (listed at build time), never the whole folder blindly.
  !include "${UNINSTALL_LIST}"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\NOTICE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR" ; only if empty
  DeleteRegKey HKLM "${UNINST_KEY}"
SectionEnd
