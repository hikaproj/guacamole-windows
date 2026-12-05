#Requires -Version 5.1
<#
.SYNOPSIS
    GuacWin ポータブル版の通知領域ランチャー (PowerShell 実装)。

.DESCRIPTION
    GuacWin-Portable.exe (guacwin-tray.exe) を使わずに、PowerShell だけで
    通知領域に常駐します。メニューから起動・停止・管理コンソール・Guacamole の
    表示ができます。レジストリは使いません。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -STA -File GuacWin-Tray.ps1
#>
[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing

$here = $PSScriptRoot
$exe = Join-Path $here "GuacWin-Portable.exe"
if (-not (Test-Path $exe)) { $exe = Join-Path $here "guacwin.exe" }
if (-not (Test-Path $exe)) {
    [System.Windows.Forms.MessageBox]::Show(
        "GuacWin-Portable.exe が見つかりません。`r`n配布物 (GuacWin-Portable.zip) を展開したフォルダーで実行してください。",
        "GuacWin", "OK", "Warning") | Out-Null
    exit 1
}

$iconPath = Join-Path $here "assets\guacwin.ico"
$icon = [System.Drawing.SystemIcons]::Application
if (Test-Path $iconPath) {
    try { $icon = New-Object System.Drawing.Icon($iconPath) } catch { }
}

function Invoke-GuacWin {
    param([string[]]$Arguments)
    $full = $Arguments + @("--root", $here)
    Start-Process -FilePath $exe -ArgumentList $full -WindowStyle Hidden | Out-Null
}

function Open-Url {
    param([string]$Url)
    Start-Process $Url | Out-Null
}

$consoleUrl = "http://127.0.0.1:38180/"
$guacUrl = "http://127.0.0.1:38080/guacamole/"

$notify = New-Object System.Windows.Forms.NotifyIcon
$notify.Icon = $icon
$notify.Text = "GuacWin - Apache Guacamole"
$notify.Visible = $true

$menu = New-Object System.Windows.Forms.ContextMenuStrip
$itemConsole = $menu.Items.Add("管理コンソールを開く")
$itemGuac = $menu.Items.Add("Guacamole を開く")
$menu.Items.Add("-") | Out-Null
$itemStart = $menu.Items.Add("起動")
$itemStop = $menu.Items.Add("停止")
$itemRestart = $menu.Items.Add("再起動")
$menu.Items.Add("-") | Out-Null
$itemExit = $menu.Items.Add("終了")

$itemConsole.add_Click({ Open-Url $consoleUrl })
$itemGuac.add_Click({ Open-Url $guacUrl })
$itemStart.add_Click({ Invoke-GuacWin @("start") })
$itemStop.add_Click({ Invoke-GuacWin @("stop") })
$itemRestart.add_Click({
    Invoke-GuacWin @("stop")
    Start-Sleep -Seconds 2
    Invoke-GuacWin @("start")
})
$itemExit.add_Click({
    $notify.Visible = $false
    $notify.Dispose()
    [System.Windows.Forms.Application]::Exit()
})

$notify.ContextMenuStrip = $menu
$notify.add_MouseDoubleClick({ Open-Url $consoleUrl })

$notify.ShowBalloonTip(3000, "GuacWin", "通知領域で動作しています。アイコンを右クリックするとメニューが開きます。", "Info")

# Start the console in the background on first launch.
Invoke-GuacWin @("console", "--no-browser")

[System.Windows.Forms.Application]::Run()
