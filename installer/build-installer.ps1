#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin の配布物 (インストーラと zip) を作成します。

.DESCRIPTION
    1. dist\payload にインストーラ用のファイルを集める
    2. makensis で dist\GuacWin-Setup-<version>.exe (管理者用) と
       dist\GuacWin-Setup-User-<version>.exe (ローカルユーザー用) を作る
    3. dist\GuacWin-Installer-<version>.zip / GuacWin-Portable-<version>.zip /
       GuacWin-Full-Source-<version>.zip を作る

    guacwin.exe が無い場合は scripts\build-launcher.ps1 でビルドします (Go が必要)。
    makensis が無い場合はインストーラのコンパイルだけを飛ばします。

.PARAMETER SkipBuild
    実行ファイルのビルドを省略します (既に dist にある場合)。

.PARAMETER SkipInstaller
    NSIS のコンパイルを省略します。
#>
[CmdletBinding()]
param(
    [switch]$SkipBuild,
    [switch]$SkipInstaller
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root "dist"
$payload = Join-Path $dist "payload"
$version = "1.0.7"
if (Test-Path (Join-Path $root "VERSION")) {
    $version = (Get-Content (Join-Path $root "VERSION") -Raw).Trim()
}
$setupName = "GuacWin-Setup-$version.exe"
$setupUserName = "GuacWin-Setup-User-$version.exe"
$installerZipName = "GuacWin-Installer-$version.zip"
$portableZipName = "GuacWin-Portable-$version.zip"
$sourceZipName = "GuacWin-Full-Source-$version.zip"

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "[*] $Message" -ForegroundColor Cyan
}

Write-Host ""
Write-Host "  GuacWin $version 配布物の作成" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray

# --- 1. build -------------------------------------------------------------
if (-not $SkipBuild) {
    Write-Step "実行ファイルをビルドしています"
    $exe = Join-Path $dist "guacwin.exe"
    if (Test-Path $exe) {
        Write-Host "    既存の dist\guacwin.exe を使用します (-SkipBuild で省略可能)"
    }
    else {
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $root "scripts\build-launcher.ps1")
        if ($LASTEXITCODE -ne 0) {
            throw "guacwin.exe のビルドに失敗しました"
        }
    }
}

foreach ($name in @("guacwin.exe", "guacwin-tray.exe", "guacwin-autostart.exe")) {
    if (-not (Test-Path (Join-Path $dist $name))) {
        throw "dist\$name がありません。scripts\build-launcher.ps1 を実行してください。"
    }
}

# --- 2. payload -----------------------------------------------------------
Write-Step "インストーラ用のファイルを集めています"
if (Test-Path $payload) { Remove-Item $payload -Recurse -Force }
New-Item -ItemType Directory -Path $payload -Force | Out-Null

$copyList = @(
    @{ From = "dist\guacwin.exe"; To = "guacwin.exe" },
    @{ From = "dist\guacwin-tray.exe"; To = "guacwin-tray.exe" },
    @{ From = "dist\guacwin-autostart.exe"; To = "guacwin-autostart.exe" },
    @{ From = "README.md"; To = "README.md" },
    @{ From = "LICENSE"; To = "LICENSE" },
    @{ From = "VERSION"; To = "VERSION" },
    @{ From = "CHANGELOG.md"; To = "CHANGELOG.md" },
    @{ From = "THIRD-PARTY-NOTICES.md"; To = "THIRD-PARTY-NOTICES.md" },
    @{ From = "assets\guacwin.ico"; To = "assets\guacwin.ico" },
    @{ From = "scripts\fetch-runtime.ps1"; To = "scripts\fetch-runtime.ps1" },
    @{ From = "scripts\Install-TapDriver.ps1"; To = "scripts\Install-TapDriver.ps1" },
    @{ From = "scripts\build-launcher.ps1"; To = "scripts\build-launcher.ps1" },
    @{ From = "scripts\verify-install.ps1"; To = "scripts\verify-install.ps1" },
    @{ From = "vm\guacd-init.sh"; To = "vm\guacd-init.sh" },
    @{ From = "vm\build-guacd-image.sh"; To = "vm\build-guacd-image.sh" },
    @{ From = "vm\start-guacd-vm.ps1"; To = "vm\start-guacd-vm.ps1" },
    @{ From = "vm\stop-guacd-vm.ps1"; To = "vm\stop-guacd-vm.ps1" },
    @{ From = "installer\Uninstall-GuacWin.ps1"; To = "installer\Uninstall-GuacWin.ps1" },
    @{ From = "installer\Install-GuacWin.ps1"; To = "installer\Install-GuacWin.ps1" },
    @{ From = "installer\Stop-GuacWinProcesses.ps1"; To = "installer\Stop-GuacWinProcesses.ps1" },
    @{ From = "installer\Install.cmd"; To = "installer\Install.cmd" }
)
foreach ($item in $copyList) {
    $from = Join-Path $root $item.From
    if (-not (Test-Path $from)) { throw "見つかりません: $($item.From)" }
    $to = Join-Path $payload $item.To
    $dir = Split-Path -Parent $to
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
    Copy-Item $from $to -Force
}
foreach ($dirName in @("assets\icons", "wiki")) {
    $from = Join-Path $root $dirName
    $to = Join-Path $payload $dirName
    New-Item -ItemType Directory -Path $to -Force | Out-Null
    Copy-Item (Join-Path $from "*") $to -Recurse -Force
}
Write-Host "    配置: $payload"

