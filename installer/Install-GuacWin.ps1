#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin を PowerShell だけでインストールします (NSIS インストーラを使わない方法)。

.DESCRIPTION
    Program Files\GuacWin にファイルを配置し、スタートメニューのショートカット、
    アンインストール情報 (アプリと機能)、任意で Windows ファイアウォール規則と
    Windows サービスを登録します。

    既に GuacWin が入っている場合は、バージョンを比べて次のように動きます。
    - 既存のバージョンが古い: サービスとプロセスを停止して上書きします。
    - 既存のバージョンが同じか新しい: 一度アンインストールしてから入れ直します
      (設定と実行環境は %ProgramData%\GuacWin に残します)。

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

function Get-RegString {
    param([string]$Hive, [string]$View, [string]$SubKey, [string]$Name)
    try {
        $hiveValue = [Microsoft.Win32.RegistryHive]::LocalMachine
        if ($Hive -eq "HKCU") { $hiveValue = [Microsoft.Win32.RegistryHive]::CurrentUser }
        $viewValue = [Microsoft.Win32.RegistryView]::Registry64
        if ($View -eq "32") { $viewValue = [Microsoft.Win32.RegistryView]::Registry32 }
        $base = [Microsoft.Win32.RegistryKey]::OpenBaseKey($hiveValue, $viewValue)
        $key = $base.OpenSubKey($SubKey)
        if ($null -eq $key) {
            $base.Close()
            return ""
        }
        $lookup = $Name
        if ($Name -eq "(default)") { $lookup = "" }
        $value = $key.GetValue($lookup, $null)
        $key.Close()
        $base.Close()
        if ($null -eq $value) { return "" }
        return [string]$value
    }
    catch {
        return ""
    }
}

function Compare-GuacVersion {
    param([string]$Left, [string]$Right)
    $la = @($Left.Trim().Split("."))
    $ra = @($Right.Trim().Split("."))
    $count = $la.Count
    if ($ra.Count -gt $count) { $count = $ra.Count }
    for ($i = 0; $i -lt $count; $i++) {
        $lv = 0
        $rv = 0
        if ($i -lt $la.Count) { [void][int]::TryParse($la[$i], [ref]$lv) }
        if ($i -lt $ra.Count) { [void][int]::TryParse($ra[$i], [ref]$rv) }
        if ($lv -lt $rv) { return -1 }
        if ($lv -gt $rv) { return 1 }
    }
    return 0
}

function Test-GuacWinRoot {
    param([string]$Path)
    if ($Path -eq "") { return $false }
    if (-not (Test-Path -LiteralPath $Path)) { return $false }
    foreach ($marker in @("guacwin.exe", "guacwin-tray.exe", ".installed", "installer\Uninstall-GuacWin.ps1", "scripts\fetch-runtime.ps1", "runtime")) {
        if (Test-Path -LiteralPath (Join-Path $Path $marker)) { return $true }
    }
    return $false
}

function Get-InstalledGuacWin {
    # Earlier versions registered themselves in WOW6432Node and later ones in
    # the 64-bit view, so every source is checked: uninstall entries, App Paths
    # and finally the default folders.
    $root = ""
    $version = ""
    $uninstallKey = "Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"
    foreach ($view in @("64", "32")) {
        if ($root -eq "") {
            $location = Get-RegString -Hive "HKLM" -View $view -SubKey $uninstallKey -Name "InstallLocation"
            if ($location -ne "") { $root = $location }
        }
        if ($version -eq "") {
            $found = Get-RegString -Hive "HKLM" -View $view -SubKey $uninstallKey -Name "DisplayVersion"
            if ($found -ne "") { $version = $found }
        }
    }
    if ($root -eq "") {
        $location = Get-RegString -Hive "HKCU" -View "64" -SubKey $uninstallKey -Name "InstallLocation"
        if ($location -ne "") { $root = $location }
    }
    if ($version -eq "") {
        $found = Get-RegString -Hive "HKCU" -View "64" -SubKey $uninstallKey -Name "DisplayVersion"
        if ($found -ne "") { $version = $found }
    }
    if ($root -eq "") {
        foreach ($view in @("64", "32")) {
            $exe = Get-RegString -Hive "HKLM" -View $view -SubKey "Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe" -Name "(default)"
            if ($exe -ne "") {
                $root = Split-Path -Parent $exe
                break
            }
        }
    }
    if ($root -eq "") {
        $candidates = @()
        if ($env:ProgramFiles) { $candidates += (Join-Path $env:ProgramFiles "GuacWin") }
        if (${env:ProgramFiles(x86)}) { $candidates += (Join-Path ${env:ProgramFiles(x86)} "GuacWin") }
        foreach ($candidate in $candidates) {
            if (Test-GuacWinRoot -Path $candidate) { $root = $candidate; break }
        }
    }
    if ($version -eq "" -and $root -ne "") {
        $versionFile = Join-Path $root "VERSION"
        if (Test-Path -LiteralPath $versionFile) {
            try { $version = (Get-Content -LiteralPath $versionFile -Raw).Trim() } catch { $version = "" }
        }
    }
    return [pscustomobject]@{ Root = $root; Version = $version }
}

