; ---------------------------------------------------------------------------
; GuacWin NSIS installer
;
; Build (payload is staged first by scripts/make-dist.sh or
; installer/build-installer.ps1):
;
;   makensis "-DPRODUCT_VERSION=1.0.3" "-DPRODUCT_FILEVERSION=1.0.3.0" installer/guacwin.nsi
;
; Output: dist/GuacWin-Setup-<version>.exe
; ---------------------------------------------------------------------------

Unicode true
SetCompressor /SOLID lzma

; NSIS itself is a 32-bit program, so HKLM\Software would land in WOW6432Node.
; GuacWin is a machine wide 64-bit application, so every write goes to the
; 64-bit view (SetRegView is called inside .onInit, WriteInstallRegistry and
; the uninstall section; the directive is not valid at file scope).
; The build script passes -DPRODUCT_VERSION / -DPRODUCT_FILEVERSION. These
; defaults keep a plain "makensis installer\guacwin.nsi" working.
!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "1.0.3"
!endif
!ifndef PRODUCT_FILEVERSION
  !define PRODUCT_FILEVERSION "1.0.3.0"
!endif

!define PRODUCT_NAME        "GuacWin"
!define PRODUCT_FULL_NAME   "GuacWin - Apache Guacamole for Windows"
!define PRODUCT_PUBLISHER   "GuacWin Project"
!define PRODUCT_WEB_SITE    "https://github.com/hikaproj/guacamole-windows"
!define PRODUCT_DIR_REGKEY  "Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
!define PRODUCT_UNINST_KEY  "Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"

!define MUI_ICON            "..\assets\guacwin.ico"
!define MUI_UNICON          "..\assets\guacwin.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN          "$INSTDIR\guacwin.exe"
!define MUI_FINISHPAGE_RUN_TEXT     "GuacWin の管理コンソールを起動する"
!define MUI_FINISHPAGE_RUN_NOTCHECKED
!define MUI_FINISHPAGE_SHOWREADME   "$INSTDIR\README.md"
!define MUI_FINISHPAGE_SHOWREADME_TEXT "README を開く"
!define MUI_FINISHPAGE_SHOWREADME_NOTCHECKED

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "nsDialogs.nsh"

Name "${PRODUCT_NAME} ${PRODUCT_VERSION}"
OutFile "..\dist\GuacWin-Setup-${PRODUCT_VERSION}.exe"
InstallDir "$PROGRAMFILES64\${PRODUCT_NAME}"
ShowInstDetails show
ShowUnInstDetails show
BrandingText "${PRODUCT_NAME} - Windows native Apache Guacamole runner"
RequestExecutionLevel admin

Var SkipRuntime
Var RuntimeFailed
Var OldRoot
Var RemoveData
Var NoteLabel

VIProductVersion "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "ProductName"     "${PRODUCT_NAME}"
VIAddVersionKey /LANG=0 "CompanyName"     "${PRODUCT_PUBLISHER}"
VIAddVersionKey /LANG=0 "FileDescription" "GuacWin installer (Apache Guacamole for Windows)"
VIAddVersionKey /LANG=0 "FileVersion"     "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "LegalCopyright"  "Apache License 2.0"
VIAddVersionKey /LANG=0 "OriginalFilename" "GuacWin-Setup-${PRODUCT_VERSION}.exe"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\LICENSE"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
Page custom RuntimeNoteShow RuntimeNoteLeave
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "English"

; ---------------------------------------------------------------------------
; Helpers
; ---------------------------------------------------------------------------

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

; Stop the console, the tray, the service, QEMU and the JRE of an earlier
; installation so their files can be replaced or deleted.
Function StopExistingInstall
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=$PLUGINSDIR\Stop-GuacWinProcesses.ps1" "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"
  ${If} $OldRoot != ""
  ${AndIf} $OldRoot != $INSTDIR
    nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$OldRoot"'
    Pop $0
  ${EndIf}
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$INSTDIR"'
  Pop $0
  Sleep 600
FunctionEnd

