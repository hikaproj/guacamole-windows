; ---------------------------------------------------------------------------
; GuacWin NSIS installer (per user, no administrator rights)
;
; Build (the payload is staged first by scripts/make-dist.sh or
; installer/build-installer.ps1):
;
;   makensis "-DPRODUCT_VERSION=1.1.7" "-DPRODUCT_FILEVERSION=1.1.7.0" installer/guacwin-user.nsi
;
; Output: dist/GuacWin-Setup-User-<version>.exe
;
; This edition never asks for UAC:
;   program files  %LOCALAPPDATA%\Programs\GuacWin
;   settings/data  %LOCALAPPDATA%\GuacWin   (marker .userinstall)
;   registry       HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin
;   autostart      HKCU\...\Run (logon entry only)
;
; The Windows service and the firewall rule need administrator rights, so this
; edition does not offer them; the management console and the settings page say
; so when the service is not available.
; ---------------------------------------------------------------------------

Unicode true
SetCompressor /SOLID lzma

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
!define PRODUCT_UNINST_KEY  "Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"
!define PRODUCT_RUN_KEY     "Software\Microsoft\Windows\CurrentVersion\Run"

!define MUI_ICON            "..\assets\guacwin.ico"
!define MUI_UNICON          "..\assets\guacwin.ico"
!define MUI_ABORTWARNING
!define MUI_LANGDLL_ALLLANGUAGES

; The finish page is a custom page (FinishPageShow below) instead of
; MUI_PAGE_FINISH: MUI only offers one "run something" checkbox, and this
; installer needs two - the management console and guacwin-autostart.exe.

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "WordFunc.nsh"
!include "nsDialogs.nsh"
!include "lang\strings.nsh"

Name "${PRODUCT_NAME} ${PRODUCT_VERSION} (user)"
OutFile "..\dist\GuacWin-Setup-User-${PRODUCT_VERSION}.exe"
InstallDir "$LOCALAPPDATA\Programs\${PRODUCT_NAME}"
ShowInstDetails show
ShowUnInstDetails show
BrandingText "${PRODUCT_NAME} - ${PRODUCT_PUBLISHER}"
RequestExecutionLevel user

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
Var AutoMode
Var AutoDelay
Var RadioKeep
Var RadioNone
Var RadioLogon
Var DelayCombo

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
VIAddVersionKey /LANG=0 "FileDescription" "GuacWin user installer (Apache Guacamole for Windows)"
VIAddVersionKey /LANG=0 "FileVersion"     "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "LegalCopyright"  "Copyright (c) 2026 Hikaproj"
VIAddVersionKey /LANG=0 "OriginalFilename" "GuacWin-Setup-User-${PRODUCT_VERSION}.exe"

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

; PowerShell: the user edition runs the 64-bit PowerShell when possible so the
; runtime download sees the real Program Files and registry. No elevation is
; involved; Sysnative is only a path under WOW64.
!macro ResolvePowerShellBody
  StrCpy $PowerShellExe "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe"
  ${If} ${FileExists} "$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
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

; Strip the trailing CR/LF of a VERSION file read with FileRead.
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

; Does $R0 look like a user installation folder? Result in $R1 (1/0).
Function TestGuacWinRoot
  StrCpy $R1 "0"
  ${If} $R0 == ""
    Return
  ${EndIf}
  ${If} ${FileExists} "$R0\guacwin.exe"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\guacwin-tray.exe"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\.userinstall"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\scripts\fetch-runtime.ps1"
    StrCpy $R1 "1"
  ${ElseIf} ${FileExists} "$R0\runtime\*.*"
    StrCpy $R1 "1"
  ${EndIf}
FunctionEnd

