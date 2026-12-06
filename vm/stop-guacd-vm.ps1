#Requires -Version 5.1
<#
.SYNOPSIS
    起動中の guacd アプライアンス (qemu-system-x86_64.exe) を停止します。

.DESCRIPTION
    管理コンソールを使わずに QEMU だけを止めたいときに使います。
    ゲストはステートレス (RAM ディスク) なので、停止しても失われるデータはありません。

.PARAMETER Force
    終了を待たずに強制終了します。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File vm\stop-guacd-vm.ps1
#>
[CmdletBinding()]
param(
    [switch]$Force,
    [string]$Root = ""
)

$ErrorActionPreference = "Continue"
Set-StrictMode -Version 2.0
$LASTEXITCODE = 0

if ($Root -eq "") {
    $Root = Split-Path -Parent $PSScriptRoot
}
$Root = [System.IO.Path]::GetFullPath($Root)
$qemuDir = Join-Path $Root "runtime\qemu"

# Only the QEMU instances that belong to this installation are stopped;
# another virtual machine on the same computer keeps running.
$targets = @()
try {
    $targets = @(Get-CimInstance -ClassName Win32_Process -Filter "Name='qemu-system-x86_64.exe'" -ErrorAction SilentlyContinue)
}
catch {
    $targets = @()
}
if ($targets.Count -eq 0) {
    Write-Host "起動中の guacd アプライアンスはありません。"
    exit 0
}

$stopped = 0
foreach ($proc in $targets) {
    if ($null -eq $proc) { continue }
    $processPath = ""
    try {
        if ($null -ne $proc.ExecutablePath) { $processPath = [string]$proc.ExecutablePath }
    }
    catch {
        $processPath = ""
    }
    if ($processPath -ne "" -and -not $processPath.StartsWith($qemuDir, [System.StringComparison]::OrdinalIgnoreCase)) {
        continue
    }
    $processId = [int]$proc.ProcessId
    Write-Host "停止しています: PID $processId"
    if ($Force) {
        Stop-Process -Id $processId -Force
    }
    else {
        & taskkill.exe /PID $processId /T /F | Out-Null
    }
    $stopped++
}

if ($stopped -eq 0) {
    Write-Host "このインストールの guacd アプライアンスは起動していません。"
    exit 0
}

Start-Sleep -Milliseconds 500
$remaining = @(Get-Process -Name "qemu-system-x86_64" -ErrorAction SilentlyContinue)
if ($remaining.Count -eq 0) {
    Write-Host "[OK] 停止しました。" -ForegroundColor Green
    exit 0
}
Write-Host "[!] まだ $($remaining.Count) 個のプロセスが残っています。" -ForegroundColor Yellow
exit 1