; ---------------------------------------------------------------------------
; Sections
; ---------------------------------------------------------------------------
Section "GuacWin 本体 (必須)" SEC_MAIN
  SectionIn RO

  ; An upgrade has to stop the old copy before its files are overwritten.
  Call StopExistingInstall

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

  SetOutPath "$INSTDIR\scripts"
  File "..\dist\payload\scripts\fetch-runtime.ps1"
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
Section "実行環境を取得 (Tomcat / JRE / QEMU / guacd)" SEC_RUNTIME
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
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\scripts\fetch-runtime.ps1" -Root "$INSTDIR"'
  Pop $0
  ${If} $0 != 0
    ; Never stop the installation with an error dialog: the finish flow shows a
    ; normal page with the exact command to run later.
    StrCpy $RuntimeFailed "1"
    DetailPrint "実行環境の取得が完了しませんでした (終了コード $0)。"
    DetailPrint "セットアップの最後に、あとから取得する手順を表示します。"
  ${Else}
    DetailPrint "実行環境の取得が完了しました。"
  ${EndIf}

  runtime_done:
SectionEnd

Section "スタートメニューのショートカット" SEC_SHORTCUTS
  ; Older versions created these for the installing user only; remove the
  ; duplicates so the start menu shows one set of entries.
  SetShellVarContext current
  Delete "$SMPROGRAMS\GuacWin\*.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"

  SetShellVarContext all
  CreateDirectory "$SMPROGRAMS\GuacWin"
  CreateShortCut "$SMPROGRAMS\GuacWin\GuacWin 管理コンソール.lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\GuacWin トレイ.lnk" "$INSTDIR\guacwin-tray.exe" "" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\Guacamole を開く.lnk" "$INSTDIR\guacwin.exe" "open" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\README.lnk" "$INSTDIR\README.md"
  CreateShortCut "$SMPROGRAMS\GuacWin\アンインストール.lnk" "$INSTDIR\installer\Uninstall-GuacWin.exe"
SectionEnd

Section "デスクトップにショートカット" SEC_DESKTOP
  SetShellVarContext all
  CreateShortCut "$DESKTOP\GuacWin.lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
SectionEnd

Section "Windows ファイアウォール規則を追加 (LAN 公開時)" SEC_FIREWALL
  DetailPrint "Windows ファイアウォールの規則を追加しています"
  nsExec::Exec 'netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)"'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall add rule name="GuacWin (Guacamole HTTP)" dir=in action=allow protocol=TCP localport=38080 profile=private'
  Pop $0
  ${If} $0 != 0
    DetailPrint "ファイアウォール規則の追加に失敗しました (終了コード $0)"
  ${EndIf}
SectionEnd

Section "Windows サービスとして登録" SEC_SERVICE
  DetailPrint "Windows サービス GuacWin を登録しています"
  nsExec::Exec '"$INSTDIR\guacwin.exe" service install'
  Pop $0
  ${If} $0 != 0
    DetailPrint "サービスの登録に失敗しました (終了コード $0)。管理者として実行しているか確認してください。"
  ${EndIf}
SectionEnd

Section "ログオン時に自動起動" SEC_STARTUP
  SetShellVarContext all
  CreateShortCut "$SMSTARTUP\GuacWin.lnk" "$INSTDIR\guacwin-tray.exe" "" "$INSTDIR\assets\guacwin.ico" 0
SectionEnd

