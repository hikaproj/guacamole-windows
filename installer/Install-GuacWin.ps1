#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin を PowerShell だけでインストールします (NSIS インストーラを使わない方法)。

.DESCRIPTION
    Program Files\GuacWin にファイルを配置し、スタートメニューのショートカット、
    アンインストール情報 (アプリと機能)、任意で Windows ファイアウォール規則と
    Windows サービスを登録します。

    既に GuacWin が入っている場合は、先にサービスとプロセスを停止してから
    ファイルを上書きします。アンインストールは Uninstall-GuacWin.ps1 で行います。

    管理者として実行してください。

.PARAMETER Root
    インストール先。既定は "$env:ProgramFiles\GuacWin"。

.PARAMETER NoShortcuts
    スタートメニューのショートカットを作成しません。

.PARAMETER NoFirewall
    ファイアウォール規則を追加しません。

.PARAMETER NoService
    Windows サービスを登録しません。

.PARAMETER StartMenuStartup
    ログオン時に通知領域へ常駐するショートカットを作成します。

.PARAMETER SkipRuntime
    実行環境 (Tomcat / JRE / QEMU / guacd) のダウンロードを省略します。
    後から scripts\fetch-runtime.ps1 で取得できます。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File installer\Install-GuacWin.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File installer\Install-GuacWin.ps1 -Root "D:\Tools\GuacWin" -SkipRuntime