; A user installation is only ever recorded in HKCU. A machine wide copy in
; Program Files is left alone: this edition lives beside it, in the profile.
Function GetPreviousInstall
  StrCpy $OldRoot ""
  StrCpy $PrevVersion ""
  StrCpy $PrevMode "none"

  ReadRegStr $0 HKCU "${PRODUCT_UNINST_KEY}" "InstallLocation"
  ReadRegStr $1 HKCU "${PRODUCT_UNINST_KEY}" "DisplayVersion"
  ${If} $0 != ""
    StrCpy $OldRoot "$0"
    StrCpy $PrevVersion "$1"
  ${EndIf}

  ${If} $OldRoot == ""
  ${AndIf} ${FileExists} "$LOCALAPPDATA\Programs\GuacWin\guacwin.exe"
    StrCpy $OldRoot "$LOCALAPPDATA\Programs\GuacWin"
  ${EndIf}

  ${If} $OldRoot != ""
    StrLen $0 "$OldRoot"
    ${If} $0 < 4
      StrCpy $OldRoot ""
    ${EndIf}
  ${EndIf}
  ${If} $OldRoot != ""
    StrCpy $R0 "$OldRoot"
    Call TestGuacWinRoot
    ${If} $R1 != "1"
      StrCpy $OldRoot ""
    ${EndIf}
  ${EndIf}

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
    ${If} $INSTDIR == "$LOCALAPPDATA\Programs\GuacWin"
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

; Stop the console, the tray, QEMU and the JRE of an earlier copy so their
; files can be replaced. The user edition has no service.
Function StopExistingProcesses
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

; Remove an older or equal user installation, keeping runtime\ and the data
; folder. Root comes in $R0.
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
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$R0"'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-tray.exe /F'
  Pop $0
  Sleep 1000

  SetShellVarContext current
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"

  DeleteRegKey HKCU "${PRODUCT_UNINST_KEY}"
  DeleteRegValue HKCU "${PRODUCT_RUN_KEY}" "GuacWin"

  RMDir /r "$R0\assets"
  RMDir /r "$R0\scripts"
  RMDir /r "$R0\vm"
  RMDir /r "$R0\wiki"
  RMDir /r "$R0\config"
  RMDir /r "$R0\data"
  RMDir /r "$R0\logs"
  Delete "$R0\guacwin.exe"
  Delete "$R0\guacwin-tray.exe"
  Delete "$R0\README.md"
  Delete "$R0\LICENSE"
  Delete "$R0\VERSION"
  Delete "$R0\CHANGELOG.md"
  Delete "$R0\THIRD-PARTY-NOTICES.md"
  Delete "$R0\.userinstall"
  Delete "$R0\installer\Uninstall-GuacWin.exe"
  Delete "$R0\installer\Stop-GuacWinProcesses.ps1"
  Delete "$R0\installer\Uninstall-GuacWin.ps1"
  RMDir "$R0\installer"
  DetailPrint "既存のインストールを整理しました (runtime と設定は残しています)"
FunctionEnd

; ---------------------------------------------------------------------------
; Sections
; ---------------------------------------------------------------------------
Section "$(SEC_MAIN_NAME)" SEC_MAIN
  SectionIn RO

  ${If} $PrevMode == "reinstall"
    Call CleanupPreviousInstall
  ${Else}
    Call StopExistingProcesses
  ${EndIf}

  ${If} $CleanRuntime == "1"
    DetailPrint "runtime を削除して取得し直します"
    RMDir /r "$INSTDIR\runtime"
  ${EndIf}

  SetOutPath "$INSTDIR"
  SetOverwrite on

  File "..\dist\payload\guacwin.exe"
  File "..\dist\payload\guacwin-tray.exe"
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
  File "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"

  SetOutPath "$INSTDIR\wiki"
  File /r "..\dist\payload\wiki\*.*"

  ; Add/Remove Programs entry of this account only.
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "DisplayName"     "${PRODUCT_FULL_NAME}"
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "DisplayVersion"  "${PRODUCT_VERSION}"
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "Publisher"       "${PRODUCT_PUBLISHER}"
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "URLInfoAbout"    "${PRODUCT_WEB_SITE}"
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "DisplayIcon"     "$INSTDIR\assets\guacwin.ico"
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "UninstallString"      "$\"$INSTDIR\installer\Uninstall-GuacWin.exe$\""
  WriteRegStr HKCU "${PRODUCT_UNINST_KEY}" "QuietUninstallString" "$\"$INSTDIR\installer\Uninstall-GuacWin.exe$\" /S"
  WriteRegDWORD HKCU "${PRODUCT_UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${PRODUCT_UNINST_KEY}" "NoRepair" 1

  ; Marker read by guacwin.exe and fetch-runtime.ps1: this copy keeps its
  ; writable state in %LOCALAPPDATA%\GuacWin and never touches ProgramData.
  FileOpen $0 "$INSTDIR\.userinstall" w
  FileWrite $0 "GuacWin ${PRODUCT_VERSION} (user)$\r$\n"
  FileClose $0

  WriteUninstaller "$INSTDIR\installer\Uninstall-GuacWin.exe"
