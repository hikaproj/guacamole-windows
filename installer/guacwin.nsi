; ---------------------------------------------------------------------------
; GuacWin NSIS installer
;
; Build (payload is staged first by scripts/make-dist.sh or
; installer/build-installer.ps1):
;
;   makensis installer/guacwin.nsi
;
; Output: dist/GuacWin-Setup.exe
; ---------------------------------------------------------------------------

Unicode true
SetCompressor /SOLID lzma

; The build script passes -DPRODUCT_VERSION / -DPRODUCT_FILEVERSION. These
; defaults keep a plain "makensis installer\guacwin.nsi" working.
!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "1.0.0"
!endif
!ifndef PRODUCT_FILEVERSION
  !define PRODUCT_FILEVERSION "1.0.0.0"
!endif

!define PRODUCT_NAME        "GuacWin"
!define PRODUCT_PUBLISHER   "GuacWin Project"
!define PRODUCT_WEB_SITE    "https://github.com/hikaproj/guacamole-windows"
!define PRODUCT_DIR_REGKEY  "Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
!define PRODUCT_UNINST_KEY  "Software\Microsoft\Windows\CurrentVersion\Uninstall\${PRODUCT_NAME}"
!define PRODUCT_UNINST_ROOT HKLM

!define MUI_ICON            "..\assets\guacwin.ico"
!define MUI_UNICON          "..\assets\guacwin.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN          "$INSTDIR\guacwin.exe"
!define MUI_FINISHPAGE_RUN_TEXT     "GuacWin の管理コンソールを起動する"
!define MUI_FINISHPAGE_SHOWREADME   "$INSTDIR\README.md"
!define MUI_FINISHPAGE_SHOWREADME_TEXT "README を開く"
!define MUI_FINISHPAGE_SHOWREADME_NOTCHECKED

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

Name "${PRODUCT_NAME} ${PRODUCT_VERSION}"
OutFile "..\dist\GuacWin-Setup.exe"
InstallDir "$PROGRAMFILES64\${PRODUCT_NAME}"
InstallDirRegKey HKLM "${PRODUCT_DIR_REGKEY}" ""
ShowInstDetails show
ShowUnInstDetails show
BrandingText "${PRODUCT_NAME} - Windows native Apache Guacamole runner"
RequestExecutionLevel admin

Var SkipRuntime

VIProductVersion "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "ProductName"     "${PRODUCT_NAME}"
VIAddVersionKey /LANG=0 "CompanyName"     "${PRODUCT_PUBLISHER}"
VIAddVersionKey /LANG=0 "FileDescription" "GuacWin installer (Apache Guacamole for Windows)"
VIAddVersionKey /LANG=0 "FileVersion"     "${PRODUCT_FILEVERSION}"
VIAddVersionKey /LANG=0 "LegalCopyright"  "Apache License 2.0"
VIAddVersionKey /LANG=0 "OriginalFilename" "GuacWin-Setup.exe"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\LICENSE"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "English"

; ---------------------------------------------------------------------------
; Sections
; ---------------------------------------------------------------------------
Section "GuacWin 本体 (必須)" SEC_MAIN
  SectionIn RO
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

  SetOutPath "$INSTDIR\wiki"
  File /r "..\dist\payload\wiki\*.*"

  ; Configuration and the downloaded runtime are created by GuacWin on first
  ; start below %ProgramData%\GuacWin (Program Files is read-only).

  ; Registry: App Paths + Add/Remove Programs
  WriteRegStr HKLM "${PRODUCT_DIR_REGKEY}" "" "$INSTDIR\guacwin.exe"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "DisplayName"     "${PRODUCT_NAME} - Apache Guacamole for Windows"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "DisplayVersion"  "${PRODUCT_VERSION}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "Publisher"       "${PRODUCT_PUBLISHER}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "URLInfoAbout"    "${PRODUCT_WEB_SITE}"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "DisplayIcon"     "$INSTDIR\assets\guacwin.ico"
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "UninstallString" "$\"$INSTDIR\installer\Uninstall-GuacWin.ps1$\""
  WriteRegStr HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegDWORD HKLM "${PRODUCT_UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${PRODUCT_UNINST_KEY}" "NoRepair" 1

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
    MessageBox MB_ICONEXCLAMATION|MB_OK "実行環境の取得で問題が発生しました (終了コード $0)。$\r$\nネットワークを確認し、次のコマンドを管理者として実行してください:$\r$\n$\r$\n  powershell -ExecutionPolicy Bypass -File $\"$INSTDIR\scripts\fetch-runtime.ps1$\" -Root $\"$INSTDIR$\""
  ${EndIf}

  runtime_done:
SectionEnd

Section "スタートメニューのショートカット" SEC_SHORTCUTS
  CreateDirectory "$SMPROGRAMS\GuacWin"
  CreateShortCut "$SMPROGRAMS\GuacWin\GuacWin 管理コンソール.lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\GuacWin トレイ.lnk" "$INSTDIR\guacwin-tray.exe" "" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\Guacamole を開く.lnk" "$INSTDIR\guacwin.exe" "open" "$INSTDIR\assets\guacwin.ico" 0
  CreateShortCut "$SMPROGRAMS\GuacWin\README.lnk" "$INSTDIR\README.md"
  CreateShortCut "$SMPROGRAMS\GuacWin\アンインストール.lnk" "$INSTDIR\installer\Uninstall-GuacWin.exe"
SectionEnd

Section "デスクトップにショートカット" SEC_DESKTOP
  CreateShortCut "$DESKTOP\GuacWin.lnk" "$INSTDIR\guacwin.exe" "console" "$INSTDIR\assets\guacwin.ico" 0
