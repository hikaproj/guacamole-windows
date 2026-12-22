#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin をアンインストールします。

.DESCRIPTION
    サービス、実行中のプロセス (QEMU と JRE を含む)、ファイアウォール規則、
    ショートカット、レジストリの登録情報、インストール先のファイルを削除します。

    GuacWin 1.0.0 / 1.0.1 / 1.0.2 / 1.0.3 / 1.0.4 / 1.0.5 / 1.0.6 / 1.0.7 のどれが入っていても実行できます。
    インストール先は -Root、レジストリの InstallLocation、既定の
    Program Files\GuacWin の順に探します。見つかったフォルダーが GuacWin の
    ものかどうかを確認してから削除します。

    設定と実行環境 (%ProgramData%\GuacWin) は既定で残します。削除する場合は
    -RemoveData を指定してください。対話なしで実行するには -Force を付けます。

.PARAMETER Root
    インストール先。省略した場合はレジストリと既定の場所から探します。

.PARAMETER RemoveData
    %ProgramData%\GuacWin (設定とダウンロード済みの実行環境) も削除します。

.PARAMETER Force
    確認の入力を省略します (-Yes でも同じ)。

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File installer\Uninstall-GuacWin.ps1 -Force

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File installer\Uninstall-GuacWin.ps1 -Root "C:\Program Files\GuacWin" -RemoveData -Force
#>
[CmdletBinding()]
param(
    [string]$Root = "",
    [switch]$RemoveData,
    [Alias("Yes", "y")]
    [switch]$Force
)

$ErrorActionPreference = "Continue"
Set-StrictMode -Version 2.0
$LASTEXITCODE = 0

# The script may live inside the installation folder; leave it before deleting.
if ($env:TEMP) {
    Set-Location -LiteralPath $env:TEMP
}