# --- 3. NSIS --------------------------------------------------------------
if (-not $SkipInstaller) {
    Write-Step "インストーラをコンパイルしています"
    $makensis = Get-Command "makensis.exe" -ErrorAction SilentlyContinue
    if (-not $makensis) {
        $candidates = @(
            "$env:ProgramFiles\NSIS\makensis.exe",
            "${env:ProgramFiles(x86)}\NSIS\makensis.exe"
        )
        foreach ($candidate in $candidates) {
            if (Test-Path $candidate) { $makensis = Get-Item $candidate; break }
        }
    }
    if ($makensis) {
        & $makensis.Source "-DPRODUCT_VERSION=$version" "-DPRODUCT_FILEVERSION=$version.0" (Join-Path $root "installer\guacwin.nsi")
        if ($LASTEXITCODE -ne 0) { throw "makensis が失敗しました (管理者用)" }
        & $makensis.Source "-DPRODUCT_VERSION=$version" "-DPRODUCT_FILEVERSION=$version.0" (Join-Path $root "installer\guacwin-user.nsi")
        if ($LASTEXITCODE -ne 0) { throw "makensis が失敗しました (ローカルユーザー用)" }
        if (-not (Test-Path (Join-Path $dist $setupName))) { throw "dist\$setupName が作られませんでした" }
        Write-Host "    dist\$setupName"
    }
    else {
        Write-Host "    [!] makensis が見つかりません。インストーラのコンパイルを省略します。" -ForegroundColor Yellow
        Write-Host "        https://nsis.sourceforge.io/Download からインストールしてください。"
    }
}

# --- 4. zips --------------------------------------------------------------
Write-Step "zip を作成しています"

