<#
.SYNOPSIS
    OpenVPN 公式の TAP-Windows ドライバを取得して導入します。

.DESCRIPTION
    GuacWin の単独 IP (ブリッジ / TAP) モードには TAP アダプターが必要です。
    このスクリプトは OpenVPN が公開している署名済みインストーラーを HTTPS で
    取得し、SHA-256 を確認してから /S (サイレント) で実行します。

    既に TAP アダプターがある場合は何もしません (-Force で再導入)。
    管理者でない場合は、UAC の確認を出してから同じスクリプトを管理者として
    実行し直します。

.PARAMETER Force
    TAP アダプターが既にあっても、ドライバを入れ直します。

.PARAMETER Quiet
    進行メッセージを画面に出しません (終了コードだけを返します)。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\Install-TapDriver.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\Install-TapDriver.ps1 -Force
#>
[CmdletBinding()]
param(
    [switch]$Force,
    [switch]$Quiet
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

# Everything this script prints is read by GuacWin, which expects UTF-8. A
# Japanese adapter name otherwise arrives as code page 932 bytes and is shown
# as broken characters (and never matches what QEMU needs).
try {
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
}
catch {
}
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)

$DriverVersion = "9.24.7-I601-Win10"
$DriverFile = "tap-windows-" + $DriverVersion + ".exe"
$DriverUrl = "https://build.openvpn.net/downloads/releases/" + $DriverFile
$DriverSha256 = "1c44e77ab148ddfb174de8041100efc38c4f23500183faff88f9badac5782e3c"
$DriverSize = 605592

$script:LogFile = ""
$script:LogReady = $false

# TLS 1.2 (and 1.3 when .NET knows it). Some embedded Windows images only
# enable SSL 3.0, which every download server refuses.
$script:TlsProtocols = [Net.SecurityProtocolType]::Tls12
if ([Enum]::GetNames([Net.SecurityProtocolType]) -contains "Tls13") {
    $script:TlsProtocols = $script:TlsProtocols -bor [Net.SecurityProtocolType]::Tls13
}
[Net.ServicePointManager]::SecurityProtocol = $script:TlsProtocols

function Write-Say {
    param([string]$Text)
    if (-not $Quiet) {
        Write-Host ("  " + $Text)
    }
    if ($script:LogReady) {
        try {
            Add-Content -LiteralPath $script:LogFile -Value ((Get-Date).ToString("yyyy-MM-dd HH:mm:ss") + " " + $Text) -Encoding UTF8
        }
        catch {
        }
    }
}

function Initialize-Log {
    try {
        $dir = Join-Path $env:ProgramData "GuacWin\logs"
        if (-not (Test-Path -LiteralPath $dir)) {
            New-Item -ItemType Directory -Path $dir -Force | Out-Null
        }
        $script:LogFile = Join-Path $dir "tap-driver.log"
        $script:LogReady = $true
    }
    catch {
        $script:LogReady = $false
    }
}

function Test-IsAdmin {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Get-TapAdapters {
    $names = @()
    $filter = "TAP-Windows|TAP-Win32|Wintun|OpenVPN"
    try {
        $items = @()
        if (Get-Command Get-NetAdapter -ErrorAction SilentlyContinue) {
            $items = @(Get-NetAdapter -IncludeHidden -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceDescription -match $filter })
            foreach ($item in $items) {
                $names += [string]$item.Name
            }
        }
        if ($names.Count -eq 0) {
            if (Get-Command Get-CimInstance -ErrorAction SilentlyContinue) {
                $items = @(Get-CimInstance -ClassName Win32_NetworkAdapter -ErrorAction Stop | Where-Object { $_.NetConnectionID -and ($_.Name -match $filter) })
            }
            else {
                $items = @(Get-WmiObject -Class Win32_NetworkAdapter -ErrorAction Stop | Where-Object { $_.NetConnectionID -and ($_.Name -match $filter) })
            }
            foreach ($item in $items) {
                $names += [string]$item.NetConnectionID
            }
        }
    }
    catch {
        Write-Say ("TAP アダプターを列挙できません: " + $_.Exception.Message)
    }
    return $names
}

