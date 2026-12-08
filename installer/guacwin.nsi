; ---------------------------------------------------------------------------
; GuacWin NSIS installer (machine wide, administrator)
;
; Build (the payload is staged first by scripts/make-dist.sh or
; installer/build-installer.ps1):
;
;   makensis "-DPRODUCT_VERSION=1.1.7" "-DPRODUCT_FILEVERSION=1.1.7.0" installer/guacwin.nsi
;
; Output: dist/GuacWin-Setup-<version>.exe
;
; Install behaviour on a machine that already has GuacWin:
;   older version  -> stop the old copy, overwrite it in place (upgrade)
;   same or newer  -> stop it, remove it (uninstall), then install again
; %ProgramData%\GuacWin (settings, user-mapping.xml, runtime state) is kept.
;
; Installer languages: Japanese, English, Simplified Chinese, Traditional
; Chinese, Korean, Spanish, French and German. The user picks one in the first
; dialog (MUI_LANGDLL) and every page, including the license, follows it.
; ---------------------------------------------------------------------------

Unicode true
SetCompressor /SOLID lzma

; NSIS itself is a 32-bit program, so HKLM\Software would land in WOW6432Node.
; GuacWin is a machine wide 64-bit application, so every write goes to the
; 64-bit view (SetRegView is called inside .onInit, WriteInstallRegistry and
; the uninstall section; the directive is not valid at file scope).
!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "1.1.7"
!endif
!ifndef PRODUCT_FILEVERSION
  !define PRODUCT_FILEVERSION "1.1.7.0"
!endif

!define PRODUCT_NAME        "GuacWin"
!define PRODUCT_FULL_NAME   "GuacWin - Apache Guacamole for Windows"
!define PRODUCT_PUBLISHER   "Hikaproj"
!define PRODUCT_WEB_SITE    "https://github.com/hikaproj/guacamole-windows"
!define PRODUCT_DIR_REGKEY  "Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
!define PRODUCT_UNINST_KEY  "Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"

!define MUI_ICON            "..\assets\guacwin.ico"
!define MUI_UNICON          "..\assets\guacwin.ico"
!define MUI_ABORTWARNING
!define MUI_LANGDLL_ALLLANGUAGES

; The finish page is a custom page (FinishPageShow below) instead of
; MUI_PAGE_FINISH: MUI only offers one "run something" checkbox, and GuacWin
; needs two independent ones - the management console and the auto-start
; settings app - next to the README link.

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "WordFunc.nsh"
!include "x64.nsh"
!include "nsDialogs.nsh"
!include "lang\strings.nsh"

Name "${PRODUCT_NAME} ${PRODUCT_VERSION}"
OutFile "..\dist\GuacWin-Setup-${PRODUCT_VERSION}.exe"
InstallDir "$PROGRAMFILES64\${PRODUCT_NAME}"
ShowInstDetails show
ShowUnInstDetails show
BrandingText "${PRODUCT_NAME} - ${PRODUCT_PUBLISHER}"
RequestExecutionLevel admin

Var SkipRuntime
Var CleanRuntime
Var RuntimeFailed
Var FinishRun
Var FinishAutoStart
Var FinishReadme
Var FinishRunBox
Var FinishAutoStartBox
Var FinishReadmeBox
Var OldRoot
Var PrevVersion
Var PrevMode
Var RemoveData
Var NoteLabel
Var NoteStatus
Var NoteRunButton
Var NoteLogButton
Var PowerShellExe
Var DataDir
Var OldServiceRunning

; Auto-start page state
Var AutoMode
Var AutoDelay
Var AutoStartService
Var RadioKeep
Var RadioNone
Var RadioService
Var RadioServiceDelayed
Var RadioLogon
Var DelayCombo
Var ServiceCheck
Var AutoNoteLabel

; Management console exposure page state
Var ConsoleMode
Var RadioConsoleKeep
Var RadioConsoleLoopback
Var RadioConsoleProxy
Var RadioConsoleAll
Var ConsoleHint
Var NetMode
Var RadioNetKeep
Var RadioNetNAT
Var RadioNetBridged
Var NetTap
Var NetTapAuto
Var TapDetectBtn
Var TapInstallBtn
Var NetStatic
Var NetIP
Var NetPrefix
Var NetGateway
Var NetDNS
Var NetHint

VIProductVersion "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "ProductName"     "${PRODUCT_NAME}"
VIAddVersionKey /LANG=0 "CompanyName"     "${PRODUCT_PUBLISHER}"
VIAddVersionKey /LANG=0 "FileDescription" "GuacWin installer (Apache Guacamole for Windows)"
VIAddVersionKey /LANG=0 "FileVersion"     "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "LegalCopyright"  "Copyright (c) 2026 Hikaproj"
VIAddVersionKey /LANG=0 "OriginalFilename" "GuacWin-Setup-${PRODUCT_VERSION}.exe"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE $(LICENSE_FILE)
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
Page custom ConsolePageShow ConsolePageLeave
Page custom NetworkPageShow NetworkPageLeave
Page custom AutoStartPageShow AutoStartPageLeave
Page custom RuntimeNoteShow RuntimeNoteLeave
Page custom FinishPageShow FinishPageLeave

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "TradChinese"
!insertmacro MUI_LANGUAGE "Korean"
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "French"
!insertmacro MUI_LANGUAGE "German"

; ---------------------------------------------------------------------------
; PowerShell path
;
; The installer is a 32-bit process. Calling $SYSDIR\WindowsPowerShell started
; the 32-bit PowerShell under WOW64, which sees C:\Program Files (x86) and the
; redirected registry. The runtime download then worked with the wrong paths,
; which is why the automatic run looked broken. On 64-bit Windows the 64-bit
; PowerShell is reached through Sysnative.
; ---------------------------------------------------------------------------
!macro ResolvePowerShellBody
  StrCpy $PowerShellExe "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe"
  ${If} ${RunningX64}
  ${AndIf} ${FileExists} "$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
    StrCpy $PowerShellExe "$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
  ${EndIf}
  ${IfNot} ${FileExists} "$PowerShellExe"
    StrCpy $PowerShellExe "powershell.exe"
  ${EndIf}
!macroend

Function ResolvePowerShell
  !insertmacro ResolvePowerShellBody
  DetailPrint "PowerShell: $PowerShellExe"
FunctionEnd

Function un.ResolvePowerShell
  !insertmacro ResolvePowerShellBody
FunctionEnd

; Write the Add/Remove Programs entry in both registry views so that every
; version of the entry (including the WOW6432Node copy older releases made)
; describes the same installation.
Function WriteInstallRegistry
  SetRegView 64
  Call WriteUninstallRegistry
  SetRegView 32
  Call WriteUninstallRegistry
  SetRegView 64
FunctionEnd

Function WriteUninstallRegistry
  WriteRegStr HKLM "${PRODUCT_DIR_REGKEY}" "" "$INSTDIR\guacwin.exe"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "DisplayName"     "${PRODUCT_FULL_NAME}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "DisplayVersion"  "${PRODUCT_VERSION}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "Publisher"       "${PRODUCT_PUBLISHER}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "URLInfoAbout"    "${PRODUCT_WEB_SITE}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "DisplayIcon"     "$INSTDIR\assets\guacwin.ico"
  ; Windows starts this string directly from "Apps & features". It has to be a
  ; program that exists, so it points at the compiled uninstaller and not at
  ; the PowerShell helper (opening a .ps1 only starts an editor).
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "UninstallString"      "$\"$INSTDIR\installer\Uninstall-GuacWin.exe$\""
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "QuietUninstallString" "$\"$INSTDIR\installer\Uninstall-GuacWin.exe$\" /S"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegDWORD HKLM "${PRODUCT_UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${PRODUCT_UNINST_KEY}" "NoRepair" 1
FunctionEnd

