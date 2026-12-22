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

    パスで判定できない場合 (別のアカウントで動くサービスなど) は
    CommandLine で照合し、それでも分からないときは GuacWin が使うポート
    (34822 / 38080 / 38005 / 38180) の持ち主を調べます。qemu-system-x86_64.exe
    がこれらのポートを持っていれば GuacWin のものとみなして停止します。

.PARAMETER Root
    GuacWin のインストール先。

.PARAMETER RemoveService
    Windows サービスの登録 (GuacWin) も削除します。

.PARAMETER TimeoutSeconds
    終了を待つ秒数。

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

# The host ports GuacWin listens on. The old process that keeps one of them is
# what makes the next start fail with
# "Could not set up host forwarding rule" or "Address already in use".
$script:GuacWinPorts = @(34822, 38080, 38005, 38180, 39080)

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

# The command line starts with the executable path, so it can stand in when
# ExecutablePath is empty (a process of another account, a service).
function Get-CommandLine {
    param($ProcessObject)
    try {
        $value = $ProcessObject.CommandLine
        if ($null -ne $value) {
            return [string]$value
        }
    }
    catch {
    }
    return ""
}

function Test-PathMatch {
    param(
        [string]$Path,
        [string]$CommandLine,
        [string]$PathPrefix,
        [string[]]$PathContains
    )
    $candidates = @()
    if ($Path -ne "") { $candidates += $Path }
    if ($CommandLine -ne "") { $candidates += $CommandLine }
    foreach ($candidate in $candidates) {
        $normalised = $candidate.Replace("/", "\")
        if ($PathPrefix -ne "" -and $normalised.StartsWith($PathPrefix.Replace("/", "\"), [System.StringComparison]::OrdinalIgnoreCase)) {
            return $true
        }
        foreach ($needle in $PathContains) {
            if ($needle -eq "") { continue }
            if ($normalised.IndexOf($needle.Replace("/", "\"), [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
                return $true
            }
        }
    }
    return $false
}

function Stop-MatchingProcess {
    param(
        [string]$Name,
        [string]$PathPrefix,
        [string]$Label,
        [string[]]$PathContains = @()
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
        if ($PathPrefix -ne "" -or $PathContains.Count -gt 0) {
            $path = Get-ExecutablePath $item
            $commandLine = ""
            if ($path -eq "") {
                $commandLine = Get-CommandLine $item
            }
            if (-not (Test-PathMatch -Path $path -CommandLine $commandLine -PathPrefix $PathPrefix -PathContains $PathContains)) {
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

# Get-NetTCPConnection exists on Windows 8 and later; netstat is the fallback.
function Get-PortOwnerProcess {
    param([int]$Port)
    try {
        $connections = @(Get-NetTCPConnection -LocalPort $Port -ErrorAction Stop)
        foreach ($connection in $connections) {
            if ($null -eq $connection) { continue }
            if ($connection.State -ne "Listen") { continue }
            $ownerId = [int]$connection.OwningProcess
            if ($ownerId -gt 0) { return $ownerId }
        }
    }
    catch {
    }
    try {
        $lines = @(& netstat.exe -ano -p tcp 2>$null)
        foreach ($line in $lines) {
            $fields = @(([string]$line) -split "\s+" | Where-Object { $_ -ne "" })
            if ($fields.Count -lt 5) { continue }
            if ($fields[0] -ne "TCP") { continue }
            $endpoint = [string]$fields[1]
            $colon = $endpoint.LastIndexOf(":")
            if ($colon -lt 0) { continue }
            $portText = $endpoint.Substring($colon + 1)
            if ($portText -ne [string]$Port) { continue }
            $ownerId = 0
            try {
                $ownerId = [int]$fields[$fields.Count - 1]
            }
            catch {
                $ownerId = 0
            }
            if ($ownerId -gt 0) { return $ownerId }
        }
    }
    catch {
    }
    return 0
}

function Get-ProcessDetails {
    param([int]$ProcessId)
    $name = ""
    $path = ""
    try {
        $process = @(Get-CimInstance -ClassName Win32_Process -Filter ("ProcessId=" + $ProcessId) -ErrorAction SilentlyContinue)
        if ($process.Count -gt 0 -and $null -ne $process[0]) {
            $name = [string]$process[0].Name
            $path = Get-ExecutablePath $process[0]
        }
    }
    catch {
    }
    if ($name -eq "") {
        try {
            $process = Get-Process -Id $ProcessId -ErrorAction SilentlyContinue
            if ($null -ne $process) {
                $name = [string]$process.ProcessName + ".exe"
            }
        }
        catch {
        }
    }
    return @{ Name = $name; Path = $path }
}

# Anything GuacWin left behind on its ports is stopped here even when its path
# could not be compared (an older installation, a service of another account).
function Stop-PortOwners {
    param([string]$RootPath)
    foreach ($port in $script:GuacWinPorts) {
        $ownerId = Get-PortOwnerProcess -Port $port
        if ($ownerId -le 0) {
            continue
        }
        $details = Get-ProcessDetails -ProcessId $ownerId
        $name = [string]$details.Name
        $path = [string]$details.Path
        $ours = $false
        if ($name -eq "qemu-system-x86_64.exe") {
            $ours = $true
        }
        elseif ($name -eq "java.exe") {
            if ($path -eq "") {
                $ours = $false
            }
            elseif (Test-PathMatch -Path $path -CommandLine "" -PathPrefix "" -PathContains @("\runtime\jre\", "\GuacWin\")) {
                $ours = $true
            }
        }
        if ($ours) {
            try {
                Stop-Process -Id $ownerId -Force -ErrorAction Stop
                Write-Line ("    停止: ポート {0} を使用していた {1} (PID {2})" -f $port, $name, $ownerId)
            }
            catch {
                Write-Line ("    [!] ポート {0} の {1} (PID {2}) を停止できませんでした: {3}" -f $port, $name, $ownerId, $_.Exception.Message)
            }
        }
        else {
            Write-Line ("    [!] ポート {0} は {1} (PID {2}) が使用中です。GuacWin 以外のプロセスは停止しません。" -f $port, $name, $ownerId)
        }
    }
}

if ($Root -ne "") {
    try {
        $Root = [System.IO.Path]::GetFullPath($Root).TrimEnd("\")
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
    Stop-MatchingProcess -Name "qemu-system-x86_64.exe" -PathPrefix (Join-Path $Root "runtime\qemu") `
        -PathContains @("\runtime\qemu\", "\GuacWin\runtime\qemu\") -Label "qemu-system-x86_64.exe"
    Stop-MatchingProcess -Name "java.exe" -PathPrefix (Join-Path $Root "runtime\jre") `
        -PathContains @("\runtime\jre\") -Label "java.exe"
}
else {
    # No root: only the GuacWin layout is known, so match the folders by name.
    Stop-MatchingProcess -Name "qemu-system-x86_64.exe" -PathPrefix "" `
        -PathContains @("\GuacWin\runtime\qemu\") -Label "qemu-system-x86_64.exe"
    Stop-MatchingProcess -Name "java.exe" -PathPrefix "" `
        -PathContains @("\GuacWin\runtime\jre\") -Label "java.exe"
}

# 終了を待つ (ファイルのロックが外れるまで少し時間がかかる)
$names = @("guacwin.exe", "guacwin-tray.exe", "guacwin-autostart.exe")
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
    Stop-MatchingProcess -Name "qemu-system-x86_64.exe" -PathPrefix (Join-Path $Root "runtime\qemu") `
        -PathContains @("\runtime\qemu\", "\GuacWin\runtime\qemu\") -Label "qemu-system-x86_64.exe"
    Stop-MatchingProcess -Name "java.exe" -PathPrefix (Join-Path $Root "runtime\jre") `
        -PathContains @("\runtime\jre\") -Label "java.exe"
}

# A process that has just exited can still hold its image file for a moment.
# The installer replaces these files right after this script, and a locked file
# is what used to show "Error opening file for writing" during an update.
function Wait-FileUnlocked {
    param(
        [string[]]$Paths,
        [int]$TimeoutSeconds
    )
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    $locked = @($Paths)
    while ($locked.Count -gt 0 -and (Get-Date) -lt $deadline) {
        $still = @()
        foreach ($path in $locked) {
            if (-not (Test-Path -LiteralPath $path)) { continue }
            try {
                $stream = [System.IO.File]::Open($path, [System.IO.FileMode]::Open, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None)
                $stream.Close()
                $stream.Dispose()
            }
            catch {
                $still += $path
            }
        }
        $locked = $still
        if ($locked.Count -gt 0) { Start-Sleep -Milliseconds 300 }
    }
    foreach ($path in $locked) {
        Write-Line ("    [!] まだ書き込めません: {0}" -f $path)
    }
    return ($locked.Count -eq 0)
}

if ($Root -ne "") {
    Write-Line "[*] ファイルのロックが外れるのを待っています"
    $targets = @(
        (Join-Path $Root "guacwin.exe"),
        (Join-Path $Root "guacwin-tray.exe"),
        (Join-Path $Root "guacwin-autostart.exe"),
        (Join-Path $Root "runtime\tomcat\bin\bootstrap.jar"),
        (Join-Path $Root "runtime\tomcat\webapps\guacamole.war"),
        (Join-Path $Root "runtime\jre\bin\java.exe")
    )
    if (Wait-FileUnlocked -Paths $targets -TimeoutSeconds $TimeoutSeconds) {
        Write-Line "    [OK] 上書きできる状態になりました"
    }
}

# Final sweep: whatever still holds a GuacWin port is asked to leave.
Write-Line "[*] GuacWin のポートを確認しています"
Stop-PortOwners -RootPath $Root
Start-Sleep -Milliseconds 500
Stop-PortOwners -RootPath $Root
Start-Sleep -Milliseconds 500

foreach ($port in $script:GuacWinPorts) {
    $ownerId = Get-PortOwnerProcess -Port $port
    if ($ownerId -gt 0) {
        $details = Get-ProcessDetails -ProcessId $ownerId
        Write-Line ("    [!] ポート {0} はまだ {1} (PID {2}) が使用中です。" -f $port, $details.Name, $ownerId)
    }
}

Write-Line "[OK] 停止処理が完了しました。"
exit 0