SectionEnd

Section "Windows ファイアウォール規則を追加 (LAN 公開時)" SEC_FIREWALL
  DetailPrint "Windows ファイアウォールの規則を追加しています"
  ExecWait 'netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)"' $0
  ExecWait 'netsh advfirewall firewall add rule name="GuacWin (Guacamole HTTP)" dir=in action=allow protocol=TCP localport=38080 profile=private' $0
  ${If} $0 != 0
    DetailPrint "ファイアウォール規則の追加に失敗しました (終了コード $0)"
  ${EndIf}
SectionEnd

Section "Windows サービスとして登録" SEC_SERVICE
  DetailPrint "Windows サービス GuacWin を登録しています"
  ExecWait '"$INSTDIR\guacwin.exe" service install' $0
  ${If} $0 != 0
    DetailPrint "サービスの登録に失敗しました (終了コード $0)。管理者として実行しているか確認してください。"
  ${EndIf}
SectionEnd

Section "ログオン時に自動起動" SEC_STARTUP
  CreateShortCut "$SMSTARTUP\GuacWin.lnk" "$INSTDIR\guacwin-tray.exe" "" "$INSTDIR\assets\guacwin.ico" 0
SectionEnd

Section "Uninstall"
  ; Stop and remove the service if it exists
  ExecWait '"$INSTDIR\guacwin.exe" service stop' $0
  ExecWait '"$INSTDIR\guacwin.exe" service uninstall' $0

  ExecWait 'netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)"' $0

  ; Stop running processes
  ExecWait 'taskkill /IM guacwin.exe /F' $0
  ExecWait 'taskkill /IM guacwin-tray.exe /F' $0

  Delete "$SMPROGRAMS\GuacWin\GuacWin 管理コンソール.lnk"
  Delete "$SMPROGRAMS\GuacWin\GuacWin トレイ.lnk"
  Delete "$SMPROGRAMS\GuacWin\Guacamole を開く.lnk"
  Delete "$SMPROGRAMS\GuacWin\README.lnk"
  Delete "$SMPROGRAMS\GuacWin\アンインストール.lnk"
  RMDir "$SMPROGRAMS\GuacWin"
  Delete "$DESKTOP\GuacWin.lnk"
  Delete "$SMSTARTUP\GuacWin.lnk"

  DeleteRegKey HKLM "${PRODUCT_UNINST_KEY}"
  DeleteRegKey HKLM "${PRODUCT_DIR_REGKEY}"

  RMDir /r "$INSTDIR\assets"
  RMDir /r "$INSTDIR\scripts"
  RMDir /r "$INSTDIR\vm"
  RMDir /r "$INSTDIR\wiki"
  Delete "$INSTDIR\guacwin.exe"
  Delete "$INSTDIR\guacwin-tray.exe"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\VERSION"
  Delete "$INSTDIR\CHANGELOG.md"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.md"
  Delete "$INSTDIR\.installed"
  RMDir "$INSTDIR\installer"
  RMDir "$INSTDIR"

  ; User data (configuration, user-mapping.xml, downloaded runtime) lives in
  ; %ProgramData%\GuacWin. Ask before deleting it. With the "all users" shell
  ; context $APPDATA points at %ProgramData%.
  SetShellVarContext all
  IfFileExists "$APPDATA\GuacWin\*.*" 0 done
  MessageBox MB_YESNO|MB_ICONQUESTION "設定とダウンロード済みの実行環境 (%ProgramData%\GuacWin) も削除しますか?$\r$\n削除しない場合は設定が残るため、再インストール時に再利用できます。" IDYES removeData IDNO done
  removeData:
    RMDir /r "$APPDATA\GuacWin"
  done:
SectionEnd

; ---------------------------------------------------------------------------
; Section descriptions
; ---------------------------------------------------------------------------
!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_MAIN} "GuacWin の実行ファイル、アイコン、ドキュメントを Program Files に配置します。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_RUNTIME} "Tomcat、JRE、QEMU、guacamole.war、guacd アプライアンスをインストール先の runtime フォルダーへ取得します。約 250 MB をダウンロードします。オフラインでインストールする場合は /SKIP_RUNTIME を付けて実行してください。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SHORTCUTS} "スタートメニューに GuacWin のショートカットを作成します。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_DESKTOP} "デスクトップに GuacWin のショートカットを作成します。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_FIREWALL} "Tomcat のポート 38080 をプライベートネットワークに開放します。LAN の他の端末から Guacamole を使う場合のみ必要です。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_SERVICE} "Windows のサービスとして登録し、ログオンしていなくても動作するようにします。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_STARTUP} "ログオン時に通知領域へ常駐します。"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Function .onInit
  ; /SKIP_RUNTIME keeps an offline or minimal install short: the runtime can be
  ; fetched later with scripts\fetch-runtime.ps1.
  StrCpy $SkipRuntime "0"
  ${GetParameters} $R0
  ${GetOptions} $R0 "/SKIP_RUNTIME" $R1
  ${IfNot} ${Errors}
    StrCpy $SkipRuntime "1"
  ${EndIf}

  ; Refuse to install twice into the same folder when a previous install exists.
  ReadRegStr $0 HKLM "${PRODUCT_UNINST_KEY}" "InstallLocation"
  ${If} $0 != ""
    ${AndIf} ${FileExists} "$0\guacwin.exe"
    MessageBox MB_OKCANCEL|MB_ICONINFORMATION "GuacWin は既にインストールされています:$\r$\n$0$\r$\n$\r$\n続行すると上書きインストールします。" IDOK +2
    Abort
  ${EndIf}
FunctionEnd