; Strip the trailing CR/LF of a VERSION file read with FileRead.
; Input and output: $R0
Function TrimVersion
  trim_loop:
    StrCpy $R1 $R0 1 -1
    ${If} $R1 == "$\r"
    ${OrIf} $R1 == "$\n"
    ${OrIf} $R1 == " "
      StrCpy $R0 $R0 -1
      Goto trim_loop
    ${EndIf}
FunctionEnd

; Does $R0 look like a GuacWin folder? Result in $R1 (1/0).
; A folder only becomes a delete target when one of the markers is inside it.
Function TestGuacWinRoot
  StrCpy $R1 "0"
  ${If} $R0 == ""
    Return
  ${EndIf}
  ${If} ${FileExists} "$R0\guacwin.exe"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\guacwin-tray.exe"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\.installed"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\installer\Uninstall-GuacWin.ps1"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\scripts\fetch-runtime.ps1"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\runtime\*.*"
    StrCpy $R1 "1"
  ${EndIf}
FunctionEnd

; Find an existing installation and decide what to do with it.
; Sets $OldRoot, $PrevVersion, $PrevMode (none / upgrade / reinstall).
Function GetPreviousInstall
  StrCpy $OldRoot ""
  StrCpy $PrevVersion ""
  StrCpy $PrevMode "none"

  SetRegView 64
  ReadRegStr $0 HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation"
  ReadRegStr $1 HKLM "${PRODUCT_UNINST_KEY}" "DisplayVersion"
  ${If} $0 != ""
    StrCpy $OldRoot "$0"
    StrCpy $PrevVersion "$1"
  ${EndIf}
  ${If} $OldRoot == ""
    SetRegView 32
    ReadRegStr $0 HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation"
    ReadRegStr $1 HKLM "${PRODUCT_UNINST_KEY}" "DisplayVersion"
    ${If} $0 != ""
      StrCpy $OldRoot "$0"
      StrCpy $PrevVersion "$1"
    ${EndIf}
  ${EndIf}
  SetRegView 64

  ${If} $OldRoot == ""
    ReadRegStr $0 HKCU "${PRODUCT_UNINST_KEY}" "InstallLocation"
    ReadRegStr $1 HKCU "${PRODUCT_UNINST_KEY}" "DisplayVersion"
    ${If} $0 != ""
      StrCpy $OldRoot "$0"
      StrCpy $PrevVersion "$1"
    ${EndIf}
  ${EndIf}

  ; Older versions pointed the App Paths entry at the executable; the folder is
  ; still usable when the uninstall key was removed by a failed uninstall.
  ${If} $OldRoot == ""
    ReadRegStr $0 HKLM "${PRODUCT_DIR_REGKEY}" ""
    ${If} $0 == ""
      SetRegView 32
      ReadRegStr $0 HKLM "${PRODUCT_DIR_REGKEY}" ""
      SetRegView 64
    ${EndIf}
    ${If} $0 == ""
      ReadRegStr $0 HKCU "${PRODUCT_DIR_REGKEY}" ""
    ${EndIf}
    ${If} $0 != ""
      ${GetParent} "$0" $0
      StrCpy $OldRoot "$0"
    ${EndIf}
  ${EndIf}

  ; No registry entry at all: look at the default folders.
  ${If} $OldRoot == ""
    ${If} ${FileExists} "$PROGRAMFILES64\GuacWin\guacwin.exe"
      StrCpy $OldRoot "$PROGRAMFILES64\GuacWin"
    ${ElseIf} ${FileExists} "$PROGRAMFILES32\GuacWin\guacwin.exe"
      StrCpy $OldRoot "$PROGRAMFILES32\GuacWin"
    ${EndIf}
  ${EndIf}

  ; Never treat a drive root (or Windows itself) as an installation folder,
  ; even if the registry entry is damaged.
  ${If} $OldRoot != ""
    StrLen $0 "$OldRoot"
    ${If} $0 < 4
      StrCpy $OldRoot ""
    ${EndIf}
  ${EndIf}
  ${If} $OldRoot == "$WINDIR"
    StrCpy $OldRoot ""
  ${EndIf}

  ; Only accept the folder when it still contains GuacWin files.
  ${If} $OldRoot != ""
    StrCpy $R0 "$OldRoot"
    Call TestGuacWinRoot
    ${If} $R1 != "1"
      StrCpy $OldRoot ""
    ${EndIf}
  ${EndIf}

  ; The version from the VERSION file is the fallback for entries without
  ; DisplayVersion (and for a manually copied installation folder).
  ${If} $OldRoot != ""
  ${AndIf} $PrevVersion == ""
  ${AndIf} ${FileExists} "$OldRoot\VERSION"
    FileOpen $9 "$OldRoot\VERSION" r
    FileRead $9 $0
    FileClose $9
    StrCpy $R0 "$0"
    Call TrimVersion
    StrCpy $PrevVersion "$R0"
  ${EndIf}

  ${If} $OldRoot != ""
    ; A /D=... override (or a path chosen on the command line) stays in
    ; effect: only the untouched default folder is redirected to the folder of
    ; the existing installation.
    ${If} $INSTDIR == "$PROGRAMFILES64\GuacWin"
      StrCpy $INSTDIR "$OldRoot"
    ${EndIf}
    ${If} $PrevVersion == ""
      StrCpy $PrevMode "upgrade"
    ${Else}
      ${VersionCompare} "$PrevVersion" "${PRODUCT_VERSION}" $0
      ${If} $0 == "2"
        StrCpy $PrevMode "upgrade"
      ${Else}
        StrCpy $PrevMode "reinstall"
      ${EndIf}
    ${EndIf}
  ${EndIf}
FunctionEnd

; Stop the console, the tray, the service, QEMU and the JRE of an earlier
; installation so their files can be replaced or deleted.
Function StopExistingInstall
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=$PLUGINSDIR\Stop-GuacWinProcesses.ps1" "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"
  ${If} $OldRoot != ""
  ${AndIf} $OldRoot != $INSTDIR
    nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$OldRoot"'
    Pop $0
  ${EndIf}
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$INSTDIR"'
  Pop $0
  Sleep 600
FunctionEnd

