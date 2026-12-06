#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin の実行環境 (Apache Guacamole / Tomcat / JRE / QEMU / Alpine) を取得します。

.DESCRIPTION
    公式配布物だけをダウンロードして runtime\ 配下に配置します。
    WSL も Docker も使いません。管理者権限は不要です (Program Files 以外に置く場合)。

    取得するもの:
      1. guacamole-<version>.war      Apache Guacamole 本体 (Tomcat にデプロイ)
      2. apache-tomcat-9.0.x          サーブレットコンテナ (Windows 用 zip)
      3. Eclipse Temurin JRE 21       Java 実行環境
      4. QEMU for Windows             guacd アプライアンス用の仮想マシン
      5. Alpine netboot カーネル + initramfs を組み込んだ guacd アプライアンス

.PARAMETER Root
    GuacWin のインストール先。既定はこのスクリプトの親フォルダーです。

.PARAMETER Force
    既に取得済みでも再ダウンロードします。

.PARAMETER SkipQemu
    QEMU の取得を省略します (既にインストール済みの場合)。

.PARAMETER SkipAppliance
    guacd アプライアンスの作成を省略します。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\fetch-runtime.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\fetch-runtime.ps1 -Root D:\GuacWin -Force
#>
[CmdletBinding()]
param(
    [string]$Root = "",
    [switch]$Force,
    [switch]$SkipTomcat,
    [switch]$SkipJava,
    [switch]$SkipQemu,
    [switch]$SkipGuacamole,
    [switch]$SkipAppliance,
    [string]$GuacamoleVersion = "1.6.0",
    [string]$TomcatVersion = "",
    [string]$JavaVersion = "21",
    [string]$QemuUrl = ""
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$LASTEXITCODE = 0
$script:Failures = 0

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "[*] $Message" -ForegroundColor Cyan
}

function Write-Ok {
    param([string]$Message)
    Write-Host "[OK] $Message" -ForegroundColor Green
}

function Write-Warn2 {
    param([string]$Message)
    Write-Host "[!] $Message" -ForegroundColor Yellow
}

function Write-Err {
    param([string]$Message)
    Write-Host "[NG] $Message" -ForegroundColor Red
    $script:Failures++
}

# Invoke-WebRequest returns a string on Windows PowerShell 5.1, but a byte[]
# when a response is decoded as binary. Every text response goes through this.
function ConvertTo-Text {
    param($Content)
    if ($null -eq $Content) {
        return ""
    }
    if ($Content -is [byte[]]) {
        return [System.Text.Encoding]::UTF8.GetString($Content)
    }
    return [string]$Content
}

# A pipeline that yields one item hands back a bare string, and $x[-1] would
# then index the characters. Always wrap results in @().
function Get-LastItem {
    param($Items, [string]$Fallback)
    $list = @($Items)
    if ($list.Count -eq 0) {
        return $Fallback
    }
    return [string]$list[$list.Count - 1]
}

function Resolve-Root {
    param([string]$Requested)
    if ($Requested -ne "") {
        return (ConvertTo-AbsolutePath $Requested)
    }
    $scriptDir = Split-Path -Parent $PSScriptRoot
    return (ConvertTo-AbsolutePath $scriptDir)
}

function ConvertTo-AbsolutePath {
    param([string]$Path)
    if ([System.IO.Path]::IsPathRooted($Path)) {
        return [System.IO.Path]::GetFullPath($Path)
    }
    return [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $Path))
}