#>
[CmdletBinding()]
param(
    [string]$Root = "",
    [switch]$NoShortcuts,
    [switch]$NoFirewall,
    [switch]$NoService,
    [switch]$StartMenuStartup,
    [switch]$SkipRuntime
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0
$LASTEXITCODE = 0

function Test-Admin {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "[*] $Message" -ForegroundColor Cyan
}

function Write-Ok {
    param([string]$Message)
    Write-Host "[OK] $Message" -ForegroundColor Green
}

function Write-WarnLine {
    param([string]$Message)
    Write-Host "[!] $Message" -ForegroundColor Yellow
}

if (-not (Test-Admin)) {
    Write-Host "[!] 管理者権限が必要です。管理者として起動し直します。" -ForegroundColor Yellow
    $arguments = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ("`"" + $PSCommandPath + "`""))
    if ($Root -ne "") {
        $arguments += @("-Root", ("`"" + $Root + "`""))
    }
    if ($NoShortcuts) { $arguments += "-NoShortcuts" }
    if ($NoFirewall) { $arguments += "-NoFirewall" }
    if ($NoService) { $arguments += "-NoService" }
    if ($StartMenuStartup) { $arguments += "-StartMenuStartup" }
    if ($SkipRuntime) { $arguments += "-SkipRuntime" }
    try {
        Start-Process -FilePath "powershell.exe" -Verb RunAs -ArgumentList $arguments | Out-Null
        exit 0
    }
    catch {
        Write-Host "[NG] 管理者として起動できませんでした。PowerShell を「管理者として実行」してから再試行してください。" -ForegroundColor Red
        exit 1
    }
}

$sourceDir = Split-Path -Parent $PSScriptRoot
if ($Root -eq "") {
    $Root = Join-Path $env:ProgramFiles "GuacWin"
}
$Root = [System.IO.Path]::GetFullPath($Root)

if ($Root -match "^[A-Za-z]:$") {
    Write-Host "[NG] ドライブの直下にはインストールできません: $Root" -ForegroundColor Red
    exit 1
}

Write-Host ""
Write-Host "  GuacWin インストーラ (PowerShell)" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  インストール先: $Root"

# ---------------------------------------------------------------------------
# 0. 既存のバージョンを停止 (上書きインストール)
# ---------------------------------------------------------------------------
$stopHelper = Join-Path $PSScriptRoot "Stop-GuacWinProcesses.ps1"
if (-not (Test-Path $stopHelper)) {
    $stopHelper = Join-Path $Root "installer\Stop-GuacWinProcesses.ps1"
}
if (Test-Path $stopHelper) {
    Write-Step "既存の GuacWin を停止しています"
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $stopHelper -Root $Root
    $LASTEXITCODE = 0
}

# ---------------------------------------------------------------------------
# 1. Files
# ---------------------------------------------------------------------------
Write-Step "ファイルを配置しています"
if (-not (Test-Path $Root)) {
    New-Item -ItemType Directory -Path $Root -Force | Out-Null
}

$required = @("guacwin.exe", "guacwin-tray.exe")
$srcExe = Join-Path $sourceDir "dist\guacwin.exe"
if (-not (Test-Path $srcExe)) {
    $srcExe = Join-Path $sourceDir "guacwin.exe"
}
if (-not (Test-Path $srcExe)) {
    Write-Host "[NG] guacwin.exe が見つかりません。installer\build-installer.ps1 か scripts\build-launcher.ps1 でビルドしてください。" -ForegroundColor Red
    exit 1
}

$files = @(
    @{ From = "guacwin.exe"; To = "guacwin.exe" },
    @{ From = "guacwin-tray.exe"; To = "guacwin-tray.exe" },
    @{ From = "README.md"; To = "README.md" },
    @{ From = "LICENSE"; To = "LICENSE" },
    @{ From = "VERSION"; To = "VERSION" },
    @{ From = "CHANGELOG.md"; To = "CHANGELOG.md" },
    @{ From = "THIRD-PARTY-NOTICES.md"; To = "THIRD-PARTY-NOTICES.md" },
    @{ From = "scripts\fetch-runtime.ps1"; To = "scripts\fetch-runtime.ps1" },
    @{ From = "scripts\build-launcher.ps1"; To = "scripts\build-launcher.ps1" },
    @{ From = "scripts\verify-install.ps1"; To = "scripts\verify-install.ps1" },
    @{ From = "vm\guacd-init.sh"; To = "vm\guacd-init.sh" },
    @{ From = "vm\build-guacd-image.sh"; To = "vm\build-guacd-image.sh" },
    @{ From = "vm\start-guacd-vm.ps1"; To = "vm\start-guacd-vm.ps1" },
    @{ From = "vm\stop-guacd-vm.ps1"; To = "vm\stop-guacd-vm.ps1" },
    @{ From = "installer\Uninstall-GuacWin.ps1"; To = "installer\Uninstall-GuacWin.ps1" },
    @{ From = "installer\Stop-GuacWinProcesses.ps1"; To = "installer\Stop-GuacWinProcesses.ps1" },
    @{ From = "installer\Install.cmd"; To = "installer\Install.cmd" },
    @{ From = "assets\guacwin.ico"; To = "assets\guacwin.ico" }
)

foreach ($item in $files) {
    $from = Join-Path $sourceDir $item.From
    if (-not (Test-Path $from)) {
        # The dist folder holds the same files for a packaged build.
        $from = Join-Path $sourceDir ("dist\payload\" + $item.From)
    }
    if (-not (Test-Path $from)) {
        Write-WarnLine "見つかりません (スキップ): $($item.From)"
        continue
    }
    $to = Join-Path $Root $item.To
    $toDir = Split-Path -Parent $to
    if (-not (Test-Path $toDir)) {
        New-Item -ItemType Directory -Path $toDir -Force | Out-Null
    }
    Copy-Item -Path $from -Destination $to -Force
}

# Icons and wiki
foreach ($dir in @("assets\icons", "wiki")) {
    $from = Join-Path $sourceDir $dir
    if (-not (Test-Path $from)) { $from = Join-Path $sourceDir ("dist\payload\" + $dir) }
    if (Test-Path $from) {
        $to = Join-Path $Root $dir
        if (-not (Test-Path $to)) { New-Item -ItemType Directory -Path $to -Force | Out-Null }
        Copy-Item -Path (Join-Path $from "*") -Destination $to -Recurse -Force
    }
}

# Marker read by guacwin.exe: keep writable state in ProgramData.
$versionText = "GuacWin"
$versionFile = Join-Path $Root "VERSION"
if (Test-Path $versionFile) { $versionText = "GuacWin " + (Get-Content $versionFile -Raw).Trim() }
Set-Content -Path (Join-Path $Root ".installed") -Value $versionText -Encoding ASCII

foreach ($name in $required) {
    if (-not (Test-Path (Join-Path $Root $name))) {
        Write-Host "[NG] $name を配置できませんでした" -ForegroundColor Red
        exit 1
    }
}
Write-Ok "ファイルを配置しました: $Root"

# Writable state goes to ProgramData when the program lives in Program Files.
$stateRoot = Join-Path $env:ProgramData "GuacWin"
Write-Step "設定とデータのフォルダーを準備しています"
if (-not (Test-Path $stateRoot)) {
    New-Item -ItemType Directory -Path $stateRoot -Force | Out-Null
}
& icacls $stateRoot /grant "*S-1-5-32-545:(OI)(CI)M" /T /C | Out-Null
$LASTEXITCODE = 0
Write-Ok "設定とデータ: $stateRoot"

# ---------------------------------------------------------------------------
# 2. Shortcuts (all users; older versions used the current user's folders)
# ---------------------------------------------------------------------------
if (-not $NoShortcuts) {
    Write-Step "ショートカットを作成しています"
    $shell = New-Object -ComObject WScript.Shell
    $menuDir = Join-Path ([Environment]::GetFolderPath("CommonPrograms")) "GuacWin"
    if (-not (Test-Path $menuDir)) {
        New-Item -ItemType Directory -Path $menuDir -Force | Out-Null
    }

    # 以前のバージョンが現在のユーザー向けに作ったショートカットを片付けます。
    $oldMenu = Join-Path ([Environment]::GetFolderPath("Programs")) "GuacWin"
    if ($oldMenu -ne $menuDir -and (Test-Path $oldMenu)) {
        Remove-Item -Path $oldMenu -Recurse -Force -ErrorAction SilentlyContinue
    }

    $iconPath = Join-Path $Root "assets\guacwin.ico"

    function New-GuacShortcut {
        param([string]$Path, [string]$Target, [string]$Arguments, [string]$Description)
        $shortcut = $shell.CreateShortcut($Path)
        $shortcut.TargetPath = $Target
        if ($Arguments -ne "") { $shortcut.Arguments = $Arguments }
        $shortcut.WorkingDirectory = $Root
        if (Test-Path $iconPath) { $shortcut.IconLocation = "$iconPath,0" }
        $shortcut.Description = $Description
        $shortcut.Save()
    }

    $uninstallExe = Join-Path $Root "installer\Uninstall-GuacWin.exe"
    $uninstallPs1 = Join-Path $Root "installer\Uninstall-GuacWin.ps1"
    $uninstallTarget = "powershell.exe"
    $uninstallArgs = "-NoProfile -ExecutionPolicy Bypass -File `"$uninstallPs1`""
    if (Test-Path $uninstallExe) {
        $uninstallTarget = $uninstallExe
        $uninstallArgs = ""
    }

    New-GuacShortcut -Path (Join-Path $menuDir "GuacWin 管理コンソール.lnk") -Target (Join-Path $Root "guacwin.exe") -Arguments "console" -Description "GuacWin 管理コンソール"
    New-GuacShortcut -Path (Join-Path $menuDir "GuacWin トレイ.lnk") -Target (Join-Path $Root "guacwin-tray.exe") -Arguments "" -Description "GuacWin を通知領域で起動"
    New-GuacShortcut -Path (Join-Path $menuDir "Guacamole を開く.lnk") -Target (Join-Path $Root "guacwin.exe") -Arguments "open" -Description "Guacamole クライアントを開く"
    New-GuacShortcut -Path (Join-Path $menuDir "README.lnk") -Target (Join-Path $Root "README.md") -Arguments "" -Description "GuacWin の説明"
    New-GuacShortcut -Path (Join-Path $menuDir "アンインストール.lnk") -Target $uninstallTarget -Arguments $uninstallArgs -Description "GuacWin をアンインストール"

    New-GuacShortcut -Path (Join-Path ([Environment]::GetFolderPath("CommonDesktopDirectory")) "GuacWin.lnk") -Target (Join-Path $Root "guacwin.exe") -Arguments "console" -Description "GuacWin 管理コンソール"

    if ($StartMenuStartup) {
        $startup = [Environment]::GetFolderPath("CommonStartup")
        New-GuacShortcut -Path (Join-Path $startup "GuacWin.lnk") -Target (Join-Path $Root "guacwin-tray.exe") -Arguments "" -Description "GuacWin を通知領域で起動"
    }
    Write-Ok "ショートカットを作成しました"
}
else {
    Write-WarnLine "ショートカットの作成を省略しました"
}

# ---------------------------------------------------------------------------
# 3. Add/Remove Programs (64-bit view and WOW6432Node)
# ---------------------------------------------------------------------------
Write-Step "アンインストール情報を登録しています"
$version = "1.0.3"
$versionFile = Join-Path $Root "VERSION"
if (Test-Path $versionFile) {
    $version = (Get-Content $versionFile -Raw).Trim()
}
$uninstallScript = Join-Path $Root "installer\Uninstall-GuacWin.ps1"
$uninstallString = "powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$uninstallScript`""
$quietUninstallString = $uninstallString + " -Force"

function Set-GuacUninstallEntry {
    param([string]$UninstallKey, [string]$AppPathKey)
    New-Item -Path $UninstallKey -Force | Out-Null
    Set-ItemProperty -Path $UninstallKey -Name "DisplayName" -Value "GuacWin - Apache Guacamole for Windows"
    Set-ItemProperty -Path $UninstallKey -Name "DisplayVersion" -Value $version
    Set-ItemProperty -Path $UninstallKey -Name "Publisher" -Value "GuacWin Project"
    Set-ItemProperty -Path $UninstallKey -Name "URLInfoAbout" -Value "https://github.com/hikaproj/guacamole-windows"
    Set-ItemProperty -Path $UninstallKey -Name "InstallLocation" -Value $Root
    Set-ItemProperty -Path $UninstallKey -Name "DisplayIcon" -Value (Join-Path $Root "assets\guacwin.ico")
    Set-ItemProperty -Path $UninstallKey -Name "UninstallString" -Value $uninstallString
    Set-ItemProperty -Path $UninstallKey -Name "QuietUninstallString" -Value $quietUninstallString
    Set-ItemProperty -Path $UninstallKey -Name "NoModify" -Value 1 -Type DWord
    Set-ItemProperty -Path $UninstallKey -Name "NoRepair" -Value 1 -Type DWord
    New-Item -Path $AppPathKey -Force | Out-Null
    Set-ItemProperty -Path $AppPathKey -Name "(default)" -Value (Join-Path $Root "guacwin.exe")
}

Set-GuacUninstallEntry -UninstallKey "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin" -AppPathKey "HKLM:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
Set-GuacUninstallEntry -UninstallKey "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin" -AppPathKey "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
foreach ($oldKey in @(
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe")) {
    if (Test-Path $oldKey) {
        Remove-Item -Path $oldKey -Recurse -Force -ErrorAction SilentlyContinue
    }
}
Write-Ok "「アプリと機能」に登録しました"

# ---------------------------------------------------------------------------
# 4. Firewall
# ---------------------------------------------------------------------------
if (-not $NoFirewall) {
    Write-Step "Windows ファイアウォール規則を追加しています (TCP 38080 / プライベート)"
    & netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)" | Out-Null
    & netsh advfirewall firewall add rule name="GuacWin (Guacamole HTTP)" dir=in action=allow protocol=TCP localport=38080 profile=private | Out-Null
    if ($LASTEXITCODE -eq 0) {
        Write-Ok "規則を追加しました"
    }
    else {
        Write-WarnLine "規則の追加に失敗しました。LAN 公開を使わない場合は不要です。"
    }
}
else {
    Write-WarnLine "ファイアウォール規則の追加を省略しました"
}

# ---------------------------------------------------------------------------
# 5. Service
# ---------------------------------------------------------------------------
if (-not $NoService) {
    Write-Step "Windows サービスを登録しています"
    & (Join-Path $Root "guacwin.exe") "service" "install"
    if ($LASTEXITCODE -eq 0) {
        Write-Ok "サービス GuacWin を登録しました。'sc.exe start GuacWin' または services.msc で開始できます。"
    }
    else {
        Write-WarnLine "サービスの登録に失敗しました。トレイ常駐またはスタートアップの利用を検討してください。"
    }
}
else {
    Write-WarnLine "サービスの登録を省略しました"
}

# ---------------------------------------------------------------------------
# 6. Runtime
# ---------------------------------------------------------------------------
if ($SkipRuntime) {
    Write-WarnLine "実行環境の取得を省略しました。後から次を実行してください:"
    Write-Host "    powershell -ExecutionPolicy Bypass -File `"$Root\scripts\fetch-runtime.ps1`" -Root `"$Root`""
}
else {
    Write-Step "実行環境を取得しています (Tomcat / JRE / QEMU / guacd、約 250 MB)"
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root "scripts\fetch-runtime.ps1") -Root $Root
    if ($LASTEXITCODE -ne 0) {
        Write-WarnLine "実行環境の取得で問題が発生しました (終了コード $LASTEXITCODE)。"
        Write-Host "    再実行: powershell -ExecutionPolicy Bypass -File `"$Root\scripts\fetch-runtime.ps1`" -Root `"$Root`""
    }
}

Write-Host ""
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  インストールが完了しました。" -ForegroundColor Green
Write-Host "  管理コンソール: http://127.0.0.1:38180/"
Write-Host "  起動: `"$Root\guacwin.exe`" console"
exit 0
