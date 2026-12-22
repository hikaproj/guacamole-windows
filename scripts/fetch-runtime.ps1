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

    既にインストール済みの Tomcat / JRE / QEMU / guacamole.war はそのまま使い、
    足りないファイルだけを補います。ダウンロードは 1 ファイルにつき 3 回まで
    自動で再試行します。既存のファイルが使用中でも、この実行環境の QEMU と
    java.exe を停止してから置き換えます。

    実行内容はすべてログに残ります。既定のログ:
      %ProgramData%\GuacWin\logs\fetch-runtime.log
    (-LogPath で変更できます。インストール版以外ではインストール先の
     logs\fetch-runtime.log になります。)

.PARAMETER Root
    GuacWin のインストール先。既定はこのスクリプトの親フォルダーです。

.PARAMETER Force
    既に取得済みでも再ダウンロードし、Tomcat / JRE を展開し直します。

.PARAMETER SkipQemu
    QEMU の取得を省略します (既にインストール済みの場合)。

.PARAMETER SkipAppliance
    guacd アプライアンスの作成を省略します。

.PARAMETER InstallTapDriver
    単独 IP (ブリッジ / TAP) モードに必要な TAP-Windows ドライバを導入します。
    OpenVPN 公式のインストーラーを取得して SHA-256 を確認し、/S で実行します。
    管理者でない場合は UAC の確認が開きます。

.PARAMETER LogPath
    ログの出力先。既定は %ProgramData%\GuacWin\logs\fetch-runtime.log です。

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
    [switch]$InstallTapDriver,
    [string]$GuacamoleVersion = "1.6.0",
    [string]$TomcatVersion = "",
    [string]$JavaVersion = "21",
    [string]$QemuUrl = "",
    [string]$LogPath = "",
    [string]$Proxy = "",
    [switch]$Offline
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0
# TLS 1.2 and, when the .NET Framework knows it, TLS 1.3. Some embedded
# Windows images only enable SSL 3.0 by default, which every download
# server refuses.
$script:TlsProtocols = [Net.SecurityProtocolType]::Tls12
if ([Enum]::GetNames([Net.SecurityProtocolType]) -contains "Tls13") {
    $script:TlsProtocols = $script:TlsProtocols -bor [Net.SecurityProtocolType]::Tls13
}
[Net.ServicePointManager]::SecurityProtocol = $script:TlsProtocols
[Net.ServicePointManager]::Expect100Continue = $false
if ($Proxy -ne "") {
    $script:WebProxy = New-Object System.Net.WebProxy($Proxy, $true)
    $script:WebProxy.UseDefaultCredentials = $true
    [System.Net.WebRequest]::DefaultWebProxy = $script:WebProxy
}

$LASTEXITCODE = 0
$script:Failures = 0
$script:LogFile = ""
$script:LogReady = $false
$script:StateRoot = ""

function Write-Log {
    param([string]$Text)
    if (-not $script:LogReady) {
        return
    }
    try {
        Add-Content -LiteralPath $script:LogFile -Value (("[" + (Get-Date).ToString("HH:mm:ss") + "] ") + $Text) -Encoding UTF8
    }
    catch {
        $script:LogReady = $false
    }
}

function Initialize-Log {
    param([string]$Path)
    $script:LogFile = $Path
    try {
        $dir = Split-Path -Parent $Path
        if ($dir -ne "" -and -not (Test-Path -LiteralPath $dir)) {
            New-Item -ItemType Directory -Path $dir -Force | Out-Null
        }
        $header = "GuacWin fetch-runtime log`r`nstarted: " + (Get-Date).ToString("s") + "`r`nroot: " + $script:Root + "`r`n"
        Set-Content -LiteralPath $Path -Value $header -Encoding UTF8
        $script:LogReady = $true
    }
    catch {
        $script:LogReady = $false
        $script:LogFile = ""
    }
}

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host "[*] $Message" -ForegroundColor Cyan
    Write-Log ("[*] " + $Message)
}

function Write-Ok {
    param([string]$Message)
    Write-Host "[OK] $Message" -ForegroundColor Green
    Write-Log ("[OK] " + $Message)
}

function Write-Warn2 {
    param([string]$Message)
    Write-Host "[!] $Message" -ForegroundColor Yellow
    Write-Log ("[!] " + $Message)
}

function Write-Err {
    param([string]$Message)
    Write-Host "[NG] $Message" -ForegroundColor Red
    Write-Log ("[NG] " + $Message)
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

function ConvertTo-AbsolutePath {
    param([string]$Path)
    if ([System.IO.Path]::IsPathRooted($Path)) {
        return [System.IO.Path]::GetFullPath($Path)
    }
    return [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $Path))
}

function Resolve-Root {
    param([string]$Requested)
    if ($Requested -ne "") {
        return (ConvertTo-AbsolutePath $Requested)
    }
    $scriptDir = Split-Path -Parent $PSScriptRoot
    return (ConvertTo-AbsolutePath $scriptDir)
}

