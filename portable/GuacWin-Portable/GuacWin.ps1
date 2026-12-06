#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin ポータブル版のランチャーです。レジストリを書かず、管理者権限も不要です。

.DESCRIPTION
    このフォルダー (GuacWin-Portable) をそのまま任意の場所に置いて使います。
    設定・VM の状態は .\data\、ログは .\logs\ に保存されます。

    動作:
      1. GuacWin-Portable.exe (guacwin.exe のコピー) があればそれを使います
      2. 無ければ PowerShell 実装の簡易ランチャーとして動作します

.PARAMETER Action
    console (既定) / tray / start / stop / status / open / setup / doctor

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File GuacWin.ps1 console
#>
[CmdletBinding()]
param(
    [ValidateSet("console", "tray", "start", "stop", "status", "open", "setup", "doctor", "vm-prepare")]
    [string]$Action = "console",
    [switch]$NoBrowser,
    [switch]$NoAutostart,
    [int]$Port = 0
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

$here = $PSScriptRoot
$exe = Join-Path $here "GuacWin-Portable.exe"
if (-not (Test-Path $exe)) {
    $exe = Join-Path $here "guacwin.exe"
}

$exeArgs = @()
switch ($Action) {
    "console" { $exeArgs = @("console") }
    "tray" { $exeArgs = @("tray") }
    "vm-prepare" { $exeArgs = @("vm", "prepare") }
    default { $exeArgs = @($Action) }
}
$exeArgs += @("--root", $here)
if ($NoBrowser) { $exeArgs += "--no-browser" }
if ($NoAutostart) { $exeArgs += "--no-autostart" }
if ($Port -gt 0) { $exeArgs += @("--port", "$Port") }

if (Test-Path $exe) {
    & $exe @exeArgs
    exit $LASTEXITCODE
}

# --- fallback: PowerShell only launcher -----------------------------------
Write-Host ""
Write-Host "  GuacWin ポータブル版" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  GuacWin-Portable.exe が見つかりません。" -ForegroundColor Yellow
Write-Host ""
Write-Host "  このフォルダーには実行ファイル (guacwin.exe) を置く必要があります。"
Write-Host "  ビルド済みの配布物 (GuacWin-Portable.zip) を使うか、"
Write-Host "  scripts\build-launcher.ps1 でビルドして guacwin.exe をこのフォルダーにコピーしてください。"
Write-Host ""
Write-Host "  必要な実行環境 (Guacamole / Tomcat / JRE / QEMU) は次のコマンドで取得します:"
Write-Host "    powershell -ExecutionPolicy Bypass -File ..\scripts\fetch-runtime.ps1 -Root `"$here`""

$runtime = Join-Path $here "runtime"
$checks = @(
    @{ Name = "guacwin.exe"; Path = (Join-Path $here "guacwin.exe") },
    @{ Name = "Tomcat"; Path = (Join-Path $runtime "tomcat\bin\bootstrap.jar") },
    @{ Name = "JRE"; Path = (Join-Path $runtime "jre\bin\java.exe") },
    @{ Name = "guacamole.war"; Path = (Join-Path $runtime "tomcat\webapps\guacamole.war") },
    @{ Name = "QEMU"; Path = (Join-Path $runtime "qemu\qemu-system-x86_64.exe") },
    @{ Name = "guacd initramfs"; Path = (Join-Path $runtime "vm\guacd-initramfs.cpio.gz") }
)
Write-Host ""
Write-Host "  現在の状態:"
foreach ($item in $checks) {
    $mark = "NG"
    if (Test-Path $item.Path) { $mark = "OK" }
    Write-Host ("    [{0}] {1}" -f $mark, $item.Name)
}
exit 1
