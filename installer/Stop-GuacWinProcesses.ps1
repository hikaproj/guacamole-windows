#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin のサービスと実行中のプロセスを停止します。

.DESCRIPTION
    インストールの上書きとアンインストールの直前に呼び出します。
    停止できなかったものがあっても終了コードは 0 です (呼び出し側が削除を
    再試行します)。

    -Root を指定すると、そのフォルダーの runtime\qemu と runtime\jre から
    起動している QEMU と java.exe だけを停止します。他の用途で動いている
    QEMU や Java は止めません。

.PARAMETER Root
    GuacWin のインストール先。

.PARAMETER RemoveService
    Windows サービスの登録 (GuacWin) も削除します。

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File installer\Stop-GuacWinProcesses.ps1 -Root "C:\Program Files\GuacWin" -RemoveService
#>
[CmdletBinding()]
param(
    [string]$Root = "",
    [switch]$RemoveService,
    [int]$TimeoutSeconds = 25
)

$ErrorActionPreference = "Continue"
Set-StrictMode -Version 2.0
$LASTEXITCODE = 0

function Write-Line {
    param([string]$Message)
    Write-Host $Message
}

function Get-ExecutablePath {
    param($ProcessObject)
    $path = ""
    try {
        $value = $ProcessObject.ExecutablePath
        if ($null -ne $value) {
            $path = [string]$value
        }
    }
    catch {
        $path = ""
    }
    return $path
}

function Stop-MatchingProcess {
    param(
        [string]$Name,
        [string]$PathPrefix,
        [string]$Label
    )
    $targets = @()
    try {
        $targets = @(Get-CimInstance -ClassName Win32_Process -Filter ("Name='" + $Name + "'") -ErrorAction SilentlyContinue)
    }
    catch {
        $targets = @()
    }
    if ($targets.Count -eq 0) {
        return
    }
    foreach ($item in $targets) {
        if ($null -eq $item) {
            continue
        }
        if ($PathPrefix -ne "") {
            $path = Get-ExecutablePath $item
            if ($path -eq "") {
                continue
            }
            if (-not $path.StartsWith($PathPrefix, [System.StringComparison]::OrdinalIgnoreCase)) {
                continue
            }
        }
        $processId = 0
        try {
            $processId = [int]$item.ProcessId
        }
        catch {
            $processId = 0
        }
        if ($processId -le 0) {
            continue
        }
        try {
            Stop-Process -Id $processId -Force -ErrorAction Stop
            Write-Line ("    停止: {0} (PID {1})" -f $Label, $processId)
        }
        catch {
            Write-Line ("    [!] {0} (PID {1}) を停止できませんでした: {2}" -f $Label, $processId, $_.Exception.Message)
        }
    }
}

if ($Root -ne "") {
    try {
        $Root = [System.IO.Path]::GetFullPath($Root)
    }
    catch {
        $Root = ""
    }
}

# ---------------------------------------------------------------------------
# 1. Windows サービス
# ---------------------------------------------------------------------------
$exe = ""
if ($Root -ne "") {
    $exe = Join-Path $Root "guacwin.exe"
}
if ($exe -ne "" -and (Test-Path -LiteralPath $exe)) {
    Write-Line "[*] Windows サービスを停止しています"
    & $exe service stop 2>&1 | Out-Null
    if ($RemoveService) {
        & $exe service uninstall 2>&1 | Out-Null
    }
}

$service = @(Get-Service -Name "GuacWin" -ErrorAction SilentlyContinue)
if ($service.Count -gt 0) {
    if ($service[0].Status -ne "Stopped") {
        & sc.exe stop "GuacWin" | Out-Null
    }
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline) {
        $service = @(Get-Service -Name "GuacWin" -ErrorAction SilentlyContinue)
        if ($service.Count -eq 0) {
            break
        }
        if ($service[0].Status -eq "Stopped") {
            break
        }
        Start-Sleep -Milliseconds 300
    }
    if ($RemoveService) {
        Write-Line "[*] Windows サービスの登録を削除しています"
        & sc.exe delete "GuacWin" | Out-Null
    }
}

# ---------------------------------------------------------------------------
# 2. プロセス (コンソール / トレイは名前で、QEMU と Java はパスで判定)
# ---------------------------------------------------------------------------
Write-Line "[*] 実行中のプロセスを停止しています"
Stop-MatchingProcess -Name "guacwin.exe" -PathPrefix "" -Label "guacwin.exe"
Stop-MatchingProcess -Name "guacwin-tray.exe" -PathPrefix "" -Label "guacwin-tray.exe"

if ($Root -ne "") {
    Stop-MatchingProcess -Name "qemu-system-x86_64.exe" -PathPrefix (Join-Path $Root "runtime\qemu") -Label "qemu-system-x86_64.exe"
    Stop-MatchingProcess -Name "java.exe" -PathPrefix (Join-Path $Root "runtime\jre") -Label "java.exe"
}

# 終了を待つ (ファイルのロックが外れるまで少し時間がかかる)
$names = @("guacwin.exe", "guacwin-tray.exe")
$deadline = (Get-Date).AddSeconds($TimeoutSeconds)
while ((Get-Date) -lt $deadline) {
    $remaining = 0
    foreach ($name in $names) {
        $processName = [System.IO.Path]::GetFileNameWithoutExtension($name)
        $list = @(Get-Process -Name $processName -ErrorAction SilentlyContinue)
        $remaining = $remaining + $list.Count
    }
    if ($remaining -eq 0) {
        break
    }
    Start-Sleep -Milliseconds 300
}

foreach ($name in $names) {
    $processName = [System.IO.Path]::GetFileNameWithoutExtension($name)
    $list = @(Get-Process -Name $processName -ErrorAction SilentlyContinue)
    if ($list.Count -gt 0) {
        & taskkill.exe /IM $name /F | Out-Null
    }
}

# QEMU and the JVM can take a moment to release their files; stop anything
# that is still there and give Windows time to close the handles.
if ($Root -ne "") {
    Stop-MatchingProcess -Name "qemu-system-x86_64.exe" -PathPrefix (Join-Path $Root "runtime\qemu") -Label "qemu-system-x86_64.exe"
    Stop-MatchingProcess -Name "java.exe" -PathPrefix (Join-Path $Root "runtime\jre") -Label "java.exe"
}
Start-Sleep -Milliseconds 500

Write-Line "[OK] 停止処理が完了しました。"
exit 0