; Uninstall the copy that is already there (used when the installed version is
; the same or newer than this package). The app files, shortcuts, firewall rule,
; service and registry entries go; runtime\ and %ProgramData%\GuacWin stay so
; the settings survive and fetch-runtime.ps1 can repair the runtime without
; downloading everything again. Root comes in $R0.
Function CleanupPreviousInstall
  StrCpy $R0 "$INSTDIR"
  ${If} $OldRoot != ""
    StrCpy $R0 "$OldRoot"
  ${EndIf}
  Call TestGuacWinRoot
  ${If} $R1 != "1"
    DetailPrint "既存の GuacWin フォルダーではないため、削除せずに上書きします: $R0"
    Return
  ${EndIf}

  DetailPrint "既存の GuacWin をアンインストールしています: $R0"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=$PLUGINSDIR\Stop-GuacWinProcesses.ps1" "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$R0" -RemoveService'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-tray.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-autostart.exe /F'
  Pop $0
  nsExec::Exec 'sc stop GuacWin'
  Pop $0
  nsExec::Exec 'sc delete GuacWin'
  Pop $0
  Sleep 1200

  nsExec::Exec 'netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)"'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall delete rule name="GuacWin (management console)"'
  Pop $0

  SetShellVarContext all
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"
  SetShellVarContext current
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"

  SetRegView 64
  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"
  SetRegView 32
  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"
  SetRegView 64
  DeleteRegKey HKCU "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKCU "${PRODUCT_DIR_REGKEY}"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "GuacWin"

  ; runtime\ (and its download cache) is kept on purpose.
  DetailPrint "以前のファイルを削除しています: $R0"
  RMDir /r "$R0\assets"
  RMDir /r "$R0\scripts"
  RMDir /r "$R0\vm"
  RMDir /r "$R0\wiki"
  RMDir /r "$R0\config"
  RMDir /r "$R0\data"
  RMDir /r "$R0\logs"
  Delete "$R0\guacwin.exe"
  Delete "$R0\guacwin-tray.exe"
  Delete "$R0\guacwin-autostart.exe"
  Delete "$R0\README.md"
  Delete "$R0\LICENSE"
  Delete "$R0\VERSION"
  Delete "$R0\CHANGELOG.md"
  Delete "$R0\THIRD-PARTY-NOTICES.md"
  Delete "$R0\.installed"
  Delete "$R0\installer\Uninstall-GuacWin.exe"
  Delete "$R0\installer\Uninstall-GuacWin.ps1"
  Delete "$R0\installer\Install-GuacWin.ps1"
  Delete "$R0\installer\Install.cmd"
  Delete "$R0\installer\Stop-GuacWinProcesses.ps1"
  RMDir "$R0\installer"

  ; A running QEMU or JVM can hold a file for a moment after it was asked to
  ; quit; retry once.
  ${If} ${FileExists} "$R0\guacwin.exe"
    Sleep 1500
    Delete "$R0\guacwin.exe"
  ${EndIf}
  ${If} ${FileExists} "$R0\installer\*.*"
    Sleep 1000
    RMDir /r "$R0\installer"
  ${EndIf}
  DetailPrint "既存のインストールを整理しました (runtime と設定は残しています)"
FunctionEnd

; ---------------------------------------------------------------------------
; Sections
; ---------------------------------------------------------------------------
Section "$(SEC_MAIN_NAME)" SEC_MAIN
  SectionIn RO

  ; An upgrade stops the old copy; a same-or-newer installation is removed
  ; first. Both paths are silent and never show an error dialog.
  ${If} $PrevMode == "reinstall"
    Call CleanupPreviousInstall
  ${Else}
    Call StopExistingInstall
  ${EndIf}

  ; /CLEAN_RUNTIME throws away the downloaded runtime as well and fetches it
  ; again; the default keeps it so a reinstall does not download 250 MB.
  ${If} $CleanRuntime == "1"
    DetailPrint "runtime を削除して取得し直します"
    RMDir /r "$INSTDIR\runtime"
  ${EndIf}

  SetOutPath "$INSTDIR"
  SetOverwrite on

  File "..\dist\payload\guacwin.exe"
  File "..\dist\payload\guacwin-tray.exe"
  File "..\dist\payload\guacwin-autostart.exe"
  File "..\dist\payload\README.md"
  File "..\dist\payload\LICENSE"
  File "..\dist\payload\VERSION"
  File "..\dist\payload\CHANGELOG.md"
  File "..\dist\payload\THIRD-PARTY-NOTICES.md"

  SetOutPath "$INSTDIR\assets"
  File "..\dist\payload\assets\guacwin.ico"

  SetOutPath "$INSTDIR\assets\icons"
  File /r "..\dist\payload\assets\icons\*.*"

  SetOutPath "$INSTDIR\assets\diagrams"
  File /r "..\dist\payload\assets\diagrams\*.*"

  SetOutPath "$INSTDIR\assets\badges"
  File /r "..\dist\payload\assets\badges\*.*"

  SetOutPath "$INSTDIR\docs\i18n"
  File /r "..\dist\payload\docs\i18n\*.*"

  SetOutPath "$INSTDIR\scripts"
  File "..\dist\payload\scripts\fetch-runtime.ps1"
  File "..\dist\payload\scripts\Install-TapDriver.ps1"
  File "..\dist\payload\scripts\build-launcher.ps1"
  File "..\dist\payload\scripts\verify-install.ps1"

  SetOutPath "$INSTDIR\vm"
  File "..\dist\payload\vm\guacd-init.sh"
  File "..\dist\payload\vm\build-guacd-image.sh"
  File "..\dist\payload\vm\start-guacd-vm.ps1"
  File "..\dist\payload\vm\stop-guacd-vm.ps1"

  SetOutPath "$INSTDIR\installer"
  File "..\dist\payload\installer\Uninstall-GuacWin.ps1"
  File "..\dist\payload\installer\Install-GuacWin.ps1"
  File "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"

  SetOutPath "$INSTDIR\wiki"
  File /r "..\dist\payload\wiki\*.*"

  ; Configuration and the downloaded runtime are created by GuacWin on first
  ; start below %ProgramData%\GuacWin (Program Files is read-only).

  Call WriteInstallRegistry

  ; Marker read by guacwin.exe: an installed copy always keeps its writable
  ; state in %ProgramData%\GuacWin, never in Program Files.
  FileOpen $0 "$INSTDIR\.installed" w
  FileWrite $0 "GuacWin ${PRODUCT_VERSION}$\r$\n"
  FileClose $0

  WriteUninstaller "$INSTDIR\installer\Uninstall-GuacWin.exe"
SectionEnd

; Runtime download runs before the Finish page so a fresh installation is ready
; to launch. The writable state goes to %ProgramData%\GuacWin because Program
; Files is read-only for a normal user.
Section "$(SEC_RUNTIME_NAME)" SEC_RUNTIME
  ${If} $SkipRuntime == "1"
    DetailPrint "/SKIP_RUNTIME が指定されたため実行環境の取得を省略します"
    Goto runtime_done
  ${EndIf}

  DetailPrint "設定とデータのフォルダーを準備しています"
  SetShellVarContext all
  CreateDirectory "$APPDATA\GuacWin"
  nsExec::ExecToLog 'icacls "$APPDATA\GuacWin" /grant *S-1-5-32-545:(OI)(CI)M /T /C'
  Pop $0
  SetShellVarContext current

  DetailPrint "実行環境をダウンロードしています (約 250 MB、数分かかります)"
  DetailPrint "Tomcat / JRE / QEMU / guacd アプライアンスを取得します"
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\scripts\fetch-runtime.ps1" -Root "$INSTDIR"'
  Pop $0
  ${If} $0 != 0
    ; Never stop the installation with an error dialog: the finish flow shows a
    ; normal page with the log path and a retry button.
    StrCpy $RuntimeFailed "1"
    DetailPrint "実行環境の取得が完了しませんでした (終了コード $0)。"
    DetailPrint "ログ: $DataDir\GuacWin\logs\fetch-runtime.log"
  ${Else}
    DetailPrint "実行環境の取得が完了しました。"
  ${EndIf}

  runtime_done:
SectionEnd