function Get-File {
    param(
        [Parameter(Mandatory = $true)][string]$Url,
        [Parameter(Mandatory = $true)][string]$Destination,
        [string]$Sha512Url = "",
        [switch]$AllowSmall
    )
    $dir = Split-Path -Parent $Destination
    if (-not (Test-Path $dir)) {
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
    }
    if ((Test-Path $Destination) -and (-not $Force)) {
        $size = (Get-Item $Destination).Length
        if ($AllowSmall -or $size -gt 1048576) {
            Write-Ok "取得済み: $(Split-Path -Leaf $Destination) ($([math]::Round($size / 1MB, 1)) MB)"
            return $true
        }
    }

    $temp = "$Destination.part"
    if (Test-Path $temp) { Remove-Item $temp -Force }
    Write-Host "    ダウンロード: $Url"
    $progress = $ProgressPreference
    try {
        $ProgressPreference = "SilentlyContinue"
        Invoke-WebRequest -Uri $Url -OutFile $temp -UseBasicParsing -TimeoutSec 1800
    }
    catch {
        if (Test-Path $temp) { Remove-Item $temp -Force }
        throw "ダウンロードに失敗しました: $Url`n$($_.Exception.Message)"
    }
    finally {
        $ProgressPreference = $progress
    }

    $size = (Get-Item $temp).Length
    if ((-not $AllowSmall) -and $size -lt 1024) {
        Remove-Item $temp -Force
        throw "応答が小さすぎます ($size バイト): $Url"
    }

    if ($Sha512Url -ne "") {
        try {
            $response = Invoke-WebRequest -Uri $Sha512Url -UseBasicParsing -TimeoutSec 120
            $expected = ConvertTo-Text $response.Content
            $expected = $expected.Trim()
            $expected = ($expected -split "\s+")[0].ToLower()
            $actual = (Get-FileHash -Path $temp -Algorithm SHA512).Hash.ToLower()
            if ($expected -ne $actual) {
                Remove-Item $temp -Force
                throw "SHA-512 が一致しません: $Url"
            }
            Write-Host "    SHA-512 検証: OK" -ForegroundColor DarkGray
        }
        catch {
            if ($_.Exception.Message -like "*SHA-512*") { throw }
            Write-Warn2 "SHA-512 を検証できませんでした (続行します): $Url"
        }
    }

    Move-Item -Path $temp -Destination $Destination -Force
    Write-Ok "取得: $(Split-Path -Leaf $Destination) ($([math]::Round($size / 1MB, 1)) MB)"
    return $true
}

function Expand-ZipArchive {
    param(
        [Parameter(Mandatory = $true)][string]$ZipPath,
        [Parameter(Mandatory = $true)][string]$Destination
    )
    if (Test-Path $Destination) {
        Remove-Item $Destination -Recurse -Force
    }
    New-Item -ItemType Directory -Path $Destination -Force | Out-Null
    Write-Host "    展開: $(Split-Path -Leaf $ZipPath)"
    Expand-Archive -Path $ZipPath -DestinationPath $Destination -Force
}

function Move-SingleChild {
    param(
        [Parameter(Mandatory = $true)][string]$Source,
        [Parameter(Mandatory = $true)][string]$Destination
    )
    $children = @(Get-ChildItem -Path $Source)
    if ($children.Count -eq 1 -and $children[0].PSIsContainer) {
        Move-Item -Path $children[0].FullName -Destination $Destination -Force
        Remove-Item $Source -Recurse -Force
    }
    else {
        if (Test-Path $Destination) { Remove-Item $Destination -Recurse -Force }
        Move-Item -Path $Source -Destination $Destination -Force
    }
}

function Resolve-TomcatVersion {
    param([string]$Requested)
    if ($Requested -ne "") { return $Requested }
    try {
        $response = Invoke-WebRequest -Uri "https://dlcdn.apache.org/tomcat/tomcat-9/" -UseBasicParsing -TimeoutSec 120
        $html = ConvertTo-Text $response.Content
        $found = @([regex]::Matches($html, "v(9\.0\.\d+)/"))
        if ($found.Count -gt 0) {
            $versions = @($found | ForEach-Object { $_.Groups[1].Value } | Sort-Object { [version]$_ })
            return (Get-LastItem $versions "9.0.124")
        }
    }
    catch {
        Write-Warn2 "Tomcat の最新版を確認できませんでした: $($_.Exception.Message)"
    }
    return "9.0.124"
}