function Remove-DirectoryTree {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return }
    for ($attempt = 1; $attempt -le 4; $attempt++) {
        Remove-Item -LiteralPath $Path -Recurse -Force -ErrorAction SilentlyContinue
        if (-not (Test-Path -LiteralPath $Path)) { return }
        Start-Sleep -Milliseconds (300 * $attempt)
    }
    Write-WarnLine "削除できませんでした (使用中か権限がありません): $Path"
}

function Stop-GuacWinEverywhere {
    param([string]$RootPath)
    $stopHelper = Join-Path $PSScriptRoot "Stop-GuacWinProcesses.ps1"
    if (-not (Test-Path -LiteralPath $stopHelper)) {
        $stopHelper = Join-Path $RootPath "installer\Stop-GuacWinProcesses.ps1"
    }
    if (Test-Path -LiteralPath $stopHelper) {
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $stopHelper -Root $RootPath -RemoveService
        $LASTEXITCODE = 0
    }
    foreach ($name in @("guacwin.exe", "guacwin-tray.exe")) {
        $processName = [System.IO.Path]::GetFileNameWithoutExtension($name)
        if (@(Get-Process -Name $processName -ErrorAction SilentlyContinue).Count -gt 0) {
            & taskkill.exe /IM $name /F | Out-Null
        }
    }
    & sc.exe stop "GuacWin" | Out-Null
    & sc.exe delete "GuacWin" | Out-Null
    Start-Sleep -Milliseconds 800
}