Section "$(SEC_SHORTCUTS_NAME)" SEC_SHORTCUTS
  ; Older versions created these for the installing user only; remove the
  ; duplicates so the start menu shows one set of entries.
  SetShellVarContext current
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"

  SetShellVarContext all
  CreateDirectory "$SMPROGRAMS\GuacWin"
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_CONSOLE).lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_TRAY).lnk" "$INSTDIR\guacwin-tray.exe" "" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_AUTOSTART).lnk" "$INSTDIR\guacwin-autostart.exe" "" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_OPEN).lnk" "$INSTDIR\guacwin.exe" "open" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_README).lnk" "$INSTDIR\README.md"
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_UNINSTALL).lnk" "$INSTDIR\installer\Uninstall-GuacWin.exe"
SectionEnd

Section "$(SEC_DESKTOP_NAME)" SEC_DESKTOP
  SetShellVarContext all
  CreateShortCut "$DESKTOP\GuacWin.lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
SectionEnd

Section "$(SEC_FIREWALL_NAME)" SEC_FIREWALL
  DetailPrint "Windows ファイアウォールの規則を追加しています"
  nsExec::Exec 'netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)"'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall add rule name="GuacWin (Guacamole HTTP)" dir=in action=allow protocol=TCP localport=38080 profile=private'
  Pop $0
  ${If} $0 != 0
    ; A stopped firewall service or a locked down image must not stop the
    ; installation: the LAN rule is optional.
    DetailPrint "ファイアウォール規則の追加に失敗しました (終了コード $0)。LAN 公開を使う場合だけ必要です。"
  ${EndIf}
SectionEnd

Section /o "$(SEC_SERVICE_NAME)" SEC_SERVICE
  Call InstallGuacWinService
SectionEnd

; ---------------------------------------------------------------------------
; Register the Windows service
;
; Every place that installs the service (this section, the auto-start page and a
; silent install with /START_SERVICE) calls this one function, so there is one
; command line and one log. --root is passed explicitly: the launcher then never
; has to guess its installation folder from its own path, which is what an
; upgrade and a per-user install get wrong.
;
; The output goes to installer\service-install.log because nsExec only shows it
; in the details pane of an interactive run; a person who reports "the service
; could not be registered" can attach the file instead of guessing.
; ---------------------------------------------------------------------------
Function InstallGuacWinService
  DetailPrint "Windows サービス GuacWin を登録しています"
  nsExec::ExecToStack '"$INSTDIR\guacwin.exe" service install --root "$INSTDIR"'
  Pop $0
  Pop $1
  FileOpen $2 "$INSTDIR\installer\service-install.log" w
  FileWrite $2 "$1"
  FileClose $2
  ${If} $0 != 0
    DetailPrint "サービスの登録に失敗しました (終了コード $0)。詳細: $INSTDIR\installer\service-install.log"
    ${IfNot} ${Silent}
      MessageBox MB_ICONEXCLAMATION|MB_OK "$(SERVICE_INSTALL_FAILED)"
    ${EndIf}
    Goto service_done
  ${EndIf}
  ; Start it now: a service that is registered but stopped leaves Guacamole down
  ; until the next boot, which looks like a broken installation.
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" service start'
  Pop $0
  ${If} $0 != 0
    DetailPrint "サービスの開始に失敗しました (終了コード $0)。スタートメニューの GuacWin 自動起動設定から開始できます。"
  ${EndIf}
  service_done:
FunctionEnd

; Applies /CONSOLE_BIND=... for a silent install. The interactive install runs
; the same command from the console exposure page, after the files are in place.
Section "-ApplySilentConsoleBind"
  ${IfNot} ${Silent}
    Goto console_silent_done
  ${EndIf}
  ${If} $ConsoleMode == ""
    Goto console_silent_done
  ${EndIf}
  DetailPrint "管理コンソールの公開範囲を「$ConsoleMode」に設定しています"
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" console-bind $ConsoleMode'
  Pop $0
  ${If} $0 != 0
    DetailPrint "管理コンソールの公開範囲を保存できませんでした (終了コード $0)。"
  ${EndIf}
  console_silent_done:
SectionEnd

; Applies the /NETWORK=... arguments of a silent install. The interactive install
; runs the same command from the network page.
Section "-ApplySilentNetwork"
  Call ApplySilentNetwork
SectionEnd

; Applies the command line form of the auto-start choice for a silent install.
; The interactive install applies it on the autostart page instead.
Section "-ApplySilentAutoStart"
  ${IfNot} ${Silent}
    Goto silent_done
  ${EndIf}
  ${If} $AutoMode == ""
  ${AndIf} $AutoStartService != "1"
    ; A silent upgrade without arguments: put back the service that
    ; StopExistingInstall stopped, so a scheduled or remote upgrade does not
    ; leave Guacamole down until someone logs on.
    ${If} $OldServiceRunning == "1"
      DetailPrint "アップグレード前に動作していた Windows サービス GuacWin を開始します"
      nsExec::ExecToLog '"$INSTDIR\guacwin.exe" service start'
      Pop $0
    ${EndIf}
    Goto silent_done
  ${EndIf}
  ${If} $AutoMode != ""
  ${AndIf} $AutoMode != "keep"
    nsExec::ExecToLog '"$INSTDIR\guacwin.exe" autostart apply --mode $AutoMode --delay $AutoDelay --save --scope all'
    Pop $0
    ${If} $0 != 0
      DetailPrint "自動起動の設定を適用できませんでした (終了コード $0)。"
    ${EndIf}
  ${EndIf}
  ${If} $AutoStartService == "1"
    Call InstallGuacWinService
    ${If} $AutoMode == "before_logon_delayed"
      nsExec::ExecToLog '"$INSTDIR\guacwin.exe" autostart apply --mode before_logon_delayed --delay $AutoDelay --save --scope all'
      Pop $0
    ${EndIf}
  ${EndIf}
  silent_done:
SectionEnd