function Resolve-QemuUrl {
    param([string]$Requested)
    if ($Requested -ne "") { return (ConvertTo-Text $Requested).Trim() }
    try {
        $response = Invoke-WebRequest -Uri "https://qemu.weilnetz.de/w64/" -UseBasicParsing -TimeoutSec 120
        $index = ConvertTo-Text $response.Content
        $years = @([regex]::Matches($index, "(20\d\d)/") | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
        $latestYear = Get-LastItem $years ""
        if ($latestYear -ne "") {
            $response = Invoke-WebRequest -Uri "https://qemu.weilnetz.de/w64/$latestYear/" -UseBasicParsing -TimeoutSec 120
            $listing = ConvertTo-Text $response.Content
            $builds = @([regex]::Matches($listing, "(qemu-w64-setup-\d+\.exe)") | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
            $latestBuild = Get-LastItem $builds ""
            if ($latestBuild -ne "") {
                return "https://qemu.weilnetz.de/w64/$latestYear/$latestBuild"
            }
        }
    }
    catch {
        Write-Warn2 "QEMU の最新版を確認できませんでした: $($_.Exception.Message)"
    }
    return "https://qemu.weilnetz.de/w64/2026/qemu-w64-setup-20261205.exe"
}

function Resolve-SdlUrl {
    try {
        $release = Invoke-RestMethod -Uri "https://api.github.com/repos/libsdl-org/SDL/releases/latest" `
            -Headers @{ "User-Agent" = "GuacWin" } -TimeoutSec 60
        $assets = @()
        if ($null -ne $release) {
            $assets = @($release.assets)
        }
        $asset = @($assets | Where-Object { $_.name -match "win32-x64\.zip$" }) | Select-Object -First 1
        if ($null -ne $asset -and $asset.name -ne "") { return [string]$asset.browser_download_url }
    }
    catch {
        Write-Warn2 "SDL3 の最新版を確認できませんでした: $($_.Exception.Message)"
    }
    return "https://github.com/libsdl-org/SDL/releases/download/release-3.4.22/SDL3-3.4.22-win32-x64.zip"
}

function Find-ChildFile {
    param([string]$Dir, [string]$Name)
    if (-not (Test-Path $Dir)) { return $null }
    $hit = Get-ChildItem -Path $Dir -Recurse -Filter $Name -File -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($hit) { return $hit.FullName }
    return $null
}

function Repair-Qemu {
    # The official QEMU for Windows build links SDL3 dynamically even when
    # "-display none" is used, and it expects its firmware files relative to
    # the executable (or -L). Missing either makes qemu-system-x86_64.exe exit
    # immediately, which looked like "guacd never answers" on a real machine.
    param([Parameter(Mandatory = $true)][string]$TargetDir)

    $exe = Join-Path $TargetDir "qemu-system-x86_64.exe"
    if (-not (Test-Path $exe)) {
        Write-Err "QEMU の実行ファイルが見つかりません: $exe"
        return $false
    }

    $sdl = Join-Path $TargetDir "SDL3.dll"
    if (-not (Test-Path $sdl)) {
        $found = Find-ChildFile -Dir $TargetDir -Name "SDL3.dll"
        if ($found) {
            Copy-Item -Path $found -Destination $sdl -Force
            Write-Ok "SDL3.dll を配置しました (同梱ファイルから): $sdl"
        }
        else {
            try {
                $sdlUrl = Resolve-SdlUrl
                $zipName = Split-Path -Leaf $sdlUrl
                $zipPath = Join-Path $script:CacheDir $zipName
                Get-File -Url $sdlUrl -Destination $zipPath -AllowSmall | Out-Null
                $staging = Join-Path $script:Runtime "sdl3-staging"
                Expand-ZipArchive -ZipPath $zipPath -Destination $staging
                $found = Find-ChildFile -Dir $staging -Name "SDL3.dll"
                if (-not $found) { throw "SDL3.dll がアーカイブ内に見つかりません: $zipName" }
                Copy-Item -Path $found -Destination $sdl -Force
                Remove-Item $staging -Recurse -Force -ErrorAction SilentlyContinue
                Remove-Item $zipPath -Force -ErrorAction SilentlyContinue
                Write-Ok "SDL3.dll を取得して配置しました: $sdl"
            }
            catch {
                Write-Err "SDL3.dll を用意できませんでした: $($_.Exception.Message)"
                return $false
            }
        }
    }
    else {
        Write-Ok "SDL3.dll は配置済みです"
    }

    $firmware = @("bios-256k.bin", "linuxboot_dma.bin", "kvmvapic.bin")
    foreach ($name in $firmware) {
        $dest = Join-Path $TargetDir $name
        if (Test-Path $dest) { continue }
        $found = Find-ChildFile -Dir $TargetDir -Name $name
        if ($found) {
            Copy-Item -Path $found -Destination $dest -Force
            Write-Ok "ファームウェアを配置しました: $name"
            continue
        }
        $url = "https://gitlab.com/qemu-project/qemu/-/raw/master/pc-bios/$name"
        try {
            Get-File -Url $url -Destination $dest -AllowSmall | Out-Null
            Write-Ok "ファームウェアを取得しました: $name"
        }
        catch {
            Write-Err "ファームウェア $name を取得できませんでした: $($_.Exception.Message)"
            return $false
        }
    }

    try {
        $version = (& $exe --version 2>&1 | Select-Object -First 1)
        if ($LASTEXITCODE -ne 0) {
            throw "終了コード $LASTEXITCODE ($version)"
        }
        Write-Ok "QEMU の起動を確認しました: $version"
        return $true
    }
    catch {
        Write-Err "QEMU を起動できません: $($_.Exception.Message)"
        return $false
    }
}

function Install-Qemu {
    param(
        [Parameter(Mandatory = $true)][string]$Url,
        [Parameter(Mandatory = $true)][string]$TargetDir
    )
    $fileName = Split-Path -Leaf $Url
    $cache = Join-Path $script:CacheDir $fileName

    if ((Test-Path (Join-Path $TargetDir "qemu-system-x86_64.exe")) -and (-not $Force)) {
        Write-Ok "QEMU はインストール済みです: $TargetDir"
        Repair-Qemu -TargetDir $TargetDir | Out-Null
        return
    }
    Get-File -Url $Url -Destination $cache -AllowSmall | Out-Null
    if ($Force -and (Test-Path $TargetDir)) {
        Write-Host "    既存の QEMU を削除して入れ直します: $TargetDir"
        try {
            Remove-Item $TargetDir -Recurse -Force
        }
        catch {
            Write-Warn2 "既存の QEMU を削除できませんでした (起動中の可能性があります): $($_.Exception.Message)"
        }
    }
    New-Item -ItemType Directory -Path $TargetDir -Force | Out-Null

    Write-Host "    QEMU を $TargetDir に展開しています (数分かかることがあります)"
    $sevenZip = Get-Command "7z.exe" -ErrorAction SilentlyContinue
    if ($sevenZip) {
        & $sevenZip.Source "x" $cache "-o$TargetDir" "-y" | Out-Null
    }
    else {
        # The official QEMU for Windows package is an NSIS installer; /S runs it
        # silently and /D selects the target folder (must be the last argument,
        # unquoted).
        # Keep /D as one unquoted tail: NSIS reads the rest of the command line
        # as the folder, spaces and all.
        $proc = Start-Process -FilePath $cache -ArgumentList "/S /D=$TargetDir" -Wait -PassThru
        if ($proc.ExitCode -ne 0) {
            throw "QEMU のセットアップが終了コード $($proc.ExitCode) で失敗しました"
        }
    }
    # The NSIS based installer returns before the files are all on disk.
    $exe = Join-Path $TargetDir "qemu-system-x86_64.exe"
    $deadline = (Get-Date).AddSeconds(120)
    while (-not (Test-Path $exe) -and ((Get-Date) -lt $deadline)) {
        Start-Sleep -Milliseconds 500
    }
    if (-not (Test-Path $exe)) {
        throw "QEMU の実行ファイルが見つかりません: $TargetDir"
    }
    Write-Ok "QEMU を配置しました: $TargetDir"
}

# ---------------------------------------------------------------------------
# main
# ---------------------------------------------------------------------------
Write-Host ""
Write-Host "  GuacWin 実行環境セットアップ" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray

$script:Root = Resolve-Root $Root
$script:Runtime = Join-Path $script:Root "runtime"
$script:CacheDir = Join-Path $script:Runtime "cache"
$script:TomcatHome = Join-Path $script:Runtime "tomcat"
$script:JreHome = Join-Path $script:Runtime "jre"
$script:QemuHome = Join-Path $script:Runtime "qemu"
$script:VMDir = Join-Path $script:Runtime "vm"

Write-Host "  インストール先: $($script:Root)"
foreach ($d in @($script:Root, $script:Runtime, $script:CacheDir, $script:VMDir)) {
    if (-not (Test-Path $d)) {
        New-Item -ItemType Directory -Path $d -Force | Out-Null
    }
}

# 1. Apache Tomcat 9 (先に展開しないと後の配置物ごと消える)
if (-not $SkipTomcat) {
    Write-Step "Apache Tomcat (Windows x64 zip)"
    $version = (ConvertTo-Text (Resolve-TomcatVersion $TomcatVersion)).Trim()
    $zipName = "apache-tomcat-$version-windows-x64.zip"
    $url = "https://dlcdn.apache.org/tomcat/tomcat-9/v$version/bin/$zipName"
    $zipPath = Join-Path $script:CacheDir $zipName
    try {
        Get-File -Url $url -Destination $zipPath -Sha512Url "$url.sha512" | Out-Null
        $staging = Join-Path $script:Runtime "tomcat-staging"
        Expand-ZipArchive -ZipPath $zipPath -Destination $staging
        if (Test-Path $script:TomcatHome) {
            Remove-Item $script:TomcatHome -Recurse -Force
        }
        Move-SingleChild -Source $staging -Destination $script:TomcatHome
        Remove-Item $zipPath -Force
        Write-Ok "Tomcat $version を配置しました: $($script:TomcatHome)"
    }
    catch {
        Write-Err $_.Exception.Message
    }
}

# 2. Apache Guacamole web application (Tomcat 展開後に webapps へ配置)
if (-not $SkipGuacamole) {
    Write-Step "Apache Guacamole $GuacamoleVersion (guacamole.war)"
    $warDir = Join-Path $script:TomcatHome "webapps"
    $warPath = Join-Path $warDir "guacamole.war"
    $base = "https://archive.apache.org/dist/guacamole/$GuacamoleVersion/binary"
    try {
        Get-File -Url "$base/guacamole-$GuacamoleVersion.war" -Destination $warPath `
            -Sha512Url "$base/guacamole-$GuacamoleVersion.war.sha512" | Out-Null
    }
    catch {
        Write-Err $_.Exception.Message
    }
}

# 3. A JRE (Temurin 21)
if (-not $SkipJava) {
    Write-Step "Eclipse Temurin JRE $JavaVersion"
    $javaExe = Join-Path $script:JreHome "bin\java.exe"
    if ((Test-Path $javaExe) -and (-not $Force)) {
        Write-Ok "JRE は取得済みです: $($script:JreHome)"
    }
    else {
        $url = "https://api.adoptium.net/v3/binary/latest/$JavaVersion/ga/windows/x64/jre/hotspot/normal/eclipse"
        $zipPath = Join-Path $script:CacheDir "temurin-jre-$JavaVersion-x64.zip"
        try {
            Get-File -Url $url -Destination $zipPath | Out-Null
            $staging = Join-Path $script:Runtime "jre-staging"
            Expand-ZipArchive -ZipPath $zipPath -Destination $staging
            if (Test-Path $script:JreHome) {
                Remove-Item $script:JreHome -Recurse -Force
            }
            Move-SingleChild -Source $staging -Destination $script:JreHome
            Remove-Item $zipPath -Force
            Write-Ok "JRE を配置しました: $($script:JreHome)"
        }
        catch {
            Write-Err $_.Exception.Message
        }
    }
}

# 4. QEMU
if (-not $SkipQemu) {
    Write-Step "QEMU for Windows"
    try {
        $resolved = Resolve-QemuUrl $QemuUrl
        Write-Host "    使用するビルド: $(Split-Path -Leaf $resolved)"
        Install-Qemu -Url $resolved -TargetDir $script:QemuHome
        if (-not (Repair-Qemu -TargetDir $script:QemuHome)) {
            Write-Err "QEMU を使える状態にできませんでした。runtime\qemu を確認してください。"
        }
    }
    catch {
        Write-Err $_.Exception.Message
    }
}

# 5. guacd appliance (Alpine kernel + initramfs)
$guacwin = Join-Path $script:Root "guacwin.exe"

# Program Files is read-only for a normal user, so an installation there keeps
# its writable state in ProgramData while runtime\ stays next to guacwin.exe
# (the program rebases those paths automatically).
$stateRoot = $script:Root
$programFiles = [Environment]::GetFolderPath("ProgramFiles")
$installed = Test-Path (Join-Path $script:Root ".installed")
if ($installed -or ($programFiles -ne "" -and $stateRoot.StartsWith($programFiles, [System.StringComparison]::OrdinalIgnoreCase))) {
    # An installed copy (marker written by the installer) always keeps its
    # writable state in ProgramData, whatever folder it was installed into.
    # The uninstaller asks before removing that folder.
    $stateRoot = Join-Path ([Environment]::GetFolderPath("CommonApplicationData")) "GuacWin"
    Write-Host "  設定とデータ: $stateRoot"
}

if (-not $SkipAppliance) {
    Write-Step "guacd アプライアンス (Alpine Linux + guacd)"
    if (Test-Path $guacwin) {
        $LASTEXITCODE = 0
        & $guacwin vm prepare --root $stateRoot
        if ($LASTEXITCODE -ne 0) {
            Write-Err "guacd アプライアンスの作成に失敗しました (終了コード $LASTEXITCODE)"
        }
        else {
            Write-Ok "guacd アプライアンスを準備しました"
        }
    }
    else {
        Write-Warn2 "guacwin.exe が見つかりません。先に scripts\build-launcher.ps1 を実行してください。"
        Write-Warn2 "アプライアンスは guacwin.exe の 'vm prepare' コマンドで作成します。"
    }
}

# 6. Guacamole の設定ファイル
if (Test-Path $guacwin) {
    Write-Step "設定ファイルの作成"
    if (-not (Test-Path $stateRoot)) {
        New-Item -ItemType Directory -Path $stateRoot -Force | Out-Null
    }
    $LASTEXITCODE = 0
    & $guacwin setup --root $stateRoot
    if ($LASTEXITCODE -ne 0) {
        Write-Err "設定ファイルの作成に失敗しました (終了コード $LASTEXITCODE)"
    }
    else {
        Write-Ok "設定ファイルを準備しました"
    }
}

# summary
Write-Host ""
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
if ($script:Failures -eq 0) {
    Write-Host "  完了しました。'guacwin console' で管理コンソールを起動してください。" -ForegroundColor Green
    Write-Host "  管理コンソール: http://127.0.0.1:38180/"
    exit 0
}
Write-Host "  $($script:Failures) 件の項目で失敗しました。上記のメッセージを確認してください。" -ForegroundColor Red
Write-Host "  LAN 環境によっては、プロキシ設定 (netsh winhttp) が必要な場合があります。"
exit 1
