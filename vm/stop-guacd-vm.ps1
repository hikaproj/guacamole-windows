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
    [switch]$Force
)

$ErrorActionPreference = "Continue"
Set-StrictMode -Version 2.0

$processes = @(Get-Process -Name "qemu-system-x86_64" -ErrorAction SilentlyContinue)
if ($processes.Count -eq 0) {
    Write-Host "起動中の guacd アプライアンスはありません。"
    exit 0
}

foreach ($proc in $processes) {
    Write-Host "停止しています: PID $($proc.Id)"
    if ($Force) {
        Stop-Process -Id $proc.Id -Force
    }
    else {
        & taskkill.exe /PID $proc.Id /T /F | Out-Null
    }
}

Start-Sleep -Milliseconds 500
$remaining = @(Get-Process -Name "qemu-system-x86_64" -ErrorAction SilentlyContinue)
if ($remaining.Count -eq 0) {
    Write-Host "[OK] 停止しました。" -ForegroundColor Green
    exit 0
}
Write-Host "[!] まだ $($remaining.Count) 個のプロセスが残っています。" -ForegroundColor Yellow
exit 1