Section "Uninstall"
  Call un.ResolvePowerShell

  ; -------------------------------------------------------------------------
  ; 1. Stop everything that can lock a file
  ; -------------------------------------------------------------------------
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=$PLUGINSDIR\Stop-GuacWinProcesses.ps1" "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"
  DetailPrint "GuacWin のサービスとプロセスを停止しています"
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$INSTDIR" -RemoveService'
  Pop $0

  ; Belt and braces: these are silent and never show an error dialog.
  nsExec::Exec 'taskkill /IM guacwin.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-tray.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-autostart.exe /F'
  Pop $0
  nsExec::Exec 'sc stop GuacWin'
  Pop $0
  nsExec::Exec 'sc delete GuacWin'
  Pop $0
  Sleep 1200

  ; -------------------------------------------------------------------------
  ; 2. Firewall
  ; -------------------------------------------------------------------------
  nsExec::Exec 'netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)"'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall delete rule name="GuacWin (management console)"'
  Pop $0

  ; -------------------------------------------------------------------------
  ; 3. Shortcuts of every shell context
  ; -------------------------------------------------------------------------
  SetShellVarContext all
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"
  SetShellVarContext current
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"

  ; -------------------------------------------------------------------------
  ; 4. Registry: 64-bit view, the 32-bit view older versions used, HKCU and
  ;    the logon entry the settings or a portable run may have written
  ; -------------------------------------------------------------------------
  SetRegView 64
  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"
  SetRegView 32
  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"
  SetRegView 64
  DeleteRegKey HKCU "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKCU "${PRODUCT_DIR_REGKEY}"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "GuacWin"

  ; -------------------------------------------------------------------------
  ; 5. Files
  ; -------------------------------------------------------------------------
  DetailPrint "インストール先のファイルを削除しています: $INSTDIR"
  RMDir /r "$INSTDIR\runtime"
  RMDir /r "$INSTDIR\assets"
  RMDir /r "$INSTDIR\scripts"
  RMDir /r "$INSTDIR\vm"
  RMDir /r "$INSTDIR\wiki"
  RMDir /r "$INSTDIR\docs"
  RMDir /r "$INSTDIR\config"
  RMDir /r "$INSTDIR\data"
  RMDir /r "$INSTDIR\logs"
  Delete "$INSTDIR\guacwin.exe"
  Delete "$INSTDIR\guacwin-tray.exe"
  Delete "$INSTDIR\guacwin-autostart.exe"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\VERSION"
  Delete "$INSTDIR\CHANGELOG.md"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.md"
  Delete "$INSTDIR\.installed"
  Delete "$INSTDIR\installer\Uninstall-GuacWin.ps1"
  Delete "$INSTDIR\installer\Install-GuacWin.ps1"
  Delete "$INSTDIR\installer\Install.cmd"
  Delete "$INSTDIR\installer\Stop-GuacWinProcesses.ps1"
  Delete "$INSTDIR\installer\Uninstall-GuacWin.exe"
  RMDir "$INSTDIR\installer"

  ; A running QEMU or JVM can hold a file for a moment after it was asked to
  ; quit; retry once before giving up.
  ${If} ${FileExists} "$INSTDIR\runtime\*.*"
    Sleep 1500
    RMDir /r "$INSTDIR\runtime"
  ${EndIf}
  ${If} ${FileExists} "$INSTDIR\installer\*.*"
    Sleep 1000
    RMDir /r "$INSTDIR\installer"
  ${EndIf}
  RMDir "$INSTDIR"

  ; -------------------------------------------------------------------------
  ; 6. Data (%ProgramData%\GuacWin)
  ; -------------------------------------------------------------------------
  SetShellVarContext all
  StrCpy $RemoveData "0"
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/REMOVE_DATA" $R1
  ${IfNot} ${Errors}
    StrCpy $RemoveData "1"
  ${EndIf}

  ${If} $RemoveData == "1"
    RMDir /r "$APPDATA\GuacWin"
    Goto un_data_done
  ${EndIf}
  ${If} ${FileExists} "$APPDATA\GuacWin\*.*"
    ${If} ${Silent}
      ; A silent uninstall keeps the settings unless /REMOVE_DATA is given.
      Goto un_data_done
    ${EndIf}
    MessageBox MB_YESNO|MB_ICONQUESTION "$(UN_DATA_PROMPT)" IDYES un_data_remove IDNO un_data_done
  ${EndIf}
  Goto un_data_done
  un_data_remove:
    RMDir /r "$APPDATA\GuacWin"
  un_data_done:
SectionEnd

; ---------------------------------------------------------------------------
; Section descriptions
; ---------------------------------------------------------------------------
!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_MAIN} "$(SEC_MAIN_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_RUNTIME} "$(SEC_RUNTIME_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SHORTCUTS} "$(SEC_SHORTCUTS_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_DESKTOP} "$(SEC_DESKTOP_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_FIREWALL} "$(SEC_FIREWALL_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SERVICE} "$(SEC_SERVICE_DESC)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; ---------------------------------------------------------------------------
; Management console exposure page
;
; The value is written with the same command the settings page and the command
; line use (guacwin console-bind), after the files are in place. 0.0.0.0 also
; opens the console port in Windows Firewall; a stopped firewall service only
; produces a warning inside that command, so the installation continues.
; ---------------------------------------------------------------------------
Function ConsolePageShow
  ${If} ${Silent}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "$(CONSOLE_PAGE_TITLE)" "$(CONSOLE_PAGE_SUBTITLE)"

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateGroupBox} 0 0 100% 66u "$(CONSOLE_GROUP)"
  Pop $0

  ${NSD_CreateRadioButton} 8u 13u 92% 11u "$(CONSOLE_MODE_KEEP)"
  Pop $RadioConsoleKeep

  ${NSD_CreateRadioButton} 8u 26u 92% 11u "$(CONSOLE_MODE_LOOPBACK)"
  Pop $RadioConsoleLoopback

  ${NSD_CreateRadioButton} 8u 39u 92% 11u "$(CONSOLE_MODE_PROXY)"
  Pop $RadioConsoleProxy

  ${NSD_CreateRadioButton} 8u 52u 92% 11u "$(CONSOLE_MODE_ALL)"
  Pop $RadioConsoleAll

  ; An existing guacwin.json decides the default: an upgrade keeps what the
  ; person chose before, a fresh install starts with the safe loopback mode.
  ${If} ${FileExists} "$DataDir\GuacWin\config\guacwin.json"
    ${NSD_SetState} $RadioConsoleKeep ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $RadioConsoleLoopback ${BST_CHECKED}
  ${EndIf}

  ${NSD_CreateLabel} 0 72u 100% 60u "$(CONSOLE_HINT_ADMIN)"
  Pop $ConsoleHint

  nsDialogs::Show
FunctionEnd

Function ConsolePageLeave
  StrCpy $ConsoleMode ""

  ${NSD_GetState} $RadioConsoleLoopback $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $ConsoleMode "loopback"
  ${EndIf}
  ${NSD_GetState} $RadioConsoleProxy $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $ConsoleMode "loopback_proxy"
  ${EndIf}
  ${NSD_GetState} $RadioConsoleAll $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $ConsoleMode "all"
  ${EndIf}

  ${If} $ConsoleMode == ""
    Return
  ${EndIf}

  DetailPrint "管理コンソールの公開範囲を「$ConsoleMode」に設定しています"
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" console-bind $ConsoleMode'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONEXCLAMATION|MB_OK "$(CONSOLE_APPLY_FAILED)"
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; Network page: standard NAT (QEMU user-mode networking) or a single LAN
; address for the appliance through a TAP adapter.
;
; The page only writes the choice: `guacwin network ...` validates it and saves
; guacwin.json, so the WebUI and the installers always agree.
; ---------------------------------------------------------------------------
Function NetworkPageShow
  ${If} ${Silent}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "$(NET_PAGE_TITLE)" "$(NET_PAGE_SUBTITLE)"

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateGroupBox} 0 0 100% 62u "$(NET_GROUP)"
  Pop $0

  ${NSD_CreateRadioButton} 8u 12u 92% 11u "$(NET_MODE_KEEP)"
  Pop $RadioNetKeep

  ${NSD_CreateRadioButton} 8u 24u 92% 11u "$(NET_MODE_NAT)"
  Pop $RadioNetNAT

  ${NSD_CreateRadioButton} 8u 36u 92% 11u "$(NET_MODE_BRIDGED)"
  Pop $RadioNetBridged

  ; An existing guacwin.json decides the default: an upgrade keeps what the
  ; person chose before, a fresh install starts with NAT.
  ${If} ${FileExists} "$DataDir\GuacWin\config\guacwin.json"
    ${NSD_SetState} $RadioNetKeep ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $RadioNetNAT ${BST_CHECKED}
  ${EndIf}

  ${NSD_CreateLabel} 8u 52u 90% 9u "$(NET_MODE_BRIDGED_HINT)"
  Pop $0

  ${NSD_CreateLabel} 0 68u 100% 10u "$(NET_LABEL_TAP)"
  Pop $0
  ${NSD_CreateText} 0 78u 50% 12u ""
  Pop $NetTap
  ${NSD_CreateButton} 51% 78u 23% 13u "$(NET_TAP_DETECT)"
  Pop $TapDetectBtn
  ${NSD_OnClick} $TapDetectBtn TapDetectAdapter
  ${NSD_CreateButton} 75% 78u 25% 13u "$(NET_TAP_INSTALL)"
  Pop $TapInstallBtn
  ${NSD_OnClick} $TapInstallBtn TapInstallDriver

  ${NSD_CreateCheckBox} 0 94u 100% 11u "$(NET_TAP_AUTO)"
  Pop $NetTapAuto
  ${NSD_SetState} $NetTapAuto ${BST_CHECKED}

  ${NSD_CreateCheckBox} 0 106u 100% 11u "$(NET_LABEL_STATIC)"
  Pop $NetStatic

  ${NSD_CreateLabel} 0 120u 22% 10u "$(NET_LABEL_IP)"
  Pop $0
  ${NSD_CreateText} 22% 120u 26% 12u ""
  Pop $NetIP

  ${NSD_CreateLabel} 50% 120u 20% 10u "$(NET_LABEL_PREFIX)"
  Pop $0
  ${NSD_CreateText} 70% 120u 30% 12u "24"
  Pop $NetPrefix

  ${NSD_CreateLabel} 0 136u 22% 10u "$(NET_LABEL_GATEWAY)"
  Pop $0
  ${NSD_CreateText} 22% 136u 26% 12u ""
  Pop $NetGateway

  ${NSD_CreateLabel} 50% 136u 20% 10u "$(NET_LABEL_DNS)"
  Pop $0
  ${NSD_CreateText} 70% 136u 30% 12u ""
  Pop $NetDNS

  ${NSD_CreateLabel} 0 152u 100% 28u "$(NET_HINT)"
  Pop $NetHint

  nsDialogs::Show