Section "Uninstall"
  ; -------------------------------------------------------------------------
  ; 1. Stop everything that can lock a file
  ; -------------------------------------------------------------------------
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=$PLUGINSDIR\Stop-GuacWinProcesses.ps1" "..\dist\payload\installer\Stop-GuacWinProcesses.ps1"
  DetailPrint "GuacWin のサービスとプロセスを停止しています"
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\Stop-GuacWinProcesses.ps1" -Root "$INSTDIR" -RemoveService'
  Pop $0

  ; Belt and braces: these are silent and never show an error dialog.
  nsExec::Exec 'taskkill /IM guacwin.exe /F'
  Pop $0
  nsExec::Exec 'taskkill /IM guacwin-tray.exe /F'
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
  ; 4. Registry: 64-bit view, the 32-bit view older versions used, and HKCU
  ; -------------------------------------------------------------------------
  SetRegView 64
  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"
  SetRegView 32
  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"
  SetRegView 64
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
  DeleteRegKey HKLM "Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"

  ; -------------------------------------------------------------------------
  ; 5. Files
  ; -------------------------------------------------------------------------
  DetailPrint "インストール先のファイルを削除しています: $INSTDIR"
  RMDir /r "$INSTDIR\runtime"
  RMDir /r "$INSTDIR\assets"
  RMDir /r "$INSTDIR\scripts"
  RMDir /r "$INSTDIR\vm"
  RMDir /r "$INSTDIR\wiki"
  RMDir /r "$INSTDIR\config"
  RMDir /r "$INSTDIR\data"
  RMDir /r "$INSTDIR\logs"
  Delete "$INSTDIR\guacwin.exe"
  Delete "$INSTDIR\guacwin-tray.exe"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\VERSION"
  Delete "$INSTDIR\CHANGELOG.md"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.md"
  Delete "$INSTDIR\.installed"
  Delete "$INSTDIR\installer\Uninstall-GuacWin.ps1"
  Delete "$INSTDIR\installer\Install-GuacWin.ps1"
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
    MessageBox MB_YESNO|MB_ICONQUESTION "設定とダウンロード済みの実行環境 (%ProgramData%\GuacWin) も削除しますか?$\r$\n削除しない場合は設定が残るため、再インストール時に再利用できます。" IDYES un_data_remove IDNO un_data_done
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
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_MAIN} "GuacWin の実行ファイル、アイコン、ドキュメントを Program Files に配置します。既存のバージョンがある場合は、そのフォルダーへ上書きします。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_RUNTIME} "Tomcat、JRE、QEMU、guacamole.war、guacd アプライアンスをインストール先の runtime フォルダーへ取得します。約 250 MB をダウンロードします。オフラインでインストールする場合は /SKIP_RUNTIME を付けて実行してください。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SHORTCUTS} "すべてのユーザーのスタートメニューに GuacWin のショートカットを作成します。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_DESKTOP} "すべてのユーザーのデスクトップに GuacWin のショートカットを作成します。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_FIREWALL} "Tomcat のポート 38080 をプライベートネットワークに開放します。LAN の他の端末から Guacamole を使う場合のみ必要です。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SERVICE} "Windows のサービスとして登録し、ログオンしていなくても動作するようにします。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_STARTUP} "ログオン時に通知領域へ常駐します。"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; ---------------------------------------------------------------------------
; Runtime note page (only shown when the download did not finish)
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

  ${NSD_CreateLabel} 0 0 100% 46u "実行環境 (Tomcat / JRE / QEMU / guacd) のダウンロードが完了しませんでした。$\r$\nGuacWin 自体はインストール済みです。ネットワークに接続した状態で、次のコマンドを管理者として 1 回実行すると取得できます。"
  Pop $NoteLabel

  ${NSD_CreateText} 0 50u 100% 14u "powershell -ExecutionPolicy Bypass -File $\"$INSTDIR\scripts\fetch-runtime.ps1$\" -Root $\"$INSTDIR$\""
  Pop $NoteLabel

  ${NSD_CreateLabel} 0 68u 100% 30u "スタートメニューの「GuacWin 管理コンソール」からも状態を確認できます。プロキシが必要な環境では、先に netsh winhttp set proxy を設定してください。"
  Pop $NoteLabel

  nsDialogs::Show
FunctionEnd

Function RuntimeNoteLeave
FunctionEnd

; ---------------------------------------------------------------------------
; .onInit
; ---------------------------------------------------------------------------
Function .onInit
  SetRegView 64

  ; /SKIP_RUNTIME keeps an offline or minimal install short: the runtime can be
  ; fetched later with scripts\fetch-runtime.ps1.
  StrCpy $SkipRuntime "0"
  StrCpy $RuntimeFailed "0"
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/SKIP_RUNTIME" $R1
  ${IfNot} ${Errors}
    StrCpy $SkipRuntime "1"
  ${EndIf}

  ; Install over the folder of an existing version instead of refusing or
  ; creating a second copy. No dialog: an upgrade is a normal operation.
  SetRegView 64
  StrCpy $OldRoot ""
  ReadRegStr $0 HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation"
  ${If} $0 == ""
    SetRegView 32
    ReadRegStr $0 HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation"
    SetRegView 64
  ${EndIf}
  ${If} $0 != ""
    StrCpy $OldRoot "$0"
    ${If} ${FileExists} "$0\guacwin.exe"
      StrCpy $INSTDIR "$0"
    ${EndIf}
  ${EndIf}
FunctionEnd
