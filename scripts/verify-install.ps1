#Requires -Version 5.1
<#
.SYNOPSIS
    インストール後の状態を点検します (guacwin.exe が無くても実行できます)。

.DESCRIPTION
    実行環境、ポートの競合、Java のバージョン、アプライアンスの有無を確認し、
    問題があれば対処方法を表示します。

.PARAMETER Root
    インストール先。既定はこのスクリプトの親フォルダーです。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\verify-install.ps1
#>
[CmdletBinding()]
param(
    [string]$Root = ""
)

$ErrorActionPreference = "Continue"
Set-StrictMode -Version 2.0

if ($Root -eq "") {
    $Root = Split-Path -Parent $PSScriptRoot
}
$Root = [System.IO.Path]::GetFullPath($Root)

$runtime = Join-Path $Root "runtime"

# An installed copy keeps its writable state in %ProgramData%\GuacWin; a
# portable folder keeps everything next to the executable.
$stateRoot = $Root
if (Test-Path (Join-Path $Root ".userinstall")) {
    # Per-user edition: everything writable is inside the profile.
    $localAppData = [Environment]::GetFolderPath("LocalApplicationData")
    if ($localAppData -ne "") {
        $stateRoot = Join-Path $localAppData "GuacWin"
    }
}
elseif (Test-Path (Join-Path $Root ".installed")) {
    $programData = [Environment]::GetFolderPath("CommonApplicationData")
    if ($programData -ne "") {
        $stateRoot = Join-Path $programData "GuacWin"
    }
}
$configPath = Join-Path $stateRoot "config\guacwin.json"
if (-not (Test-Path $configPath)) {
    $alternate = Join-Path $Root "config\guacwin.json"
    if (Test-Path $alternate) {
        $stateRoot = $Root
        $configPath = $alternate
    }
}
$data = Join-Path $stateRoot "data"
$problems = 0

function Get-ConfigObject {
    param($Object, [string]$Name)
    if ($null -eq $Object) { return $null }
    $property = $Object.PSObject.Properties[$Name]
    if ($null -eq $property) { return $null }
    if ($null -eq $property.Value) { return $null }
    return $property.Value
}

function Get-ConfigNumber {
    param($Object, [string]$Name, [int]$Default)
    if ($null -eq $Object) { return $Default }
    $property = $Object.PSObject.Properties[$Name]
    if ($null -eq $property) { return $Default }
    if ($null -eq $property.Value) { return $Default }
    try {
        return [int]$property.Value
    }
    catch {
        return $Default
    }
}

function Report {
    param([bool]$Ok, [string]$Name, [string]$Detail)
    if ($Ok) {
        Write-Host ("  [OK] {0,-22} {1}" -f $Name, $Detail) -ForegroundColor Green
    }
    else {
        Write-Host ("  [NG] {0,-22} {1}" -f $Name, $Detail) -ForegroundColor Red
        $script:problems++
    }
}

Write-Host ""
Write-Host "  GuacWin インストール点検" -ForegroundColor White
Write-Host "  ルート: $Root"
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray

Report (Test-Path (Join-Path $Root "guacwin.exe")) "guacwin.exe" (Join-Path $Root "guacwin.exe")
Report (Test-Path (Join-Path $Root "guacwin-tray.exe")) "guacwin-tray.exe" (Join-Path $Root "guacwin-tray.exe")
Report (Test-Path (Join-Path $Root "guacwin-autostart.exe")) "guacwin-autostart.exe (GuacWin 自動起動設定)" (Join-Path $Root "guacwin-autostart.exe")
Report (Test-Path (Join-Path $Root "LICENSE")) "LICENSE (MIT)" (Join-Path $Root "LICENSE")

$consolePort = 38180
$tomcatPort = 38080
$guacdPort = 34822
if (Test-Path $configPath) {
    Report $true "設定ファイル" $configPath
    try {
        $cfg = Get-Content $configPath -Raw | ConvertFrom-Json
        $consolePort = Get-ConfigNumber $cfg "consolePort" 38180
        $tomcatPort = Get-ConfigNumber (Get-ConfigObject $cfg "tomcat") "port" 38080
        $guacdPort = Get-ConfigNumber (Get-ConfigObject $cfg "vm") "guacdPort" 34822
    }
    catch {
        Write-Host "  [!] 設定ファイルを JSON として読めません" -ForegroundColor Yellow
    }
}
else {
    Report $false "設定ファイル" "未作成 (guacwin setup で作成されます)"
}