# QEMU's Windows TAP backend reads the connection name in the ANSI code page
# and compares it with strcmp against its UTF-8 command line, so only printable
# ASCII names can be opened. A Japanese Windows names the adapter "ローカル
# エリア接続" or "イーサネット 2", which QEMU then fails to open.
function Test-AsciiName {
    param([string]$Name)
    if ([string]::IsNullOrWhiteSpace($Name)) {
        return $false
    }
    if ($Name.Contains(",")) {
        return $false
    }
    return ($Name -match "^[\x20-\x7E]+$")
}

function Get-AsciiTapName {
    param([string[]]$Names)
    $target = "GuacWin-TAP"
    $taken = @($Names | ForEach-Object { $_.ToLowerInvariant() })
    if ($taken -notcontains $target.ToLowerInvariant()) {
        return $target
    }
    for ($i = 2; $i -lt 100; $i++) {
        $candidate = $target + "-" + $i
        if ($taken -notcontains $candidate.ToLowerInvariant()) {
            return $candidate
        }
    }
    return $target
}

# Renames the TAP adapter when its connection name cannot be used by QEMU and
# returns the names Windows then reports. The driver is bound to the adapter,
# not to its name, so an existing bridge keeps working across the rename.
function Rename-TapAdapterIfNeeded {
    $names = @(Get-TapAdapters)
    if ($names.Count -eq 0) {
        return $names
    }
    foreach ($name in $names) {
        if (Test-AsciiName $name) {
            return $names
        }
    }
    $target = Get-AsciiTapName -Names $names
    if (-not (Get-Command Rename-NetAdapter -ErrorAction SilentlyContinue)) {
        Write-Say ("TAP アダプター名「" + $names[0] + "」は QEMU が開けません。Windows の「ネットワーク接続」で " + $target + " に変更してください。")
        return $names
    }
    try {
        Rename-NetAdapter -Name $names[0] -NewName $target -ErrorAction Stop
        Write-Say ("TAP アダプター名を「" + $names[0] + "」から「" + $target + "」に変更しました (QEMU が開ける半角の名前)。")
    }
    catch {
        Write-Say ("TAP アダプター名を変更できません: " + $_.Exception.Message)
        Write-Say ("Windows の「ネットワーク接続」で " + $names[0] + " を " + $target + " に変更してください。")
    }
    return @(Get-TapAdapters)
}

function Get-Sha256 {
    param([string]$Path)
    if (Get-Command Get-FileHash -ErrorAction SilentlyContinue) {
        return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLower()
    }
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $bytes = $sha.ComputeHash($stream)
    }
    finally {
        $stream.Close()
        $sha.Dispose()
    }
    $text = ""
    foreach ($b in $bytes) {
        $text += $b.ToString("x2")
    }
    return $text
}

function Save-Driver {
    param([string]$Destination)
    $dir = Split-Path -Parent $Destination
    if (-not (Test-Path -LiteralPath $dir)) {
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
    }
    $tmp = $Destination + ".part"
    if (Test-Path -LiteralPath $tmp) {
        Remove-Item -LiteralPath $tmp -Force
    }
    Write-Say ("TAP-Windows ドライバをダウンロードしています: " + $DriverUrl)
    Invoke-WebRequest -Uri $DriverUrl -OutFile $tmp -UseBasicParsing -TimeoutSec 300
    $hash = Get-Sha256 -Path $tmp
    if ($hash -ne $DriverSha256) {
        Remove-Item -LiteralPath $tmp -Force
        throw "TAP-Windows ドライバの SHA-256 が一致しません (取得した値: $hash)。改ざんか破損の可能性があるため中止しました。"
    }
    Move-Item -LiteralPath $tmp -Destination $Destination -Force
}

