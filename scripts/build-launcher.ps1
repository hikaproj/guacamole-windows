#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin のネイティブ実行ファイル (guacwin.exe / guacwin-tray.exe) をビルドします。

.DESCRIPTION
    Go 1.21 以降が必要です。cgo も MinGW も使いません (標準ライブラリのみ)。
    ビルドしたファイルは dist\ に出力します。

.PARAMETER Version
    埋め込むバージョン番号。既定は VERSION ファイルの内容です。

.PARAMETER OutDir
    出力先。既定は dist フォルダーです。
#>
[CmdletBinding()]
param(
    [string]$Version = "",
    [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

$root = Split-Path -Parent $PSScriptRoot
if ($OutDir -eq "") { $OutDir = Join-Path $root "dist" }
if ($Version -eq "") {
    $versionFile = Join-Path $root "VERSION"
    if (Test-Path $versionFile) {
        $Version = (Get-Content $versionFile -Raw).Trim()
    }
    else {
        $Version = "1.0.0"
    }
}

$go = Get-Command "go.exe" -ErrorAction SilentlyContinue
if (-not $go) {
    $go = Get-Command "go" -ErrorAction SilentlyContinue
}
if (-not $go) {
    Write-Host "[NG] Go が見つかりません。https://go.dev/dl/ から Go 1.21 以降をインストールしてください。" -ForegroundColor Red
    exit 1
}

$commit = "source"
if (Test-Path (Join-Path $root ".git")) {
    $commit = (& git -C $root rev-parse --short HEAD) 2>$null
    if (-not $commit) { $commit = "source" }
}

if (-not (Test-Path $OutDir)) {
    New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
}

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

$ldflags = "-s -w -X guacwin/src/version.Version=$Version -X guacwin/src/version.Commit=$commit -X guacwin/src/version.Build=windows"

Write-Host "GuacWin $Version ($commit) をビルドしています" -ForegroundColor Cyan

Push-Location $root
try {
    & $go.Source "build" "-trimpath" "-ldflags" $ldflags "-o" (Join-Path $OutDir "guacwin.exe") "./src/cmd/guacwin"
    if ($LASTEXITCODE -ne 0) { throw "guacwin.exe のビルドに失敗しました" }

    & $go.Source "build" "-trimpath" "-ldflags" $ldflags "-o" (Join-Path $OutDir "guacwin-tray.exe") "./src/cmd/guacwin-tray"
    if ($LASTEXITCODE -ne 0) { throw "guacwin-tray.exe のビルドに失敗しました" }
}
finally {
    Pop-Location
}

Get-ChildItem (Join-Path $OutDir "guacwin*.exe") | ForEach-Object {
    Write-Host ("[OK] {0} ({1:N1} MB)" -f $_.Name, ($_.Length / 1MB)) -ForegroundColor Green
}