SectionEnd

Section "$(SEC_RUNTIME_NAME)" SEC_RUNTIME
  ${If} $SkipRuntime == "1"
    DetailPrint "/SKIP_RUNTIME が指定されたため実行環境の取得を省略します"
    Goto runtime_done
  ${EndIf}

  DetailPrint "実行環境をダウンロードしています (約 250 MB、数分かかります)"
  DetailPrint "Tomcat / JRE / QEMU / guacd アプライアンスを取得します"
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\scripts\fetch-runtime.ps1" -Root "$INSTDIR"'
  Pop $0
  ${If} $0 != 0
    StrCpy $RuntimeFailed "1"
    DetailPrint "実行環境の取得が完了しませんでした (終了コード $0)。"
    DetailPrint "ログ: $LOCALAPPDATA\GuacWin\logs\fetch-runtime.log"
  ${Else}
    DetailPrint "実行環境の取得が完了しました。"
  ${EndIf}

  runtime_done:
SectionEnd

Section "$(SEC_SHORTCUTS_NAME)" SEC_SHORTCUTS
  SetShellVarContext current
  CreateDirectory "$SMPROGRAMS\GuacWin"
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_CONSOLE).lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_TRAY).lnk" "$INSTDIR\guacwin-tray.exe" "" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_OPEN).lnk" "$INSTDIR\guacwin.exe" "open" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_README).lnk" "$INSTDIR\README.md"
  CreateShortCut "$SMPROGRAMS\GuacWin\$(SHORTCUT_UNINSTALL).lnk" "$INSTDIR\installer\Uninstall-GuacWin.exe"
SectionEnd

Section "$(SEC_DESKTOP_NAME)" SEC_DESKTOP
  SetShellVarContext current
  CreateShortCut "$DESKTOP\GuacWin.lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
SectionEnd

; Silent install: /CONSOLE_BIND=loopback|loopback_proxy|all
; (omitted or unknown leaves an existing guacwin.json alone)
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

; Silent install: /AUTOSTART=none|logon|keep /AUTOSTART_DELAY=seconds
Section "-ApplySilentAutoStart"
  ${IfNot} ${Silent}
    Goto silent_done
  ${EndIf}
  ${If} $AutoMode == ""
  ${OrIf} $AutoMode == "keep"
    Goto silent_done
  ${EndIf}
  nsExec::ExecToLog '"$INSTDIR\guacwin.exe" autostart apply --mode $AutoMode --delay $AutoDelay --save --scope user'
  Pop $0
  ${If} $0 != 0
    DetailPrint "自動起動の設定を適用できませんでした (終了コード $0)。"
  ${EndIf}
  silent_done:
SectionEnd