FunctionEnd

Function NetworkPageLeave
  StrCpy $NetMode ""

  ${NSD_GetState} $RadioNetNAT $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $NetMode "nat"
  ${EndIf}
  ${NSD_GetState} $RadioNetBridged $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $NetMode "bridged"
  ${EndIf}

  ${If} $NetMode == ""
    Return
  ${EndIf}

  ${NSD_GetText} $NetTap $1
  ${NSD_GetText} $NetIP $2
  ${NSD_GetText} $NetPrefix $3
  ${NSD_GetText} $NetGateway $4
  ${NSD_GetText} $NetDNS $5
  ${NSD_GetState} $NetStatic $6
  ${NSD_GetState} $NetTapAuto $7

  ${If} $NetMode == "bridged"
    ${If} $1 == ""
      ${If} $7 == ${BST_CHECKED}
        Call TapInstallDriver
        nsExec::ExecToStack '"$INSTDIR\guacwin.exe" network tap-adapters --first --rename'
        Pop $0
        Pop $1
      ${EndIf}
      ${If} $1 == ""
        MessageBox MB_ICONEXCLAMATION|MB_OK "$(NET_NEED_TAP)"
        Abort
      ${EndIf}
    ${EndIf}
    ${If} $6 == ${BST_CHECKED}
      ${If} $2 == ""
        MessageBox MB_ICONEXCLAMATION|MB_OK "$(NET_NEED_IP)"
        Abort
      ${EndIf}
      StrCpy $NetMode "bridged --tap $\"$1$\" --ip-mode static --ip $2 --prefix $3 --gateway $4 --dns $5"
    ${Else}
      StrCpy $NetMode "bridged --tap $\"$1$\" --ip-mode dhcp --gateway $4 --dns $5"
    ${EndIf}
  ${EndIf}

  DetailPrint "$(NET_APPLYING)"
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" network $NetMode'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONEXCLAMATION|MB_OK "$(NET_APPLY_FAILED)"
  ${EndIf}
FunctionEnd

; TAP adapter detection. The command line prints the first connection name,
; so an empty field can be filled with the name QEMU's ifname= needs without
; asking the person to look it up in Windows.
Function TapDetectAdapter
  ; --rename changes a Japanese connection name ("イーサネット 2") to an ASCII
  ; one: QEMU's TAP backend compares the name in the ANSI code page, so a
  ; Japanese name can never match and the appliance would get no network.
  nsExec::ExecToStack '"$INSTDIR\guacwin.exe" network tap-adapters --first --rename'
  Pop $0
  Pop $1
  ${If} $0 == 0
  ${AndIf} $1 != ""
    ${NSD_SetText} $NetTap "$1"
    DetailPrint "$(NET_TAP_FOUND): $1"
  ${Else}
    MessageBox MB_ICONINFORMATION|MB_OK "$(NET_TAP_NONE)"
  ${EndIf}
FunctionEnd

; Installs OpenVPN's official TAP-Windows driver. The installer is already
; elevated; a per-user install gets the UAC prompt from guacwin.exe itself.
Function TapInstallDriver
  DetailPrint "$(NET_TAP_INSTALLING)"
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" network install-tap'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONEXCLAMATION|MB_OK "$(NET_TAP_INSTALL_FAILED)"
    Return
  ${EndIf}
  Call TapDetectAdapter
FunctionEnd