function New-ZipFromFolder {
    param([string]$Source, [string]$Destination, [string]$RootName)
    if (Test-Path $Destination) { Remove-Item $Destination -Force }
    $staging = Join-Path $env:TEMP ("guacwin-zip-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $staging -Force | Out-Null
    Copy-Item $Source (Join-Path $staging $RootName) -Recurse -Force
    Compress-Archive -Path (Join-Path $staging $RootName) -DestinationPath $Destination -CompressionLevel Optimal
    Remove-Item $staging -Recurse -Force
    Write-Host ("    {0} ({1:N1} MB)" -f (Split-Path -Leaf $Destination), ((Get-Item $Destination).Length / 1MB))
}

# Portable edition: payload + portable skeleton
$portableStaging = Join-Path $env:TEMP ("guacwin-portable-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $portableStaging -Force | Out-Null
Copy-Item (Join-Path $root "portable\GuacWin-Portable\*") $portableStaging -Recurse -Force
Copy-Item (Join-Path $dist "guacwin.exe") (Join-Path $portableStaging "GuacWin-Portable.exe") -Force
Copy-Item (Join-Path $dist "guacwin-tray.exe") (Join-Path $portableStaging "guacwin-tray.exe") -Force
New-Item -ItemType Directory -Path (Join-Path $portableStaging "assets") -Force | Out-Null
Copy-Item (Join-Path $root "assets\guacwin.ico") (Join-Path $portableStaging "assets\guacwin.ico") -Force
New-Item -ItemType Directory -Path (Join-Path $portableStaging "scripts") -Force | Out-Null
Copy-Item (Join-Path $root "scripts\fetch-runtime.ps1") (Join-Path $portableStaging "scripts\fetch-runtime.ps1") -Force
Copy-Item (Join-Path $root "scripts\Install-TapDriver.ps1") (Join-Path $portableStaging "scripts\Install-TapDriver.ps1") -Force
Copy-Item (Join-Path $root "scripts\verify-install.ps1") (Join-Path $portableStaging "scripts\verify-install.ps1") -Force
Copy-Item (Join-Path $root "LICENSE") (Join-Path $portableStaging "LICENSE") -Force
Copy-Item (Join-Path $root "THIRD-PARTY-NOTICES.md") (Join-Path $portableStaging "THIRD-PARTY-NOTICES.md") -Force

$portableZip = Join-Path $dist $portableZipName
if (Test-Path $portableZip) { Remove-Item $portableZip -Force }
Compress-Archive -Path $portableStaging -DestinationPath $portableZip -CompressionLevel Optimal
Write-Host ("    {0} ({1:N1} MB)" -f $portableZipName, ((Get-Item $portableZip).Length / 1MB))
Remove-Item $portableStaging -Recurse -Force

# Installer bundle (payload + installer scripts)
$installerStaging = Join-Path $env:TEMP ("guacwin-installer-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $installerStaging -Force | Out-Null
Copy-Item (Join-Path $payload "*") $installerStaging -Recurse -Force
Copy-Item (Join-Path $root "installer\guacwin.nsi") $installerStaging -Force
Copy-Item (Join-Path $root "installer\guacwin-user.nsi") $installerStaging -Force
Copy-Item (Join-Path $root "installer\lang") (Join-Path $installerStaging "lang") -Recurse -Force
Copy-Item (Join-Path $root "installer\licenses") (Join-Path $installerStaging "licenses") -Recurse -Force
Copy-Item (Join-Path $root "installer\build-installer.ps1") $installerStaging -Force
foreach ($setup in @($setupName, $setupUserName)) {
    if (Test-Path (Join-Path $dist $setup)) {
        Copy-Item (Join-Path $dist $setup) (Join-Path $installerStaging $setup) -Force
    }
}
$installerZip = Join-Path $dist $installerZipName
if (Test-Path $installerZip) { Remove-Item $installerZip -Force }
Compress-Archive -Path $installerStaging -DestinationPath $installerZip -CompressionLevel Optimal
Write-Host ("    {0} ({1:N1} MB)" -f $installerZipName, ((Get-Item $installerZip).Length / 1MB))
Remove-Item $installerStaging -Recurse -Force

# Full source
$sourceStaging = Join-Path $env:TEMP ("guacwin-source-" + [guid]::NewGuid().ToString("N"))
$sourceRoot = Join-Path $sourceStaging "guacamole-windows-native"
New-Item -ItemType Directory -Path $sourceRoot -Force | Out-Null
foreach ($name in @("README.md", "LICENSE", "VERSION", "CHANGELOG.md", "THIRD-PARTY-NOTICES.md",
        "go.mod", ".gitignore", ".gitattributes", "src", "assets", "vm", "scripts",
        "installer", "portable", "wiki", "docs", "build")) {
    $from = Join-Path $root $name
    if (Test-Path $from) {
        Copy-Item $from (Join-Path $sourceRoot $name) -Recurse -Force
    }
}
# Never ship downloaded runtimes or user data in the source archive.
foreach ($junk in @("runtime", "data", "config\guacwin.json")) {
    $path = Join-Path $sourceRoot $junk
    if (Test-Path $path) { Remove-Item $path -Recurse -Force }
}
$sourceZip = Join-Path $dist $sourceZipName
if (Test-Path $sourceZip) { Remove-Item $sourceZip -Force }
Compress-Archive -Path $sourceRoot -DestinationPath $sourceZip -CompressionLevel Optimal
Write-Host ("    {0} ({1:N1} MB)" -f $sourceZipName, ((Get-Item $sourceZip).Length / 1MB))
Remove-Item $sourceStaging -Recurse -Force

Write-Host ""
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  完了しました。dist フォルダーを確認してください。" -ForegroundColor Green
Get-ChildItem $dist -File | Sort-Object Name | ForEach-Object {
    Write-Host ("    {0,-32} {1,8:N1} MB" -f $_.Name, ($_.Length / 1MB))
}