Section "Uninstall"
  Call un.ResolvePowerShell

  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=$PLUGINSDIR\Stop-GuacWinProcesses.ps1" "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"
  DetailPrint "GuacWin のプロセスを停止しています"
  nsExec::ExecToLog '"$PowerShellExe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$INSTDIR"'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-tray.exe /F'
  Pop $0
  Sleep 1000

  SetShellVarContext current
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"

  DeleteRegKey HKCU "${PRODUCT_UNINST_KEY}"
  DeleteRegValue HKCU "${PRODUCT_RUN_KEY}" "GuacWin"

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
  Delete "$INSTDIR\.userinstall"
  Delete "$INSTDIR\installer\Uninstall-GuacWin.exe"
  Delete "$INSTDIR\installer\Stop-GuacWinProcesses.ps1"
  RMDir "$INSTDIR\installer"

  ${If} ${FileExists} "$INSTDIR\runtime\*.*"
    Sleep 1500
    RMDir /r "$INSTDIR\runtime"
  ${EndIf}
  ${If} ${FileExists} "$INSTDIR\installer\*.*"
    Sleep 1000
    RMDir /r "$INSTDIR\installer"
  ${EndIf}
  RMDir "$INSTDIR"
  ; Programs\GuacWin may be the last folder in Programs; only remove it when
  ; it is empty (RMDir does exactly that).
  RMDir "$LOCALAPPDATA\Programs"

  ; Data folder of this user.
  StrCpy $RemoveData "0"
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/REMOVE_DATA" $R1
  ${IfNot} ${Errors}
    StrCpy $RemoveData "1"
  ${EndIf}
  ${If} $RemoveData == "1"
    RMDir /r "$LOCALAPPDATA\GuacWin"
    Goto un_data_done
  ${EndIf}
  ${If} ${FileExists} "$LOCALAPPDATA\GuacWin\*.*"
    ${If} ${Silent}
      Goto un_data_done
    ${EndIf}
    MessageBox MB_YESNO|MB_ICONQUESTION "$(UN_DATA_PROMPT_USER)" IDYES un_data_remove IDNO un_data_done
  ${EndIf}
  Goto un_data_done
  un_data_remove:
    RMDir /r "$LOCALAPPDATA\GuacWin"
  un_data_done:
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_MAIN} "$(SEC_MAIN_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_RUNTIME} "$(SEC_RUNTIME_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SHORTCUTS} "$(SEC_SHORTCUTS_DESC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_DESKTOP} "$(SEC_DESKTOP_DESC)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; ---------------------------------------------------------------------------
; Management console exposure page
;
; The per-user edition can change where the console listens, but it cannot add
; a firewall rule (that needs administrator rights), so the page says so.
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

  ${If} ${FileExists} "$LOCALAPPDATA\GuacWin\config\guacwin.json"
    ${NSD_SetState} $RadioConsoleKeep ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $RadioConsoleLoopback ${BST_CHECKED}
  ${EndIf}

  ${NSD_CreateLabel} 0 72u 100% 60u "$(CONSOLE_HINT_USER)"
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
  ${If} ${FileExists} "$LOCALAPPDATA\GuacWin\config\guacwin.json"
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
; Automatic start page: only what this edition can do without UAC.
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

  ${NSD_CreateGroupBox} 0 0 100% 52u "$(AUTO_GROUP)"
  Pop $0

  ${NSD_CreateRadioButton} 8u 12u 92% 11u "$(AUTO_MODE_KEEP)"
  Pop $RadioKeep
  ${NSD_SetState} $RadioKeep ${BST_CHECKED}

  ${NSD_CreateRadioButton} 8u 26u 92% 11u "$(AUTO_MODE_NONE)"
  Pop $RadioNone
  ${NSD_CreateRadioButton} 8u 40u 92% 11u "$(AUTO_MODE_LOGON)"
  Pop $RadioLogon

  ${NSD_CreateLabel} 8u 58u 30% 11u "$(AUTO_DELAY_LABEL)"
  Pop $0
  ${NSD_CreateComboBox} 40u 56u 22u 60u ""
  Pop $DelayCombo
  ${NSD_CB_AddString} $DelayCombo "0"
  ${NSD_CB_AddString} $DelayCombo "15"
  ${NSD_CB_AddString} $DelayCombo "30"
  ${NSD_CB_AddString} $DelayCombo "60"
  ${NSD_CB_AddString} $DelayCombo "120"
  ${NSD_CB_SelectString} $DelayCombo "30"
  ${NSD_CreateLabel} 68u 58u 32% 20u "$(AUTO_DELAY_HINT)"
  Pop $0

  ${NSD_CreateLabel} 0 78u 100% 60u "$(AUTO_HINT_USER)"
  Pop $0

  nsDialogs::Show