# An installed copy keeps its writable state in %ProgramData%\GuacWin; the
# marker file written by the installer is the reliable sign for that, and a
# folder below Program Files is treated the same way.
function Get-StateRoot {
    param([string]$RootPath)
    $stateRoot = $RootPath
    $localAppData = [Environment]::GetFolderPath("LocalApplicationData")
    $userInstall = Test-Path -LiteralPath (Join-Path $RootPath ".userinstall")
    if ($userInstall) {
        # Per-user edition: every writable file belongs in the profile, and
        # nothing below ProgramData is ever touched.
        if ($localAppData -ne "" -and $null -ne $localAppData) {
            return (Join-Path $localAppData "GuacWin")
        }
        return $RootPath
    }
    $programFiles = [Environment]::GetFolderPath("ProgramFiles")
    $installed = Test-Path -LiteralPath (Join-Path $RootPath ".installed")
    if ($installed -or ($programFiles -ne "" -and $RootPath.StartsWith($programFiles, [System.StringComparison]::OrdinalIgnoreCase))) {
        $common = [Environment]::GetFolderPath("CommonApplicationData")
        if ($common -eq "" -or $null -eq $common) { $common = $env:ProgramData }
        if ($common -ne "" -and $null -ne $common) {
            $stateRoot = Join-Path $common "GuacWin"
        }
    }
    return $stateRoot
}

# Remove-Item -Recurse -Force fails while a file is still held open. Retry a
# few times and report whether the path is really gone.
function Remove-Path {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) {
        return $true
    }
    for ($attempt = 1; $attempt -le 5; $attempt++) {
        try {
            Remove-Item -LiteralPath $Path -Recurse -Force -ErrorAction Stop
        }
        catch {
            # Locked or read-only: wait and try again.
        }
        if (-not (Test-Path -LiteralPath $Path)) {
            return $true
        }
        Start-Sleep -Milliseconds (300 * $attempt)
    }
    return (-not (Test-Path -LiteralPath $Path))
}

# Copy the contents of Source into Destination, merging with what is there.
# Returns the paths that could not be copied: a silent -ErrorAction SilentlyContinue
# here used to leave a JRE without lib\jvm.cfg while bin\java.exe existed, which
# the next run then accepted as "already installed".
function Copy-Tree {
    param([string]$Source, [string]$Destination)
    $failed = @()
    if (-not (Test-Path -LiteralPath $Destination)) {
        New-Item -ItemType Directory -Path $Destination -Force | Out-Null
    }
    foreach ($child in @(Get-ChildItem -LiteralPath $Source -Force)) {
        $copied = $false
        for ($attempt = 1; $attempt -le 2; $attempt++) {
            try {
                Copy-Item -LiteralPath $child.FullName -Destination $Destination -Recurse -Force -ErrorAction Stop
                $copied = $true
                break
            }
            catch {
                Start-Sleep -Milliseconds (300 * $attempt)
            }
        }
        if (-not $copied) {
            $failed += [string]$child.FullName
            Write-Warn2 ("コピーできませんでした: " + $child.FullName)
        }
    }
    return $failed
}