$java = Join-Path $runtime "jre\bin\java.exe"
$jvmCfg = Join-Path $runtime "jre\lib\jvm.cfg"
$javaOk = Test-Path $java
Report $javaOk "JRE" $java
if ($javaOk) {
    # java.exe alone is not enough: without lib\jvm.cfg the JVM stops at once
    # with "could not open ...\lib\jvm.cfg" and Tomcat never starts.
    Report (Test-Path $jvmCfg) "JRE の lib\jvm.cfg" $jvmCfg
    try {
        $javaVersion = (& $java "-version" 2>&1 | Select-Object -First 1)
        if ($LASTEXITCODE -eq 0) {
            Report $true "JRE の実行" ([string]$javaVersion)
        }
        else {
            Report $false "JRE の実行" ("java -version が終了コード " + $LASTEXITCODE + " で失敗しました")
        }
    }
    catch {
        Report $false "JRE の実行" $_.Exception.Message
    }
}

Report (Test-Path (Join-Path $runtime "tomcat\bin\bootstrap.jar")) "Tomcat" (Join-Path $runtime "tomcat")
Report (Test-Path (Join-Path $runtime "tomcat\webapps\guacamole.war")) "guacamole.war" (Join-Path $runtime "tomcat\webapps\guacamole.war")
Report (Test-Path (Join-Path $runtime "qemu\qemu-system-x86_64.exe")) "QEMU" (Join-Path $runtime "qemu")
Report (Test-Path (Join-Path $runtime "vm\vmlinuz-virt")) "Alpine カーネル" (Join-Path $runtime "vm\vmlinuz-virt")
Report (Test-Path (Join-Path $runtime "vm\guacd-initramfs.cpio.gz")) "guacd initramfs" (Join-Path $runtime "vm\guacd-initramfs.cpio.gz")
Report (Test-Path (Join-Path $data "guacamole\user-mapping.xml")) "user-mapping.xml" (Join-Path $data "guacamole\user-mapping.xml")
$webXml = Join-Path $data "tomcat\conf\web.xml"
if (Test-Path $webXml) {
    $webText = Get-Content $webXml -Raw
    Report (($webText -match "<extension>css</extension>") -and ($webText -match "text/css")) "Tomcat の MIME 設定" $webXml
}
else {
    Report $false "Tomcat の MIME 設定" "未作成 (初回起動時に作成されます)"
}

# Ports
Write-Host ""
Write-Host "  ポートの使用状況" -ForegroundColor Cyan
foreach ($entry in @(
        @{ Name = "管理コンソール"; Port = $consolePort },
        @{ Name = "Tomcat"; Port = $tomcatPort },
        @{ Name = "guacd"; Port = $guacdPort })) {
    $inUse = $false
    try {
        $inUse = [bool](Get-NetTCPConnection -LocalPort $entry.Port -State Listen -ErrorAction SilentlyContinue)
    }
    catch {
        $inUse = [bool](netstat -ano | Select-String (":" + $entry.Port + "\s"))
    }
    $state = "空き"
    if ($inUse) { $state = "使用中 (GuacWin が起動中なら正常)" }
    Write-Host ("  {0,-14} :{1,-6} {2}" -f $entry.Name, $entry.Port, $state)
}

# Accelerator
Write-Host ""
$qemu = Join-Path $runtime "qemu\qemu-system-x86_64.exe"
if (Test-Path $qemu) {
    $help = @(& $qemu "-accel" "help" 2>&1)
    if (($help -join "`n") -match "(?m)^whpx$") {
        Write-Host "  アクセラレータ : whpx (Windows Hypervisor Platform が有効)" -ForegroundColor Green
    }
    else {
        Write-Host "  アクセラレータ : tcg (WHPX は無効。動作しますが起動は遅くなります)" -ForegroundColor Yellow
    }
}
else {
    Write-Host "  アクセラレータ : 判定できません (QEMU が未取得)" -ForegroundColor Yellow
}

Write-Host ""
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray
if ($problems -eq 0) {
    Write-Host "  問題は見つかりませんでした。管理コンソール: http://127.0.0.1:$consolePort/" -ForegroundColor Green
    exit 0
}
Write-Host "  $problems 件の項目が不足しています。" -ForegroundColor Red
Write-Host "  scripts\fetch-runtime.ps1 を実行し、続いて 'guacwin vm prepare' を実行してください。"
exit 1