; Silent install: /NETWORK=nat|bridged /TAP=NAME /IP_MODE=dhcp|static /IP=...
; /PREFIX=24 /GATEWAY=... /DNS=...
Function ApplySilentNetwork
  ${IfNot} ${Silent}
    Return
  ${EndIf}
  StrCpy $NetMode ""
  ${GetParameters} $R0
  ${GetOptions} $R0 "/NETWORK=" $R1
  ${If} $R1 == "nat"
    StrCpy $NetMode "nat"
  ${ElseIf} $R1 == "bridged"
    ${GetOptions} $R0 "/TAP=" $R2
    ${If} $R2 == ""
      ; A silent install without /TAP= uses the adapter Windows has, renamed to
      ; an ASCII name when it was created with a Japanese one.
      nsExec::ExecToStack '"$INSTDIR\guacwin.exe" network tap-adapters --first --rename'
      Pop $0
      Pop $R2
    ${EndIf}
    ${GetOptions} $R0 "/IP_MODE=" $R3
    ${GetOptions} $R0 "/IP=" $R4
    ${GetOptions} $R0 "/PREFIX=" $R5
    ${GetOptions} $R0 "/GATEWAY=" $R6
    ${GetOptions} $R0 "/DNS=" $R7
    ${If} $R3 == "static"
      StrCpy $NetMode "bridged --tap $\"$R2$\" --ip-mode static --ip $R4 --prefix $R5 --gateway $R6 --dns $R7"
    ${Else}
      StrCpy $NetMode "bridged --tap $\"$R2$\" --ip-mode dhcp --gateway $R6 --dns $R7"
    ${EndIf}
  ${EndIf}
  ${If} $NetMode == ""
    Return
  ${EndIf}
  DetailPrint "$(NET_APPLYING)"
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" network $NetMode'
  Pop $0
  ${If} $0 != 0
    DetailPrint "$(NET_APPLY_FAILED)"
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; Automatic start and service page
;
; The page shows what Windows currently has and lets the person choose the
; timing in one place. The choice is applied when the page is left, after the
; files are installed, by calling the same command the management console uses
; ("guacwin autostart apply"). That keeps the installer, the console and
; guacwin-autostart.exe on one implementation.
; ---------------------------------------------------------------------------
Function AutoStartPageShow
  ${If} ${Silent}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "$(AUTO_PAGE_TITLE)" "$(AUTO_PAGE_SUBTITLE)"

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateGroupBox} 0 0 100% 74u "$(AUTO_GROUP)"
  Pop $0

  ${NSD_CreateRadioButton} 8u 12u 92% 11u "$(AUTO_MODE_KEEP)"
  Pop $RadioKeep
  ${NSD_SetState} $RadioKeep ${BST_CHECKED}

  ${NSD_CreateRadioButton} 8u 26u 92% 11u "$(AUTO_MODE_NONE)"
  Pop $RadioNone
  ${NSD_CreateRadioButton} 8u 40u 92% 11u "$(AUTO_MODE_SERVICE)"
  Pop $RadioService
  ${NSD_CreateRadioButton} 8u 54u 92% 11u "$(AUTO_MODE_SERVICE_DELAYED)"
  Pop $RadioServiceDelayed
  ${NSD_CreateRadioButton} 8u 68u 92% 11u "$(AUTO_MODE_LOGON)"
  Pop $RadioLogon

  ${NSD_CreateLabel} 8u 80u 30% 11u "$(AUTO_DELAY_LABEL)"
  Pop $0
  ${NSD_CreateComboBox} 40u 78u 22u 60u ""
  Pop $DelayCombo
  ${NSD_CB_AddString} $DelayCombo "0"
  ${NSD_CB_AddString} $DelayCombo "15"
  ${NSD_CB_AddString} $DelayCombo "30"
  ${NSD_CB_AddString} $DelayCombo "60"
  ${NSD_CB_AddString} $DelayCombo "120"
  ${NSD_CB_SelectString} $DelayCombo "30"
  ${NSD_CreateLabel} 68u 80u 32% 20u "$(AUTO_DELAY_HINT)"
  Pop $0

  ${NSD_CreateCheckBox} 0 96u 100% 11u "$(AUTO_START_SERVICE)"
  Pop $ServiceCheck
  ${NSD_SetState} $ServiceCheck ${BST_UNCHECKED}

  ${NSD_CreateLabel} 0 112u 100% 46u "$(AUTO_HINT_ADMIN)"
  Pop $AutoNoteLabel

  nsDialogs::Show
FunctionEnd

Function AutoStartPageLeave
  StrCpy $AutoMode "keep"
  StrCpy $AutoDelay "30"
  StrCpy $AutoStartService "0"

  ${NSD_GetState} $RadioNone $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoMode "none"
  ${EndIf}
  ${NSD_GetState} $RadioService $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoMode "before_logon"
  ${EndIf}
  ${NSD_GetState} $RadioServiceDelayed $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoMode "before_logon_delayed"
  ${EndIf}
  ${NSD_GetState} $RadioLogon $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoMode "after_logon"
  ${EndIf}
  ${NSD_GetState} $ServiceCheck $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoStartService "1"
  ${EndIf}

  ${If} $AutoMode == "after_logon"
    ${NSD_GetText} $DelayCombo $AutoDelay
    StrCpy $0 $AutoDelay
    IntOp $0 $0 + 0
    ${If} ${Errors}
      MessageBox MB_ICONEXCLAMATION|MB_OK "$(AUTO_BAD_DELAY)"
      Abort
    ${EndIf}
    ${If} $0 < 0
    ${OrIf} $0 > 86400
      MessageBox MB_ICONEXCLAMATION|MB_OK "$(AUTO_BAD_DELAY)"
      Abort
    ${EndIf}
    StrCpy $AutoDelay $0
  ${EndIf}

  ${If} $AutoMode != "keep"
    DetailPrint "自動起動を「$AutoMode」に設定しています"
    nsExec::ExecToLog '"$INSTDIR\guacwin.exe" autostart apply --mode $AutoMode --delay $AutoDelay --save --scope all'
    Pop $0
    ${If} $0 != 0
      MessageBox MB_ICONEXCLAMATION|MB_OK "$(AUTO_APPLY_FAILED)"
    ${EndIf}
  ${Else}
    ; An upgrade stopped a running service with the old files. Put it back so
    ; Guacamole is available again without a manual start.
    ${If} $OldServiceRunning == "1"
      DetailPrint "実行中だった Windows サービス GuacWin を開始し直します"
      nsExec::ExecToLog '"$INSTDIR\guacwin.exe" service start'
      Pop $0
    ${EndIf}
  ${EndIf}

  ${If} $AutoStartService == "1"
    DetailPrint "Windows サービス GuacWin を登録して開始しています"
    Call InstallGuacWinService
    ; Registering recreates the service, which resets its start type to
    ; "auto". Put the chosen timing back so "delayed automatic" survives the
    ; combination of that radio button and this checkbox.
    ${If} $AutoMode == "before_logon_delayed"
      DetailPrint "サービスの開始方法を「遅延自動開始」に戻しています"
      nsExec::ExecToLog '"$INSTDIR\guacwin.exe" autostart apply --mode before_logon_delayed --delay $AutoDelay --save --scope all'
      Pop $0
    ${EndIf}
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; Runtime note page (only shown when the automatic download did not finish)
; ---------------------------------------------------------------------------
Function RuntimeNoteShow
  ${If} ${Silent}
    Abort
  ${EndIf}
  ${If} $RuntimeFailed != "1"
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "実行環境の取得" "あとから実行環境を取得できます"

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0 0 100% 34u "実行環境 (Tomcat / JRE / QEMU / guacd) のダウンロードが完了しませんでした。GuacWin 自体はインストール済みです。インターネットに接続した状態で「実行環境の取得を再実行」を押すか、下のコマンドを管理者として実行してください。"
  Pop $NoteLabel

  ${NSD_CreateText} 0 38u 100% 12u "powershell -ExecutionPolicy Bypass -File $\"$INSTDIR\scripts\fetch-runtime.ps1$\" -Root $\"$INSTDIR$\""
  Pop $NoteLabel

  ${NSD_CreateLabel} 0 54u 100% 10u "ログ: $DataDir\GuacWin\logs\fetch-runtime.log"
  Pop $NoteLabel

  ${NSD_CreateButton} 0 68u 62u 14u "実行環境の取得を再実行"
  Pop $NoteRunButton
  ${NSD_OnClick} $NoteRunButton RuntimeNoteRetry

  ${NSD_CreateButton} 66u 68u 40u 14u "ログを開く"
  Pop $NoteLogButton
  ${NSD_OnClick} $NoteLogButton RuntimeNoteOpenLog

  ${NSD_CreateLabel} 0 88u 100% 24u ""
  Pop $NoteStatus

  nsDialogs::Show
FunctionEnd

Function RuntimeNoteLeave
FunctionEnd

Function RuntimeNoteRetry
  EnableWindow $NoteRunButton 0
  GetDlgItem $9 $HWNDPARENT 1
  EnableWindow $9 0
  ${NSD_SetText} $NoteStatus "実行環境を取得しています。数分かかることがあります..."
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\scripts\fetch-runtime.ps1" -Root "$INSTDIR"'
  Pop $0
  ${If} $0 == 0
    ${NSD_SetText} $NoteStatus "完了しました。「次へ」でインストールを終了できます。"
  ${Else}
    ${NSD_SetText} $NoteStatus "まだ完了しませんでした (終了コード $0)。$DataDir\GuacWin\logs\fetch-runtime.log を確認してください。"
  ${EndIf}
  EnableWindow $NoteRunButton 1
  EnableWindow $9 1
