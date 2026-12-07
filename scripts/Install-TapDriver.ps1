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
        exit 0
    }

    if (-not (Test-IsAdmin)) {
        Write-Say "TAP ドライバの導入には管理者権限が必要です。UAC の確認で「はい」を押してください"
        $arguments = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ("`"" + $PSCommandPath + "`""))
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
