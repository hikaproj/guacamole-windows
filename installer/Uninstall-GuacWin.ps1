#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin をアンインストールします。

.DESCRIPTION
    サービスとファイアウォール規則を削除し、ショートカット、インストール先の
    ファイル、レジストリの登録情報を削除します。設定と実行環境
    (%ProgramData%\GuacWin) は既定で残します。削除する場合は -RemoveData を
    指定してください。

.PARAMETER Root
    インストール先。省略時はレジストリから読み取ります。

.PARAMETER RemoveData
    %ProgramData%\GuacWin (設定・ダウンロード済みの実行環境) も削除します。
#>
[CmdletBinding()]
param(
    [string]$Root = "",
    [switch]$RemoveData
)

$ErrorActionPreference = "Continue"
Set-StrictMode -Version 2.0

function Test-Admin {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

if (-not (Test-Admin)) {
    Write-Host "[NG] 管理者権限が必要です。PowerShell を「管理者として実行」してください。" -ForegroundColor Red
    exit 1
}

$uninstallKey = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin"
if ($Root -eq "") {
    if (Test-Path $uninstallKey) {
        $Root = (Get-ItemProperty -Path $uninstallKey -Name "InstallLocation" -ErrorAction SilentlyContinue).InstallLocation
    }
    if (-not $Root -or $Root -eq "") {
        $Root = Join-Path $env:ProgramFiles "GuacWin"
    }
}
$Root = [System.IO.Path]::GetFullPath($Root)

Write-Host ""
Write-Host "  GuacWin アンインストーラ" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  インストール先: $Root"
Write-Host ""
$confirm = Read-Host "アンインストールを実行しますか? [y/N]"
if ($confirm -notmatch "^[yY]") {
    Write-Host "中止しました。"
    exit 0
}

$exe = Join-Path $Root "guacwin.exe"
if (Test-Path $exe) {
    Write-Host "[*] サービスを停止しています" -ForegroundColor Cyan
    & $exe service stop | Out-Null
    & $exe service uninstall | Out-Null
}

Write-Host "[*] 実行中のプロセスを停止しています" -ForegroundColor Cyan
& taskkill /IM guacwin.exe /F 2>$null | Out-Null
& taskkill /IM guacwin-tray.exe /F 2>$null | Out-Null

Write-Host "[*] ファイアウォール規則を削除しています" -ForegroundColor Cyan
& netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)" 2>$null | Out-Null

Write-Host "[*] ショートカットを削除しています" -ForegroundColor Cyan
$programs = [Environment]::GetFolderPath("Programs")
$menuDir = Join-Path $programs "GuacWin"
if (Test-Path $menuDir) {
    Remove-Item -Path $menuDir -Recurse -Force
}
$desktopLink = Join-Path ([Environment]::GetFolderPath("Desktop")) "GuacWin.lnk"
if (Test-Path $desktopLink) { Remove-Item -Path $desktopLink -Force }
$startupLink = Join-Path ([Environment]::GetFolderPath("Startup")) "GuacWin.lnk"
if (Test-Path $startupLink) { Remove-Item -Path $startupLink -Force }

Write-Host "[*] レジストリを削除しています" -ForegroundColor Cyan
if (Test-Path $uninstallKey) { Remove-Item -Path $uninstallKey -Recurse -Force }
$appPathKey = "HKLM:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe"
if (Test-Path $appPathKey) { Remove-Item -Path $appPathKey -Recurse -Force }

Write-Host "[*] ファイルを削除しています" -ForegroundColor Cyan
if (Test-Path $Root) {
    Remove-Item -Path $Root -Recurse -Force -ErrorAction SilentlyContinue
}

$dataDir = Join-Path $env:ProgramData "GuacWin"
if (Test-Path $dataDir) {
    if ($RemoveData) {
        Remove-Item -Path $dataDir -Recurse -Force -ErrorAction SilentlyContinue
        Write-Host "[OK] 設定と実行環境も削除しました: $dataDir" -ForegroundColor Green
    }
    else {
        Write-Host "[!] 設定と実行環境は残しています: $dataDir" -ForegroundColor Yellow
        Write-Host "    完全に削除するには -RemoveData を付けて再実行してください。"
    }
}

Write-Host ""
Write-Host "  アンインストールが完了しました。" -ForegroundColor Green
exit 0