function Get-DriverFile {
    $dir = Join-Path $env:ProgramData "GuacWin\tap"
    $file = Join-Path $dir $DriverFile
    if (Test-Path -LiteralPath $file) {
        $size = (Get-Item -LiteralPath $file).Length
        if (($size -eq $DriverSize) -and ((Get-Sha256 -Path $file) -eq $DriverSha256)) {
            Write-Say ("取得済みのインストーラーを使用します: " + $file)
            return $file
        }
        Remove-Item -LiteralPath $file -Force
    }
    Save-Driver -Destination $file
    Write-Say ("取得しました (SHA-256 一致): " + $file)
    return $file
}

function Test-DriverSignature {
    param([string]$Path)
    if (-not (Get-Command Get-AuthenticodeSignature -ErrorAction SilentlyContinue)) {
        Write-Say "署名は確認できません (Get-AuthenticodeSignature がありません)。SHA-256 は一致しています"
        return
    }
    $signature = Get-AuthenticodeSignature -LiteralPath $Path
    $status = [string]$signature.Status
    if ($status -eq "Valid") {
        Write-Say ("署名を確認しました: " + $signature.SignerCertificate.Subject)
        return
    }
    if (($status -eq "NotSigned") -or ($status -eq "HashMismatch")) {
        throw ("TAP-Windows ドライバの署名が不正です (" + $status + ")。導入を中止しました。")
    }
    Write-Say ("署名の状態: " + $status + " (SHA-256 は一致しているため続行します)")
}

function Invoke-DriverInstaller {
    param([string]$Path)
    Write-Say "TAP-Windows ドライバをサイレント インストールしています (/S)"
    $process = Start-Process -FilePath $Path -ArgumentList "/S" -Wait -PassThru
    if ($process.ExitCode -ne 0) {
        throw ("TAP-Windows ドライバのインストールに失敗しました (終了コード " + $process.ExitCode + ")")
    }
    Write-Say "インストールが完了しました"
}

Initialize-Log

try {
    $existing = @(Get-TapAdapters)
    if (($existing.Count -gt 0) -and (-not $Force)) {
        Write-Say ("TAP アダプターは既にあります: " + ($existing -join ", "))
        if (Test-IsAdmin) {
            # An adapter installed by an earlier version may still carry a
            # Japanese name that QEMU cannot open.
            $existing = @(Rename-TapAdapterIfNeeded)
            if ($existing.Count -gt 0) {
                Write-Say ("使用する TAP アダプター: " + ($existing -join ", "))
            }
        }
        exit 0
    }

    if (-not (Test-IsAdmin)) {
        Write-Say "TAP ドライバの導入には管理者権限が必要です。UAC の確認で「はい」を押してください"
        $scriptPath = $PSCommandPath
        if ([string]::IsNullOrEmpty($scriptPath)) {
            # Windows PowerShell 2.0 has no $PSCommandPath.
            $scriptPath = $MyInvocation.MyCommand.Path
        }
        $arguments = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ("`"" + $scriptPath + "`""))
        if ($Force) {
            $arguments += "-Force"
        }
        if ($Quiet) {
            $arguments += "-Quiet"
        }
        $elevated = Start-Process -FilePath "powershell.exe" -ArgumentList $arguments -Verb RunAs -Wait -PassThru
        exit $elevated.ExitCode
    }

    $file = Get-DriverFile
    Test-DriverSignature -Path $file
    Invoke-DriverInstaller -Path $file

    $adapters = @()
    for ($i = 0; $i -lt 30; $i++) {
        $adapters = @(Get-TapAdapters)
        if ($adapters.Count -gt 0) {
            break
        }
        Start-Sleep -Seconds 2
    }
    if ($adapters.Count -gt 0) {
        $adapters = @(Rename-TapAdapterIfNeeded)
        Write-Say ("TAP アダプター: " + ($adapters -join ", "))
        exit 0
    }
    Write-Say "ドライバは導入されましたが、TAP アダプターが見つかりません。Windows の「ネットワーク接続」を確認してください。"
    exit 3
}
catch {
    Write-Say ("エラー: " + $_.Exception.Message)
    exit 1
}