FunctionEnd

Function AutoStartPageLeave
  StrCpy $AutoMode "keep"
  StrCpy $AutoDelay "30"

  ${NSD_GetState} $RadioNone $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoMode "none"
  ${EndIf}
  ${NSD_GetState} $RadioLogon $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $AutoMode "after_logon"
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
    nsExec::ExecToLog '"$INSTDIR\guacwin.exe" autostart apply --mode $AutoMode --delay $AutoDelay --save --scope user'
    Pop $0
    ${If} $0 != 0
      MessageBox MB_ICONEXCLAMATION|MB_OK "$(AUTO_APPLY_FAILED)"
    ${EndIf}
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; Runtime note page (only when the automatic download did not finish)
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

  ${NSD_CreateLabel} 0 0 100% 34u "実行環境 (Tomcat / JRE / QEMU / guacd) のダウンロードが完了しませんでした。GuacWin 自体はインストール済みです。インターネットに接続した状態で「実行環境の取得を再実行」を押してください。"
  Pop $NoteLabel

  ${NSD_CreateText} 0 38u 100% 12u "powershell -ExecutionPolicy Bypass -File $\"$INSTDIR\scripts\fetch-runtime.ps1$\" -Root $\"$INSTDIR$\""
  Pop $NoteLabel

  ${NSD_CreateLabel} 0 54u 100% 10u "ログ: $LOCALAPPDATA\GuacWin\logs\fetch-runtime.log"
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
    ${NSD_SetText} $NoteStatus "まだ完了しませんでした (終了コード $0)。$LOCALAPPDATA\GuacWin\logs\fetch-runtime.log を確認してください。"
  ${EndIf}
  EnableWindow $NoteRunButton 1
  EnableWindow $9 1
FunctionEnd

Function RuntimeNoteOpenLog
  ${If} ${FileExists} "$LOCALAPPDATA\GuacWin\logs\fetch-runtime.log"
    ExecShell "open" "notepad.exe" "$LOCALAPPDATA\GuacWin\logs\fetch-runtime.log"
  ${Else}
    MessageBox MB_OK|MB_ICONINFORMATION "ログはまだありません。実行環境の取得を実行すると作成されます。"
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------------------
; Finish page
;
; Same page as the machine wide installer: the management console and
; guacwin-autostart.exe are separate checkboxes, so the person can open the
; auto-start settings right away (the settings app asks for administrator rights
; itself when it has to change the Windows service).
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

  ${NSD_CreateLabel} 0 86u 100% 46u "管理コンソールは http://127.0.0.1:38180/ で開けます。この版は管理者権限なしで動作します (ログオン前の自動起動だけは管理者として設定します)。"
  Pop $0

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
    ExecShell "open" "$INSTDIR\guacwin-autostart.exe"
  ${EndIf}
  ${If} $FinishReadme == "1"
    ExecShell "open" "$INSTDIR\README.md"
  ${EndIf}
FunctionEnd

Function .onInit
  Call ResolvePowerShell

  StrCpy $SkipRuntime "0"
  StrCpy $CleanRuntime "0"
  StrCpy $RuntimeFailed "0"
  StrCpy $AutoMode ""
  StrCpy $AutoDelay "30"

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

  ClearErrors
  ${GetOptions} $R0 "/AUTOSTART=" $R1
  ${IfNot} ${Errors}
    ${If} $R1 == "none"
      StrCpy $AutoMode "none"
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

  ; Silent install: /CONSOLE_BIND=loopback|loopback_proxy|all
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

  !insertmacro MUI_LANGDLL_DISPLAY

  Call GetPreviousInstall
FunctionEnd