function Remove-GuacWinRegistry {
    $keys = @(
        "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKLM:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe",
        "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe",
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe")
    foreach ($key in $keys) {
        if (Test-Path -LiteralPath $key) {
            Remove-Item -LiteralPath $key -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

function Remove-GuacWinShortcuts {
    $menuDirs = @()
    if ($env:ProgramData) {
        $menuDirs += (Join-Path $env:ProgramData "Microsoft\Windows\Start Menu\Programs\GuacWin")
    }
    $menuDirs += [Environment]::GetFolderPath("Programs")
    foreach ($menuDir in $menuDirs) {
        if ($menuDir -eq "") { continue }
        $path = $menuDir
        if ([System.IO.Path]::GetFileName($menuDir) -ne "GuacWin") {
            $path = Join-Path $menuDir "GuacWin"
        }
        Remove-DirectoryTree -Path $path
    }
    $desktops = @()
    if ($env:PUBLIC) { $desktops += (Join-Path $env:PUBLIC "Desktop") }
    $desktops += [Environment]::GetFolderPath("Desktop")
    $startups = @()
    if ($env:ProgramData) {
        $startups += (Join-Path $env:ProgramData "Microsoft\Windows\Start Menu\Programs\Startup")
    }
    $startups += [Environment]::GetFolderPath("Startup")
    foreach ($desktop in $desktops) {
        if ($desktop -eq "") { continue }
        $link = Join-Path $desktop "GuacWin.lnk"
        if (Test-Path -LiteralPath $link) { Remove-Item -LiteralPath $link -Force -ErrorAction SilentlyContinue }
    }
    foreach ($startup in $startups) {
        if ($startup -eq "") { continue }
        $link = Join-Path $startup "GuacWin.lnk"
        if (Test-Path -LiteralPath $link) { Remove-Item -LiteralPath $link -Force -ErrorAction SilentlyContinue }
    }
}

function Remove-PreviousInstall {
    param([string]$RootPath)
    if (-not (Test-GuacWinRoot -Path $RootPath)) {
        Write-WarnLine "既存の GuacWin フォルダーではないため、削除しません: $RootPath"
        return
    }
    Stop-GuacWinEverywhere -RootPath $RootPath
    & netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)" | Out-Null
    Remove-GuacWinShortcuts
    Remove-GuacWinRegistry
    # The app files go; runtime\ (with its download cache) stays so the reinstall
    # does not download 250 MB again. fetch-runtime.ps1 repairs it afterwards.
    foreach ($directory in @("assets", "scripts", "vm", "wiki", "config", "data", "logs")) {
        Remove-DirectoryTree -Path (Join-Path $RootPath $directory)
    }
    foreach ($file in @("guacwin.exe", "guacwin-tray.exe", "README.md", "LICENSE", "VERSION", "CHANGELOG.md", "THIRD-PARTY-NOTICES.md", ".installed", "installer\Uninstall-GuacWin.exe", "installer\Uninstall-GuacWin.ps1", "installer\Install-GuacWin.ps1", "installer\Install.cmd", "installer\Stop-GuacWinProcesses.ps1")) {
        $path = Join-Path $RootPath $file
        if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue }
    }
    $installerDir = Join-Path $RootPath "installer"
    if (Test-Path -LiteralPath $installerDir) {
        $left = @(Get-ChildItem -LiteralPath $installerDir -Force -ErrorAction SilentlyContinue)
        if ($left.Count -eq 0) { Remove-Item -LiteralPath $installerDir -Force -ErrorAction SilentlyContinue }
    }
    Write-Host "[OK] 既存のインストールを整理しました (設定と runtime は残しています)" -ForegroundColor Green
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

# The version this package installs (VERSION next to the scripts or in the
# packaged payload).
$sourceVersion = "1.0.5"
$sourceVersionFile = Join-Path $sourceDir "VERSION"
if (-not (Test-Path -LiteralPath $sourceVersionFile)) {
    $sourceVersionFile = Join-Path $sourceDir "dist\payload\VERSION"
}
if (Test-Path -LiteralPath $sourceVersionFile) {
    $sourceVersion = (Get-Content -LiteralPath $sourceVersionFile -Raw).Trim()
}

# An existing installation decides the folder and the install mode:
#   older version  -> upgrade (overwrite in place)
#   same or newer  -> uninstall, then install again
$previous = Get-InstalledGuacWin
$mode = "none"
if ($Root -eq "" -and $previous.Root -ne "" -and (Test-GuacWinRoot -Path $previous.Root)) {
    $Root = $previous.Root
}

if ($Root -eq "") {
    $Root = Join-Path $env:ProgramFiles "GuacWin"
}
$Root = [System.IO.Path]::GetFullPath($Root)

if ($previous.Root -ne "" -and (Test-GuacWinRoot -Path $previous.Root)) {
    try {
        $previousPath = [System.IO.Path]::GetFullPath($previous.Root).TrimEnd("\")
    }
    catch {
        $previousPath = $previous.Root
    }
    if ($previousPath -eq $Root.TrimEnd("\")) {
        $comparison = -1
        if ($previous.Version -ne "") {
            $comparison = Compare-GuacVersion -Left $previous.Version -Right $sourceVersion
        }
        if ($comparison -ge 0) {
            $mode = "reinstall"
        }
        else {
            $mode = "upgrade"
        }
    }
}

if ($Root -match "^[A-Za-z]:$") {
    Write-Host "[NG] ドライブの直下にはインストールできません: $Root" -ForegroundColor Red
    exit 1
}

Write-Host ""
Write-Host "  GuacWin インストーラ (PowerShell)" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  インストール先: $Root"
Write-Host "  バージョン    : $sourceVersion"
if ($mode -eq "reinstall") {
    Write-Host "  既存のバージョン: $($previous.Version) (アンインストールしてから入れ直します)"
}
elseif ($mode -eq "upgrade") {
    Write-Host "  既存のバージョン: $($previous.Version) (上書きアップデートします)"
}

# ---------------------------------------------------------------------------
# 0. 既存のバージョンを停止・整理
# ---------------------------------------------------------------------------
if ($mode -eq "reinstall") {
    Write-Step "既存の GuacWin $($previous.Version) をアンインストールしています"
    Remove-PreviousInstall -RootPath $Root
}
else {
    Write-Step "既存の GuacWin を停止しています"
    Stop-GuacWinEverywhere -RootPath $Root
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
    # A file can stay locked for a moment after its process was stopped.
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try {
            Copy-Item -Path $from -Destination $to -Force -ErrorAction Stop
            break
        }
        catch {
            if ($attempt -ge 3) { Write-WarnLine "上書きできませんでした: $($item.To)" }
            Start-Sleep -Milliseconds (400 * $attempt)
        }
    }
}

# Icons and wiki
foreach ($dir in @("assets\icons", "wiki")) {
    $from = Join-Path $sourceDir $dir
    if (-not (Test-Path $from)) { $from = Join-Path $sourceDir ("dist\payload\" + $dir) }
    if (Test-Path $from) {
        $to = Join-Path $Root $dir
        if (-not (Test-Path $to)) { New-Item -ItemType Directory -Path $to -Force | Out-Null }
        try {
            Copy-Item -Path (Join-Path $from "*") -Destination $to -Recurse -Force -ErrorAction Stop
        }
        catch {
            Write-WarnLine "一部のファイルを上書きできませんでした: $dir"
        }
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
$version = $sourceVersion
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