FunctionEnd

Function RuntimeNoteOpenLog
  ${If} ${FileExists} "$DataDir\GuacWin\logs\fetch-runtime.log"
    ExecShell "open" "notepad.exe" "$DataDir\GuacWin\logs\fetch-runtime.log"
  ${Else}
    MessageBox MB_OK|MB_ICONINFORMATION "ログはまだありません。実行環境の取得を実行すると作成されます。"
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; Finish page
;
; Two launches are offered here and they are separate on purpose: the management
; console (what most people want after an installation) and guacwin-autostart.exe
; (the window that sets the Windows service and the auto-start timing). MUI's
; finish page can only run one program, so the page is built by hand. The
; checkbox state is read in FinishPageLeave, which runs when the person presses
; the close button, so nothing starts while the page is still open.
; ---------------------------------------------------------------------------
Function FinishPageShow
  ${If} ${Silent}
    Abort
  ${EndIf}

  !insertmacro MUI_HEADER_TEXT "$(FINISH_TITLE)" "$(FINISH_SUBTITLE)"

  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0 0 100% 30u "$(FINISH_TEXT)"
  Pop $0

  ${NSD_CreateCheckBox} 0 34u 100% 12u "$(FINISH_RUN_TEXT)"
  Pop $FinishRunBox
  ${NSD_SetState} $FinishRunBox ${BST_UNCHECKED}

  ${NSD_CreateCheckBox} 0 50u 100% 12u "$(FINISH_AUTOSTART_TEXT)"
  Pop $FinishAutoStartBox
  ${NSD_SetState} $FinishAutoStartBox ${BST_UNCHECKED}

  ${NSD_CreateCheckBox} 0 66u 100% 12u "$(FINISH_README_TEXT)"
  Pop $FinishReadmeBox
  ${NSD_SetState} $FinishReadmeBox ${BST_UNCHECKED}

  ${NSD_CreateLabel} 0 86u 100% 46u "$(FINISH_HINT)"
  Pop $0

  ; A finish page has no "back" step and its only way forward is the close
  ; button, so the wizard buttons are arranged the same way MUI does it.
  GetDlgItem $0 $HWNDPARENT 3
  EnableWindow $0 0
  GetDlgItem $0 $HWNDPARENT 1
  SendMessage $0 ${WM_SETTEXT} 0 "STR:$(^CloseBtn)"

  nsDialogs::Show
FunctionEnd

Function FinishPageLeave
  StrCpy $FinishRun "0"
  StrCpy $FinishAutoStart "0"
  StrCpy $FinishReadme "0"

  ${NSD_GetState} $FinishRunBox $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $FinishRun "1"
  ${EndIf}
  ${NSD_GetState} $FinishAutoStartBox $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $FinishAutoStart "1"
  ${EndIf}
  ${NSD_GetState} $FinishReadmeBox $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $FinishReadme "1"
  ${EndIf}

  ${If} $FinishRun == "1"
    DetailPrint "管理コンソールを起動します"
    Exec '"$INSTDIR\guacwin.exe"'
  ${EndIf}
  ${If} $FinishAutoStart == "1"
    DetailPrint "自動起動設定 (guacwin-autostart.exe) を開きます"
    ; The settings app asks for administrator rights in its own manifest, so it
    ; is started through the shell. Exchanging the value of $0 is not needed:
    ; the installer is already elevated and the child inherits that.
    ExecShell "open" "$INSTDIR\guacwin-autostart.exe"
  ${EndIf}
  ${If} $FinishReadme == "1"
    ExecShell "open" "$INSTDIR\README.md"
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; .onInit
; ---------------------------------------------------------------------------
Function .onInit
  Call ResolvePowerShell

  ; %ProgramData%\GuacWin: $APPDATA with the all-users shell context.
  SetShellVarContext all
  StrCpy $DataDir "$APPDATA"
  SetShellVarContext current

  ; /SKIP_RUNTIME keeps an offline or minimal install short: the runtime can be
  ; fetched later with scripts\fetch-runtime.ps1.
  StrCpy $SkipRuntime "0"
  StrCpy $CleanRuntime "0"
  StrCpy $RuntimeFailed "0"
  StrCpy $AutoMode ""
  StrCpy $AutoDelay "30"
  StrCpy $AutoStartService "0"

  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/SKIP_RUNTIME" $R1
  ${IfNot} ${Errors}
    StrCpy $SkipRuntime "1"
  ${EndIf}
  ClearErrors
  ${GetOptions} $R0 "/CLEAN_RUNTIME" $R1
  ${IfNot} ${Errors}
    StrCpy $CleanRuntime "1"
  ${EndIf}

  ; Silent install: /AUTOSTART=none|service|service-delayed|logon|keep
  ;                 /AUTOSTART_DELAY=seconds  /START_SERVICE
  ClearErrors
  ${GetOptions} $R0 "/AUTOSTART=" $R1
  ${IfNot} ${Errors}
    ${If} $R1 == "none"
      StrCpy $AutoMode "none"
    ${ElseIf} $R1 == "service"
      StrCpy $AutoMode "before_logon"
    ${ElseIf} $R1 == "service-delayed"
      StrCpy $AutoMode "before_logon_delayed"
    ${ElseIf} $R1 == "logon"
      StrCpy $AutoMode "after_logon"
    ${ElseIf} $R1 == "keep"
      StrCpy $AutoMode "keep"
    ${EndIf}
  ${EndIf}
  ClearErrors
  ${GetOptions} $R0 "/AUTOSTART_DELAY=" $R1
  ${IfNot} ${Errors}
    StrCpy $AutoDelay "$R1"
  ${EndIf}
  ClearErrors
  ${GetOptions} $R0 "/START_SERVICE" $R1
  ${IfNot} ${Errors}
    StrCpy $AutoStartService "1"
  ${EndIf}

  ; Silent install: /CONSOLE_BIND=loopback|loopback_proxy|all
  ; (omitted or "keep" leaves an existing guacwin.json alone)
  StrCpy $ConsoleMode ""
  ClearErrors
  ${GetOptions} $R0 "/CONSOLE_BIND=" $R1
  ${IfNot} ${Errors}
    ${If} $R1 == "loopback"
      StrCpy $ConsoleMode "loopback"
    ${ElseIf} $R1 == "loopback_proxy"
      StrCpy $ConsoleMode "loopback_proxy"
    ${ElseIf} $R1 == "all"
      StrCpy $ConsoleMode "all"
    ${EndIf}
  ${EndIf}

  ; Was the service running before the installation? An upgrade stops it, and
  ; the auto-start page starts it again when the choice stays unchanged.
  StrCpy $OldServiceRunning "0"
  nsExec::Exec 'cmd /c sc query GuacWin 2>nul | findstr /C:"RUNNING"'
  Pop $0
  ${If} $0 == 0
    StrCpy $OldServiceRunning "1"
  ${EndIf}

  ; Language selection: every page, the license included, follows the answer.
  !insertmacro MUI_LANGDLL_DISPLAY

  ; Install over the folder of an existing version instead of refusing or
  ; creating a second copy. No dialog: an upgrade is a normal operation.
  Call GetPreviousInstall
FunctionEnd