# Move a folder out of the way when it cannot be deleted (a running java.exe or
# a virus scanner still holds a file). The original stays for the user to inspect.
function Remove-OrRename {
    param([Parameter(Mandatory = $true)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return $true }
    if (Remove-Path $Path) { return $true }
    $aside = $Path + ".incomplete-" + (Get-Date).ToString("yyyyMMdd-HHmmss")
    try {
        Move-Item -LiteralPath $Path -Destination $aside -Force -ErrorAction Stop
        Write-Warn2 ("使用中のため別名に退避しました: " + $Path + " -> " + $aside)
        return (-not (Test-Path -LiteralPath $Path))
    }
    catch {
        Write-Warn2 ("退避できませんでした: " + $Path + ": " + $_.Exception.Message)
        return $false
    }
}

# Lift the contents of a single nested folder one level up. An archive that was
# copied instead of moved, or a partly finished move, can leave
# runtime\jre\jdk-21.0.9-jre\bin\java.exe behind, which the path based checks
# would then never find again.
function Repair-SingleNest {
    param(
        [Parameter(Mandatory = $true)][string]$Target,
        [Parameter(Mandatory = $true)][string]$Required
    )
    if (-not (Test-Path -LiteralPath $Target)) { return $false }
    if (Test-Path -LiteralPath (Join-Path $Target $Required)) { return $true }
    $children = @(Get-ChildItem -LiteralPath $Target -Force -ErrorAction SilentlyContinue)
    $dirs = @($children | Where-Object { $null -ne $_ -and $_.PSIsContainer })
    if ($dirs.Count -ne 1) { return $false }
    $inner = [string]$dirs[0].FullName
    if (-not (Test-Path -LiteralPath (Join-Path $inner $Required))) { return $false }
    Write-Warn2 ("二重のフォルダーを修正しています: " + $inner + " -> " + $Target)
    foreach ($item in @(Get-ChildItem -LiteralPath $inner -Force)) {
        $destination = Join-Path $Target $item.Name
        if (Test-Path -LiteralPath $destination) {
            Remove-Path $destination | Out-Null
        }
        try {
            Move-Item -LiteralPath $item.FullName -Destination $destination -Force -ErrorAction Stop
        }
        catch {
            Write-Warn2 ("移動できませんでした: " + $item.FullName + ": " + $_.Exception.Message)
        }
    }
    Remove-Path $inner | Out-Null
    return (Test-Path -LiteralPath (Join-Path $Target $Required))
}

# Run `java -version` and report whether the JVM really started.
function Test-JavaRuns {
    param([Parameter(Mandatory = $true)][string]$JavaExe)
    if (-not (Test-Path -LiteralPath $JavaExe)) { return $false }
    $previous = $ErrorActionPreference
    $code = 1
    $output = ""
    $ErrorActionPreference = "Continue"
    try {
        $output = (& $JavaExe "-version" 2>&1 | Out-String)
        $code = $LASTEXITCODE
    }
    catch {
        return $false
    }
    finally {
        $ErrorActionPreference = $previous
    }
    if ($code -ne 0) { return $false }
    return ($output -match "version")
}

# A JRE is usable only when bin\java.exe, lib\jvm.cfg and a working `java -version`
# are all present. Testing java.exe alone is what let a half extracted JRE stay in
# place: Tomcat then died with
#   Error: could not open `...\runtime\jre\lib\jvm.cfg'
function Test-JavaHome {
    # $Home is a read-only automatic variable in PowerShell, so the folder is
    # called $JreDir.
    param([Parameter(Mandatory = $true)][string]$JreDir)
    $javaExe = Join-Path $JreDir "bin\java.exe"
    if (-not (Test-Path -LiteralPath $javaExe)) { return $false }
    if (-not (Test-Path -LiteralPath (Join-Path $JreDir "lib\jvm.cfg"))) { return $false }
    return (Test-JavaRuns -JavaExe $javaExe)
}

# Stop the QEMU and java.exe that belong to this installation. Other QEMU or
# Java processes on the machine are not touched. A running process keeps its
# files locked, which used to make the download step fail.
function Stop-OwnedProcesses {
    param([string]$RootPath)
    $targets = @(
        @{ Name = "qemu-system-x86_64.exe"; Prefix = (Join-Path $RootPath "runtime\qemu") },
        @{ Name = "java.exe"; Prefix = (Join-Path $RootPath "runtime\jre") }
    )
    foreach ($target in $targets) {
        $found = @()
        try {
            $found = @(Get-CimInstance -ClassName Win32_Process -Filter ("Name='" + $target.Name + "'") -ErrorAction SilentlyContinue)
        }
        catch {
            $found = @()
        }
        foreach ($item in $found) {
            if ($null -eq $item) {
                continue
            }
            $path = ""
            try {
                if ($null -ne $item.ExecutablePath) {
                    $path = [string]$item.ExecutablePath
                }
            }
            catch {
                $path = ""
            }
            if ($path -eq "" -or -not $path.StartsWith($target.Prefix, [System.StringComparison]::OrdinalIgnoreCase)) {
                continue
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
                Write-Host ("    停止: {0} (PID {1})" -f $target.Name, $processId)
                Write-Log ("停止: " + $target.Name + " (PID " + $processId + ")")
            }
            catch {
                Write-Warn2 ("{0} (PID {1}) を停止できませんでした: {2}" -f $target.Name, $processId, $_.Exception.Message)
            }
        }
    }
}

# Windows PowerShell 3.0 has no Expand-Archive and some embedded images ship a
# broken System.IO.Compression assembly. These helpers avoid both, use the
# system proxy (or -Proxy) and keep every download in an offline cache.
function Test-CommandAvailable {
    param([string]$Name)
    return ($null -ne (Get-Command $Name -ErrorAction SilentlyContinue))
}

function Get-WebClient {
    $client = New-Object System.Net.WebClient
    $client.Headers.Add("User-Agent", "GuacWin")
    if ($Proxy -ne "") {
        $client.Proxy = New-Object System.Net.WebProxy($Proxy, $true)
        $client.Proxy.UseDefaultCredentials = $true
    }
    else {
        try { $client.Proxy = [System.Net.WebRequest]::GetSystemWebProxy() } catch { }
    }
    try { $client.Proxy.Credentials = [System.Net.CredentialCache]::DefaultCredentials } catch { }
    return $client
}

function Get-WebText {
    param([string]$Uri, [int]$TimeoutSec = 120)
    if (Test-CommandAvailable "Invoke-WebRequest") {
        $params = @{ Uri = $Uri; UseBasicParsing = $true; TimeoutSec = $TimeoutSec }
        if ($Proxy -ne "") {
            $params["Proxy"] = $Proxy
            $params["ProxyUseDefaultCredentials"] = $true
        }
        $response = Invoke-WebRequest @params
        return (ConvertTo-Text $response.Content)
    }
    $client = Get-WebClient
    try { return $client.DownloadString($Uri) }
    finally { $client.Dispose() }
}

function Save-WebFile {
    param([string]$Uri, [string]$Path, [int]$TimeoutSec = 1800)
    if (Test-CommandAvailable "Invoke-WebRequest") {
        $params = @{ Uri = $Uri; OutFile = $Path; UseBasicParsing = $true; TimeoutSec = $TimeoutSec }
        if ($Proxy -ne "") {
            $params["Proxy"] = $Proxy
            $params["ProxyUseDefaultCredentials"] = $true
        }
        Invoke-WebRequest @params
        return
    }
    $client = Get-WebClient
    try { $client.DownloadFile($Uri, $Path) }
    finally { $client.Dispose() }
}

function Get-Sha512OfFile {
    param([string]$Path)
    if (Test-CommandAvailable "Get-FileHash") {
        return (Get-FileHash -Path $Path -Algorithm SHA512).Hash.ToLower()
    }
    $sha = [System.Security.Cryptography.SHA512]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try { $hash = $sha.ComputeHash($stream) }
    finally { $stream.Dispose(); $sha.Dispose() }
    return (($hash | ForEach-Object { $_.ToString("x2") }) -join "")
}

# Cache name: a short hash of the URL plus the file name, so two releases with
# the same file name never overwrite each other.
function Get-CachePath {
    param([string]$Uri)
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($Uri)
    $hash = [System.Security.Cryptography.SHA256]::Create().ComputeHash($bytes)
    $prefix = (($hash[0..3] | ForEach-Object { $_.ToString("x2") }) -join "")
    return (Join-Path (Join-Path $script:CacheDir "downloads") ($prefix + "-" + (Split-Path -Leaf $Uri)))
}

function Get-File {
    param(
        [Parameter(Mandatory = $true)][string]$Url,
        [Parameter(Mandatory = $true)][string]$Destination,
        [string]$Sha512Url = "",
        [switch]$AllowSmall
    )
    $dir = Split-Path -Parent $Destination
    if (-not (Test-Path -LiteralPath $dir)) {
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
    }
    $downloadCache = Join-Path $script:CacheDir "downloads"
    if (-not (Test-Path -LiteralPath $downloadCache)) {
        New-Item -ItemType Directory -Path $downloadCache -Force | Out-Null
    }
    $cacheFile = Get-CachePath $Url

    if ((Test-Path -LiteralPath $Destination) -and (-not $Force)) {
        $size = -1
        try {
            $item = Get-Item -LiteralPath $Destination -Force -ErrorAction Stop
            if (-not $item.PSIsContainer) {
                $size = [long]$item.Length
            }
        }
        catch {
            $size = -1
        }
        if ($size -ge 0 -and ($AllowSmall -or $size -gt 1048576)) {
            Write-Ok "取得済み: $(Split-Path -Leaf $Destination) ($([math]::Round($size / 1MB, 1)) MB)"
            return $true
        }
        Remove-Path $Destination | Out-Null
    }
    if (Test-Path -LiteralPath $Destination) {
        Remove-Path $Destination | Out-Null
    }
    if (Test-Path -LiteralPath $Destination) {
        throw "既存のファイルを置き換えられません (使用中): $Destination"
    }

    # Offline cache: a file fetched earlier can be reused when the machine has
    # no internet access (or the download server is unreachable). -Offline
    # makes the cache the only source.
    if ((-not $Force) -and (Test-Path -LiteralPath $cacheFile)) {
        $cacheSize = (Get-Item -LiteralPath $cacheFile).Length
        if ($AllowSmall -or $cacheSize -gt 1048576) {
            Copy-Item -LiteralPath $cacheFile -Destination $Destination -Force
            Write-Ok "キャッシュから配置: $(Split-Path -Leaf $Destination) ($([math]::Round($cacheSize / 1MB, 1)) MB)"
            Write-Log ("キャッシュ: " + $cacheFile + " -> " + $Destination)
            return $true
        }
        Remove-Path $cacheFile | Out-Null
    }
    if ($Offline) {
        throw "オフライン指定ですが、キャッシュにファイルがありません: $Url (キャッシュ: $cacheFile)"
    }

    $temp = "$Destination.part"
    Remove-Path $temp | Out-Null
    Write-Host "    ダウンロード: $Url"
    Write-Log ("ダウンロード: " + $Url)
    $progress = $ProgressPreference
    $attempt = 0
    while ($true) {
        $attempt++
        try {
            $ProgressPreference = "SilentlyContinue"
            Save-WebFile -Uri $Url -Path $temp -TimeoutSec 1800
            break
        }
        catch {
            Remove-Path $temp | Out-Null
            if ($attempt -ge 3) {
                $ProgressPreference = $progress
                throw "ダウンロードに失敗しました (3 回試行): $Url`n$($_.Exception.Message)"
            }
            Write-Warn2 ("ダウンロードを再試行します ({0}/3): {1}" -f $attempt, $_.Exception.Message)
            Start-Sleep -Seconds (2 * $attempt)
        }
        finally {
            $ProgressPreference = $progress
        }
    }

    $size = (Get-Item -LiteralPath $temp).Length
    if ((-not $AllowSmall) -and $size -lt 1024) {
        Remove-Path $temp | Out-Null
        throw "応答が小さすぎます ($size バイト): $Url"
    }

    if ($Sha512Url -ne "") {
        try {
            $expected = (Get-WebText -Uri $Sha512Url -TimeoutSec 120).Trim()
            $expected = ($expected -split "\s+")[0].ToLower()
            $actual = Get-Sha512OfFile -Path $temp
            if ($expected -ne $actual) {
                Remove-Path $temp | Out-Null
                throw "SHA-512 が一致しません: $Url"
            }
            Write-Host "    SHA-512 検証: OK" -ForegroundColor DarkGray
            Write-Log "SHA-512 検証: OK"
        }
        catch {
            if ($_.Exception.Message -like "*SHA-512*") { throw }
            Write-Warn2 "SHA-512 を検証できませんでした (続行します): $Url"
        }
    }

    Move-Item -LiteralPath $temp -Destination $Destination -Force
    try {
        Copy-Item -LiteralPath $Destination -Destination $cacheFile -Force
    }
    catch {
        Write-Log ("キャッシュに保存できませんでした: " + $_.Exception.Message)
    }
    Write-Ok "取得: $(Split-Path -Leaf $Destination) ($([math]::Round($size / 1MB, 1)) MB)"
    return $true
}

function Expand-ZipArchive {
    param(
        [Parameter(Mandatory = $true)][string]$ZipPath,
        [Parameter(Mandatory = $true)][string]$Destination
    )
    $parent = Split-Path -Parent $Destination
    if ($parent -ne "" -and (-not (Test-Path -LiteralPath $parent))) {
        New-Item -ItemType Directory -Path $parent -Force | Out-Null
    }
    if (Test-Path -LiteralPath $Destination) {
        Remove-Path $Destination | Out-Null
    }
    Write-Host "    展開: $(Split-Path -Leaf $ZipPath)"
    Write-Log ("展開: " + (Split-Path -Leaf $ZipPath) + " -> " + $Destination)

    $errors = @()

    # 1. Expand-Archive (PowerShell 5.0 and newer). It creates the folder.
    if (Test-CommandAvailable "Expand-Archive") {
        try {
            Expand-Archive -LiteralPath $ZipPath -DestinationPath $Destination -Force -ErrorAction Stop
            return
        }
        catch {
            $errors += ("Expand-Archive: " + $_.Exception.Message)
            if (Test-Path -LiteralPath $Destination) {
                Remove-Path $Destination | Out-Null
            }
        }
    }

    # 2. System.IO.Compression.ZipFile (.NET 4.5 and newer). This is the path
    #    used on PowerShell 3.0/4.0, where Expand-Archive does not exist.
    #    ExtractToDirectory insists on creating the folder itself, so it must
    #    not exist yet.
    try {
        Add-Type -AssemblyName System.IO.Compression.FileSystem -ErrorAction Stop
        [System.IO.Compression.ZipFile]::ExtractToDirectory($ZipPath, $Destination)
        return
    }
    catch {
        $errors += ("ZipFile: " + $_.Exception.Message)
        if (Test-Path -LiteralPath $Destination) {
            Remove-Path $Destination | Out-Null
        }
    }

    # 3. Explorer's own zip folder, which exists even when .NET is trimmed.
    try {
        if (-not (Test-Path -LiteralPath $Destination)) {
            New-Item -ItemType Directory -Path $Destination -Force | Out-Null
        }
        $shell = New-Object -ComObject Shell.Application
        $zip = $shell.NameSpace($ZipPath)
        $target = $shell.NameSpace($Destination)
        if ($null -eq $zip -or $null -eq $target) {
            throw "Shell.Application で zip を開けません"
        }
        foreach ($item in $zip.Items()) {
            $target.CopyHere($item, 0x14)
        }
        $expected = @($zip.Items()).Count
        for ($wait = 0; $wait -lt 120; $wait++) {
            if (@($target.Items()).Count -ge $expected) { break }
            Start-Sleep -Milliseconds 500
        }
        if (@($target.Items()).Count -gt 0) {
            return
        }
        throw "Shell.Application がファイルを展開しませんでした"
    }
    catch {
        $errors += ("Shell.Application: " + $_.Exception.Message)
    }

    throw ("zip を展開できません: " + (Split-Path -Leaf $ZipPath) + "`n" + ($errors -join "`n"))
}

function Move-SingleChild {
    param(
        [Parameter(Mandatory = $true)][string]$Source,
        [Parameter(Mandatory = $true)][string]$Destination
    )
    $children = @(Get-ChildItem -LiteralPath $Source -Force)
    if ($children.Count -eq 1 -and $children[0].PSIsContainer) {
        $child = $children[0].FullName
        if (Test-Path -LiteralPath $Destination) {
            if (-not (Remove-Path $Destination)) {
                Write-Warn2 "既存のフォルダーを削除できないため、上書きします: $Destination"
                $failed = @(Copy-Tree $child $Destination)
                Remove-Path $Source | Out-Null
                if ($failed.Count -gt 0) {
                    throw ("展開したファイルの一部を配置できませんでした: " + ($failed -join ", "))
                }
                return
            }
        }
        Move-Item -LiteralPath $child -Destination $Destination -Force
        Remove-Path $Source | Out-Null
    }
    else {
        if (Test-Path -LiteralPath $Destination) {
            Remove-Path $Destination | Out-Null
        }
        if (Test-Path -LiteralPath $Destination) {
            $failed = @(Copy-Tree $Source $Destination)
            Remove-Path $Source | Out-Null
            if ($failed.Count -gt 0) {
                throw ("展開したファイルの一部を配置できませんでした: " + ($failed -join ", "))
            }
            return
        }
        Move-Item -LiteralPath $Source -Destination $Destination -Force
    }
}

function Resolve-TomcatVersion {
    param([string]$Requested)
    if ($Requested -ne "") { return $Requested }
    if ($Offline) { return "9.0.124" }
    try {
        $html = Get-WebText -Uri "https://dlcdn.apache.org/tomcat/tomcat-9/" -TimeoutSec 120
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
    if ($Offline) { return "https://qemu.weilnetz.de/w64/2026/qemu-w64-setup-20261205.exe" }
    try {
        $index = Get-WebText -Uri "https://qemu.weilnetz.de/w64/" -TimeoutSec 120
        $years = @([regex]::Matches($index, "(20\d\d)/") | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
        $latestYear = Get-LastItem $years ""
        if ($latestYear -ne "") {
            $listing = Get-WebText -Uri "https://qemu.weilnetz.de/w64/$latestYear/" -TimeoutSec 120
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
    if (-not (Test-Path -LiteralPath $sdl)) {
        $found = Find-ChildFile -Dir $TargetDir -Name "SDL3.dll"
        if ($found) {
            Copy-Item -LiteralPath $found -Destination $sdl -Force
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
                Copy-Item -LiteralPath $found -Destination $sdl -Force
                Remove-Path $staging | Out-Null
                Remove-Path $zipPath | Out-Null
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
        if (Test-Path -LiteralPath $dest) { continue }
        $found = Find-ChildFile -Dir $TargetDir -Name $name
        if ($found) {
            Copy-Item -LiteralPath $found -Destination $dest -Force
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
        $LASTEXITCODE = 0
        $previous = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            $version = (& $exe --version 2>&1 | Select-Object -First 1)
        }
        finally {
            $ErrorActionPreference = $previous
        }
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

function Test-TomcatReady {
    $catalina = Join-Path $script:TomcatHome "bin\catalina.bat"
    $core = Join-Path $script:TomcatHome "lib\catalina.jar"
    return ((Test-Path -LiteralPath $catalina) -and (Test-Path -LiteralPath $core))
}

function Install-Tomcat {
    $catalina = Join-Path $script:TomcatHome "bin\catalina.bat"
    if ((-not $Force) -and (Test-TomcatReady)) {
        Write-Ok "Tomcat はインストール済みです: $($script:TomcatHome)"
        return
    }
    $version = (ConvertTo-Text (Resolve-TomcatVersion $TomcatVersion)).Trim()
    $zipName = "apache-tomcat-$version-windows-x64.zip"
    $url = "https://dlcdn.apache.org/tomcat/tomcat-9/v$version/bin/$zipName"
    $zipPath = Join-Path $script:CacheDir $zipName
    try {
        Get-File -Url $url -Destination $zipPath -Sha512Url "$url.sha512" | Out-Null
    }
    catch {
        if (Test-TomcatReady) {
            Write-Warn2 "Tomcat の再取得に失敗したため、インストール済みの Tomcat を使います: $($_.Exception.Message)"
            return
        }
        throw
    }
    $staging = Join-Path $script:Runtime "tomcat-staging"
    Remove-Path $staging | Out-Null
    Expand-ZipArchive -ZipPath $zipPath -Destination $staging
    if (Test-Path -LiteralPath $script:TomcatHome) {
        if (-not (Remove-OrRename -Path $script:TomcatHome)) {
            throw "既存の Tomcat を置き換えられません (使用中): $($script:TomcatHome)"
        }
    }
    Move-SingleChild -Source $staging -Destination $script:TomcatHome
    Repair-SingleNest -Target $script:TomcatHome -Required "bin\catalina.jar" | Out-Null
    if (-not (Test-TomcatReady)) {
        throw "Tomcat の展開が不完全です (bin\catalina.jar がありません): $($script:TomcatHome)"
    }
    Write-Ok "Tomcat $version を配置しました: $($script:TomcatHome)"
}

function Install-Java {
    $javaExe = Join-Path $script:JreHome "bin\java.exe"
    if ((-not $Force) -and (Test-JavaHome -JreDir $script:JreHome)) {
        Write-Ok "JRE は取得済みです: $($script:JreHome)"
        return
    }
    if (Test-Path -LiteralPath $script:JreHome) {
        if (Test-Path -LiteralPath $javaExe) {
            Write-Warn2 "JRE が不完全です (lib\jvm.cfg がないか java -version が失敗)。取得し直します: $($script:JreHome)"
        }
        else {
            Write-Warn2 "JRE を展開し直します: $($script:JreHome)"
        }
        if (-not (Remove-OrRename -Path $script:JreHome)) {
            throw "既存の JRE を置き換えられません (使用中): $($script:JreHome)"
        }
    }
    $url = "https://api.adoptium.net/v3/binary/latest/$JavaVersion/ga/windows/x64/jre/hotspot/normal/eclipse"
    $zipPath = Join-Path $script:CacheDir "temurin-jre-$JavaVersion-x64.zip"
    Get-File -Url $url -Destination $zipPath | Out-Null
    $staging = Join-Path $script:Runtime "jre-staging"
    Remove-Path $staging | Out-Null
    Expand-ZipArchive -ZipPath $zipPath -Destination $staging
    Move-SingleChild -Source $staging -Destination $script:JreHome
    Repair-SingleNest -Target $script:JreHome -Required "bin\java.exe" | Out-Null
    # Keep the archive in runtime\cache: repairing a broken extraction then works
    # without network access.
    if (-not (Test-JavaHome -JreDir $script:JreHome)) {
        if (-not (Test-Path -LiteralPath (Join-Path $script:JreHome "lib\jvm.cfg"))) {
            throw "JRE の展開が不完全です (lib\jvm.cfg がありません): $($script:JreHome)`nアーカイブ: $zipPath"
        }
        throw "JRE を実行できません (java -version が失敗): $($script:JreHome)"
    }
    Write-Ok "JRE を配置しました: $($script:JreHome)"
}

function Install-Qemu {
    $exe = Join-Path $script:QemuHome "qemu-system-x86_64.exe"
    if ((Test-Path -LiteralPath $exe) -and (-not $Force)) {
        Write-Ok "QEMU はインストール済みです: $($script:QemuHome)"
        Repair-Qemu -TargetDir $script:QemuHome | Out-Null
        return
    }

    $resolved = Resolve-QemuUrl $QemuUrl
    Write-Host "    使用するビルド: $(Split-Path -Leaf $resolved)"
    Write-Log ("QEMU: " + $resolved)
    $cache = Join-Path $script:CacheDir (Split-Path -Leaf $resolved)
    Get-File -Url $resolved -Destination $cache | Out-Null

    if ($Force -and (Test-Path -LiteralPath $script:QemuHome)) {
        Write-Host "    既存の QEMU を削除して入れ直します: $($script:QemuHome)"
        if (-not (Remove-Path $script:QemuHome)) {
            Write-Warn2 "既存の QEMU を削除できませんでした (起動中の可能性があります)。上書きします。"
        }
    }
    if (-not (Test-Path -LiteralPath $script:QemuHome)) {
        New-Item -ItemType Directory -Path $script:QemuHome -Force | Out-Null
    }

    Write-Host "    QEMU を $($script:QemuHome) に展開しています (数分かかることがあります)"
    $sevenZip = Get-Command "7z.exe" -ErrorAction SilentlyContinue
    if ($sevenZip) {
        & $sevenZip.Source "x" $cache "-o$($script:QemuHome)" "-y" | Out-Null
        $LASTEXITCODE = 0
    }
    else {
        # The official QEMU for Windows package is an NSIS installer; /S runs it
        # silently and /D selects the target folder (must be the last argument,
        # unquoted). Keep /D as one unquoted tail: NSIS reads the rest of the
        # command line as the folder, spaces and all.
        $proc = Start-Process -FilePath $cache -ArgumentList "/S /D=$($script:QemuHome)" -Wait -PassThru
        if ($proc.ExitCode -ne 0 -and -not (Test-Path -LiteralPath $exe)) {
            throw "QEMU のセットアップが終了コード $($proc.ExitCode) で失敗しました"
        }
    }
    # The NSIS based installer returns before the files are all on disk.
    $deadline = (Get-Date).AddSeconds(120)
    while (-not (Test-Path -LiteralPath $exe) -and ((Get-Date) -lt $deadline)) {
        Start-Sleep -Milliseconds 500
    }
    if (-not (Test-Path -LiteralPath $exe)) {
        throw "QEMU の実行ファイルが見つかりません: $($script:QemuHome)"
    }
    Write-Ok "QEMU を配置しました: $($script:QemuHome)"
}

# Run guacwin.exe and write its output to the console and the log. Returns the
# exit code; a missing executable is reported as a failure instead of an
# unhandled command-not-found error.
function Invoke-GuacWin {
    param(
        [Parameter(Mandatory = $true)][string]$Exe,
        [Parameter(Mandatory = $true)][string[]]$Arguments
    )
    if (-not (Test-Path -LiteralPath $Exe)) {
        throw "guacwin.exe が見つかりません: $Exe"
    }
    $global:LASTEXITCODE = 0
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        & $Exe @Arguments 2>&1 | ForEach-Object {
            $line = [string]$_
            Write-Host $line
            Write-Log $line
        }
    }
    finally {
        $ErrorActionPreference = $previous
    }
    $code = 0
    if ($null -ne $LASTEXITCODE) {
        $code = [int]$LASTEXITCODE
    }
    return $code
}

# ---------------------------------------------------------------------------
# main
# ---------------------------------------------------------------------------
$script:Root = Resolve-Root $Root
$script:Runtime = Join-Path $script:Root "runtime"
$script:CacheDir = Join-Path $script:Runtime "cache"
$script:TomcatHome = Join-Path $script:Runtime "tomcat"
$script:JreHome = Join-Path $script:Runtime "jre"
$script:QemuHome = Join-Path $script:Runtime "qemu"
$script:VMDir = Join-Path $script:Runtime "vm"
$script:StateRoot = Get-StateRoot $script:Root

Write-Host ""
Write-Host "  GuacWin 実行環境セットアップ" -ForegroundColor White
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
Write-Host "  インストール先: $($script:Root)"

foreach ($d in @($script:Root, $script:Runtime, $script:CacheDir, $script:VMDir)) {
    if (-not (Test-Path -LiteralPath $d)) {
        New-Item -ItemType Directory -Path $d -Force | Out-Null
    }
}

if ($LogPath -eq "") {
    $LogPath = Join-Path $script:StateRoot "logs\fetch-runtime.log"
}
Initialize-Log $LogPath
if (-not $script:LogReady) {
    $fallback = Join-Path $env:TEMP "GuacWin\logs\fetch-runtime.log"
    Initialize-Log $fallback
}
if ($script:LogReady) {
    Write-Host "  ログ: $($script:LogFile)"
}
else {
    Write-Warn2 "ログファイルを作成できませんでした。画面のメッセージを確認してください。"
}

Write-Log ("PowerShell " + $PSVersionTable.PSVersion.ToString() + " (64-bit: " + [Environment]::Is64BitProcess + ")")
Write-Log ("設定とデータ: " + $script:StateRoot)
if (-not [Environment]::Is64BitProcess) {
    Write-Warn2 "32 ビットの PowerShell で実行されています。64 ビットの PowerShell で実行すると安定します。"
}

try {
    if (-not (Test-Path -LiteralPath $script:StateRoot)) {
        New-Item -ItemType Directory -Path $script:StateRoot -Force | Out-Null
    }
}
catch {
    Write-Warn2 "設定とデータのフォルダーを作成できませんでした: $($_.Exception.Message)"
}

try {
    Write-Step "既存の実行環境を確認しています"
    try {
        Stop-OwnedProcesses -RootPath $script:Root
    }
    catch {
        Write-Warn2 "既存のプロセスを確認できませんでした: $($_.Exception.Message)"
    }

    # 1. Apache Tomcat 9 (extract first: placing the war before the Tomcat
    #    folder exists was the v1.0.1 bug)
    if (-not $SkipTomcat) {
        Write-Step "Apache Tomcat (Windows x64 zip)"
        try {
            Install-Tomcat
        }
        catch {
            Write-Err $_.Exception.Message
        }
    }

    # 2. Apache Guacamole web application (after Tomcat, into webapps)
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
        try {
            Install-Java
        }
        catch {
            Write-Err $_.Exception.Message
        }
    }

    # 4. QEMU
    if (-not $SkipQemu) {
        Write-Step "QEMU for Windows"
        try {
            Install-Qemu
            if (-not (Repair-Qemu -TargetDir $script:QemuHome)) {
                Write-Err "QEMU を使える状態にできませんでした。runtime\qemu を確認してください。"
            }
        }
        catch {
            Write-Err $_.Exception.Message
        }
    }

    # 5. guacd appliance (Alpine kernel + initramfs)
    if (-not $SkipAppliance) {
        Write-Step "guacd アプライアンス (Alpine Linux + guacd)"
        $guacwin = Join-Path $script:Root "guacwin.exe"
        try {
            $code = Invoke-GuacWin -Exe $guacwin -Arguments @("vm", "prepare", "--root", $script:StateRoot)
            if ($code -ne 0) {
                Write-Err "guacd アプライアンスの作成に失敗しました (終了コード $code)"
            }
            else {
                Write-Ok "guacd アプライアンスを準備しました"
            }
        }
        catch {
            Write-Err $_.Exception.Message
        }
    }

    # 5b. TAP-Windows driver (single IP mode)
    if ($InstallTapDriver) {
        Write-Step "TAP-Windows ドライバ (単独 IP モード用)"
        $tapScript = Join-Path $PSScriptRoot "Install-TapDriver.ps1"
        if (-not (Test-Path -LiteralPath $tapScript)) {
            Write-Err "scripts\Install-TapDriver.ps1 が見つかりません"
        }
        else {
            $powerShell = Join-Path $PSHOME "powershell.exe"
            if (-not (Test-Path -LiteralPath $powerShell)) {
                $powerShell = "powershell.exe"
            }
            $tapProc = Start-Process -FilePath $powerShell -ArgumentList @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ("`"" + $tapScript + "`"")) -Wait -PassThru
            if ($tapProc.ExitCode -eq 0) {
                Write-Ok "TAP-Windows ドライバを確認しました"
            }
            elseif ($tapProc.ExitCode -eq 3) {
                Write-Err "TAP ドライバは導入されましたが、TAP アダプターが見つかりません。Windows の「ネットワーク接続」を確認してください"
            }
            else {
                Write-Err "TAP-Windows ドライバを導入できませんでした (終了コード $($tapProc.ExitCode))"
            }
        }
    }

    # 6. Guacamole configuration files
    $guacwin = Join-Path $script:Root "guacwin.exe"
    Write-Step "設定ファイルの作成"
    try {
        $code = Invoke-GuacWin -Exe $guacwin -Arguments @("setup", "--root", $script:StateRoot)
        if ($code -ne 0) {
            Write-Err "設定ファイルの作成に失敗しました (終了コード $code)"
        }
        else {
            Write-Ok "設定ファイルを準備しました"
        }
    }
    catch {
        Write-Err $_.Exception.Message
    }
}
catch {
    Write-Err ("予期しないエラー: " + $_.Exception.Message)
}

# summary
Write-Host ""
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
if ($script:Failures -eq 0) {
    Write-Log "完了しました (失敗 0 件)"
    Write-Host "  完了しました。'guacwin console' で管理コンソールを起動してください。" -ForegroundColor Green
    Write-Host "  管理コンソール: http://127.0.0.1:38180/"
    if ($script:LogReady) {
        Write-Host "  ログ: $($script:LogFile)"
    }
    exit 0
}
Write-Host "  $($script:Failures) 件の項目で失敗しました。上記のメッセージを確認してください。" -ForegroundColor Red
Write-Host "  LAN 環境によっては、プロキシ設定 (netsh winhttp) が必要な場合があります。"
if ($script:LogReady) {
    Write-Host "  ログ: $($script:LogFile)"
    Write-Log ("失敗 " + $script:Failures + " 件")
}
exit 1