function Test-Admin {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Get-RegValue {
    param([string]$Path, [string]$Name)
    try {
        $item = Get-ItemProperty -Path $Path -Name $Name -ErrorAction Stop
    }
    catch {
        return ""
    }
    if ($null -eq $item) {
        return ""
    }
    $property = $item.PSObject.Properties[$Name]
    if ($null -eq $property) {
        return ""
    }
    if ($null -eq $property.Value) {
        return ""
    }
    return [string]$property.Value
}

function Test-GuacWinRoot {
    param([string]$Path)
    if ($Path -eq "") {
        return $false
    }
    foreach ($marker in @("guacwin.exe", "guacwin-tray.exe", ".installed", "installer\Uninstall-GuacWin.ps1", "scripts\fetch-runtime.ps1")) {
        if (Test-Path -LiteralPath (Join-Path $Path $marker)) {
            return $true
        }
    }
    if (Test-Path -LiteralPath (Join-Path $Path "runtime")) {
        return $true
    }
    return $false
}

function Test-SafeRoot {
    param([string]$Path)
    try {
        $full = [System.IO.Path]::GetFullPath($Path).TrimEnd("\")
    }
    catch {
        return $false
    }
    if ($full -eq "") {
        return $false
    }
    if ($full -match "^[A-Za-z]:$") {
        return $false
    }
    $parent = Split-Path -Parent $full
    if ($parent -eq "" -or $parent -eq $full) {
        return $false
    }
    return $true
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
    param([string]$Name, [string]$PathPrefix, [string]$Label, [string[]]$PathContains = @())
    $targets = @()
    try {
        $targets = @(Get-CimInstance -ClassName Win32_Process -Filter ("Name='" + $Name + "'") -ErrorAction SilentlyContinue)
    }
    catch {
        $targets = @()
    }
    foreach ($item in $targets) {
        if ($null -eq $item) {
            continue
        }
        if ($PathPrefix -ne "" -or $PathContains.Count -gt 0) {
            $path = Get-ExecutablePath $item
            $commandLine = ""
            if ($path -eq "") {
                # A service running as another account hides its path; the
                # command line starts with it and is often still readable.
                try {
                    if ($null -ne $item.CommandLine) { $commandLine = [string]$item.CommandLine }
                }
                catch {
                    $commandLine = ""
                }
                if ($commandLine -eq "") { continue }
            }
            $haystack = ($path + " " + $commandLine).Replace("/", "\")
            $matched = $false
            if ($PathPrefix -ne "" -and $haystack.StartsWith($PathPrefix.Replace("/", "\"), [System.StringComparison]::OrdinalIgnoreCase)) {
                $matched = $true
            }
            foreach ($needle in $PathContains) {
                if ($needle -eq "") { continue }
                if ($haystack.IndexOf($needle.Replace("/", "\"), [System.StringComparison]::OrdinalIgnoreCase) -ge 0) { $matched = $true }
            }
            if (-not $matched) { continue }
        }
        $processId = 0
        try { $processId = [int]$item.ProcessId } catch { $processId = 0 }
        if ($processId -le 0) { continue }
        try {
            Stop-Process -Id $processId -Force -ErrorAction Stop
            Write-Host ("    停止: {0} (PID {1})" -f $Label, $processId)
        }
        catch {
            Write-Host ("    [!] {0} (PID {1}) を停止できませんでした" -f $Label, $processId) -ForegroundColor Yellow
        }
    }
}

function Remove-DirectoryTree {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) {
        return
    }
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        Remove-Item -LiteralPath $Path -Recurse -Force -ErrorAction SilentlyContinue
        if (-not (Test-Path -LiteralPath $Path)) {
            return
        }
        Start-Sleep -Milliseconds 700
    }
    Write-Host "    [!] 削除できませんでした (再起動後に削除してください): $Path" -ForegroundColor Yellow
}

# ---------------------------------------------------------------------------
# 0. 管理者権限
# ---------------------------------------------------------------------------
if (-not (Test-Admin)) {
    Write-Host "[!] 管理者権限が必要です。管理者として起動し直します。" -ForegroundColor Yellow
    $arguments = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ("`"" + $PSCommandPath + "`""))
    if ($Root -ne "") {
        $arguments += @("-Root", ("`"" + $Root + "`""))
    }
    if ($RemoveData) { $arguments += "-RemoveData" }
    if ($Force) { $arguments += "-Force" }
    try {
        Start-Process -FilePath "powershell.exe" -Verb RunAs -ArgumentList $arguments | Out-Null
        exit 0
    }
    catch {
        Write-Host "[NG] 管理者として起動できませんでした: $($_.Exception.Message)" -ForegroundColor Red
        Write-Host "     PowerShell を右クリックして「管理者として実行」し、このスクリプトを指定してください。"
        exit 1
    }
}

# ---------------------------------------------------------------------------
# 1. インストール先を決める
# ---------------------------------------------------------------------------
$candidates = @()
if ($Root -ne "") {
    $candidates += $Root
}
foreach ($key in @(
        "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin")) {
    $value = Get-RegValue -Path $key -Name "InstallLocation"
    if ($value -ne "") {
        $candidates += $value
    }
}
$programFiles = [Environment]::GetFolderPath("ProgramFiles")
if ($programFiles -ne "") { $candidates += (Join-Path $programFiles "GuacWin") }
$programFilesX86 = [Environment]::GetFolderPath("ProgramFilesX86")
if ($programFilesX86 -ne "") { $candidates += (Join-Path $programFilesX86 "GuacWin") }

$installRoot = ""
$checked = @()
foreach ($candidate in $candidates) {
    if ($candidate -eq "") { continue }
    try {
        $full = [System.IO.Path]::GetFullPath($candidate).TrimEnd("\")
    }
    catch {
        continue
    }
    if ($checked -contains $full) { continue }
    $checked += $full
    if ((Test-Path -LiteralPath $full) -and (Test-GuacWinRoot -Path $full)) {
        $installRoot = $full
        break
    }
}
if ($installRoot -eq "" -and $Root -ne "") {
    $installRoot = $Root
}
if ($installRoot -eq "") {
    $installRoot = Join-Path $programFiles "GuacWin"
}

if (-not (Test-SafeRoot -Path $installRoot)) {
    Write-Host "[NG] 安全のため、このフォルダーは削除しません: $installRoot" -ForegroundColor Red
    Write-Host "     インストール先を -Root で指定してください。"
    exit 1
}
if (-not (Test-Path -LiteralPath $installRoot)) {
    Write-Host "[!] インストール先が見つかりません: $installRoot" -ForegroundColor Yellow
    Write-Host "     既に削除されている場合は、レジストリとショートカットだけを掃除します。"
}
elseif (-not (Test-GuacWinRoot -Path $installRoot)) {
    Write-Host "[NG] このフォルダーは GuacWin のインストール先ではないようです: $installRoot" -ForegroundColor Red
    Write-Host "     guacwin.exe / installer / runtime のどれもありません。中止します。"
    exit 1
}

$versionText = ""
$versionFile = Join-Path $installRoot "VERSION"
if (Test-Path -LiteralPath $versionFile) {
    try {
        $versionText = (Get-Content -LiteralPath $versionFile -Raw).Trim()
    }
    catch {
        $versionText = ""
    }
}

Write-Host ""
Write-Host "  GuacWin アンインストーラ" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  インストール先: $installRoot"
if ($versionText -ne "") {
    Write-Host "  バージョン    : $versionText"
}
Write-Host ""

if (-not $Force) {
    $confirm = Read-Host "アンインストールを実行しますか? [y/N]"
    if ($confirm -notmatch "^[yY]") {
        Write-Host "中止しました。"
        exit 0
    }
}

# ---------------------------------------------------------------------------
# 2. サービスとプロセスを停止
# ---------------------------------------------------------------------------
Write-Host "[*] サービスとプロセスを停止しています" -ForegroundColor Cyan
$exe = Join-Path $installRoot "guacwin.exe"
if (Test-Path -LiteralPath $exe) {
    & $exe service stop 2>&1 | Out-Null
    & $exe service uninstall 2>&1 | Out-Null
}
$service = @(Get-Service -Name "GuacWin" -ErrorAction SilentlyContinue)
if ($service.Count -gt 0) {
    & sc.exe stop "GuacWin" | Out-Null
    $deadline = (Get-Date).AddSeconds(20)
    while ((Get-Date) -lt $deadline) {
        $service = @(Get-Service -Name "GuacWin" -ErrorAction SilentlyContinue)
        if ($service.Count -eq 0) { break }
        if ($service[0].Status -eq "Stopped") { break }
        Start-Sleep -Milliseconds 300
    }
}
& sc.exe delete "GuacWin" 2>&1 | Out-Null

Stop-MatchingProcess -Name "guacwin.exe" -PathPrefix "" -Label "guacwin.exe"
Stop-MatchingProcess -Name "guacwin-tray.exe" -PathPrefix "" -Label "guacwin-tray.exe"
Stop-MatchingProcess -Name "qemu-system-x86_64.exe" -PathPrefix (Join-Path $installRoot "runtime\qemu") -PathContains @("\runtime\qemu\", "\GuacWin\runtime\qemu\") -Label "qemu-system-x86_64.exe"
Stop-MatchingProcess -Name "java.exe" -PathPrefix (Join-Path $installRoot "runtime\jre") -PathContains @("\runtime\jre\") -Label "java.exe"
Start-Sleep -Milliseconds 800

# コンソールが起動していない場合も、念のため名前で強制終了します。
foreach ($name in @("guacwin.exe", "guacwin-tray.exe")) {
    $processName = [System.IO.Path]::GetFileNameWithoutExtension($name)
    if (@(Get-Process -Name $processName -ErrorAction SilentlyContinue).Count -gt 0) {
        & taskkill.exe /IM $name /F 2>&1 | Out-Null
    }
}

# ---------------------------------------------------------------------------
# 3. ファイアウォール
# ---------------------------------------------------------------------------
Write-Host "[*] ファイアウォール規則を削除しています" -ForegroundColor Cyan
& netsh advfirewall firewall delete rule name="GuacWin (Guacamole HTTP)" 2>&1 | Out-Null

# ---------------------------------------------------------------------------
# 4. ショートカット (全ユーザーと現在のユーザーの両方)
# ---------------------------------------------------------------------------
Write-Host "[*] ショートカットを削除しています" -ForegroundColor Cyan
$programs = @()
if ($env:ProgramData) {
    $programs += (Join-Path $env:ProgramData "Microsoft\Windows\Start Menu\Programs")
}
$programs += [Environment]::GetFolderPath("Programs")
foreach ($programDir in $programs) {
    if ($programDir -eq "") { continue }
    Remove-DirectoryTree -Path (Join-Path $programDir "GuacWin")
}

$desktops = @()
if ($env:PUBLIC) {
    $desktops += (Join-Path $env:PUBLIC "Desktop")
}
$desktops += [Environment]::GetFolderPath("Desktop")
foreach ($desktop in $desktops) {
    if ($desktop -eq "") { continue }
    $link = Join-Path $desktop "GuacWin.lnk"
    if (Test-Path -LiteralPath $link) {
        Remove-Item -LiteralPath $link -Force -ErrorAction SilentlyContinue
    }
}

$startups = @()
if ($env:ProgramData) {
    $startups += (Join-Path $env:ProgramData "Microsoft\Windows\Start Menu\Programs\Startup")
}
$startups += [Environment]::GetFolderPath("Startup")
foreach ($startup in $startups) {
    if ($startup -eq "") { continue }
    $link = Join-Path $startup "GuacWin.lnk"
    if (Test-Path -LiteralPath $link) {
        Remove-Item -LiteralPath $link -Force -ErrorAction SilentlyContinue
    }
}

# ---------------------------------------------------------------------------
# 5. レジストリ (64 ビット / WOW6432Node / HKCU)
# ---------------------------------------------------------------------------
Write-Host "[*] レジストリの登録を削除しています" -ForegroundColor Cyan
foreach ($key in @(
        "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin",
        "HKLM:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe",
        "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe",
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\guacwin.exe")) {
    if (Test-Path -LiteralPath $key) {
        Remove-Item -LiteralPath $key -Recurse -Force -ErrorAction SilentlyContinue
    }
}

# ---------------------------------------------------------------------------
# 6. インストール先のファイル
# ---------------------------------------------------------------------------
Write-Host "[*] ファイルを削除しています: $installRoot" -ForegroundColor Cyan
foreach ($directory in @("runtime", "assets", "scripts", "vm", "wiki", "config", "data", "logs", "installer")) {
    Remove-DirectoryTree -Path (Join-Path $installRoot $directory)
}
foreach ($file in @("guacwin.exe", "guacwin-tray.exe", "README.md", "LICENSE", "VERSION", "CHANGELOG.md", "THIRD-PARTY-NOTICES.md", ".installed")) {
    $path = Join-Path $installRoot $file
    if (Test-Path -LiteralPath $path) {
        Remove-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue
    }
}
if (Test-Path -LiteralPath $installRoot) {
    Remove-Item -LiteralPath $installRoot -Force -ErrorAction SilentlyContinue
}
$leftover = @()
if (Test-Path -LiteralPath $installRoot) {
    $leftover = @(Get-ChildItem -LiteralPath $installRoot -Force -ErrorAction SilentlyContinue)
}
if ($leftover.Count -eq 0) {
    Write-Host "[OK] インストール先を削除しました: $installRoot" -ForegroundColor Green
}
else {
    Write-Host "[!] 次のファイルが残っています (使用中か権限がありません):" -ForegroundColor Yellow
    foreach ($item in $leftover) {
        Write-Host ("     " + $item.FullName)
    }
}

# ---------------------------------------------------------------------------
# 7. 設定と実行環境
# ---------------------------------------------------------------------------
$dataPath = ""
if ($env:ProgramData) {
    $dataPath = Join-Path $env:ProgramData "GuacWin"
}
if ($dataPath -ne "" -and (Test-Path -LiteralPath $dataPath) -and ($dataPath -ne $installRoot)) {
    if ($RemoveData) {
        Remove-DirectoryTree -Path $dataPath
        Write-Host "[OK] 設定と実行環境も削除しました: $dataPath" -ForegroundColor Green
    }
    else {
        Write-Host "[!] 設定と実行環境は残しています: $dataPath" -ForegroundColor Yellow
        Write-Host "    完全に削除するには -RemoveData を付けて再実行してください。"
    }
}

Write-Host ""
Write-Host "  アンインストールが完了しました。" -ForegroundColor Green
exit 0
