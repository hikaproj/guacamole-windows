#Requires -Version 5.1
<#
.SYNOPSIS
    guacd アプライアンス (QEMU) を単体で起動します。トラブルシューティング用です。

.DESCRIPTION
    GuacWin の管理コンソールを使わずに、同じコマンドラインで QEMU を前面で起動し、
    シリアルコンソールの出力をそのまま表示します。
    停止するには Ctrl+C を押してください (このスクリプトが QEMU を終了します)。

.PARAMETER Root
    GuacWin のインストール先。既定はこのスクリプトの親フォルダーです。

.PARAMETER MemoryMB
    ゲストのメモリ。既定は 512 MB です。

.PARAMETER Accel
    auto / whpx / tcg。既定は auto (WHPX が使えれば使い、無ければ TCG)。

.PARAMETER Port
   ホスト側の guacd ポート。既定は 34822 です。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File vm\start-guacd-vm.ps1 -Accel tcg
#>
[CmdletBinding()]
param(
    [string]$Root = "",
    [int]$MemoryMB = 512,
    [int]$CPUs = 2,
    [ValidateSet("auto", "whpx", "tcg")]
    [string]$Accel = "auto",
    [int]$Port = 34822
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0
$LASTEXITCODE = 0

if ($Root -eq "") {
    $Root = Split-Path -Parent $PSScriptRoot
}
$Root = [System.IO.Path]::GetFullPath($Root)

$qemu = Join-Path $Root "runtime\qemu\qemu-system-x86_64.exe"
$firmwareDir = Split-Path -Parent $qemu
$kernel = Join-Path $Root "runtime\vm\vmlinuz-virt"
$initrd = Join-Path $Root "runtime\vm\guacd-initramfs.cpio.gz"

foreach ($path in @($qemu, $kernel, $initrd)) {
    if (-not (Test-Path $path)) {
        Write-Host "[NG] 見つかりません: $path" -ForegroundColor Red
        Write-Host "      scripts\fetch-runtime.ps1 と 'guacwin vm prepare' を先に実行してください。"
        exit 1
    }
}

if ($Accel -eq "auto") {
    $help = @(& $qemu "-accel" "help" 2>&1)
    if (($help -join "`n") -match "(?m)^whpx$") {
        $Accel = "whpx"
    }
    else {
        $Accel = "tcg"
    }
}

$accelArgs = @()
switch ($Accel) {
    "whpx" { $accelArgs = @("-accel", "whpx,kernel-irqchip=on") }
    "tcg"  { $accelArgs = @("-accel", "tcg,thread=multi") }
}

$qemuArgs = @(
    "-name", "GuacWin-guacd",
    "-machine", "q35",
    "-m", "$MemoryMB",
    "-smp", "$CPUs",
    "-display", "none",
    "-vga", "none",
    "-monitor", "none",
    "-no-reboot",
    "-rtc", "base=utc"
) + $accelArgs + @(
    "-L", $firmwareDir,
    "-kernel", $kernel,
    "-initrd", $initrd,
    "-append", "console=ttyS0,115200 quiet loglevel=5",
    "-netdev", "user,id=net0,hostfwd=tcp:127.0.0.1:$Port-:4822",
    "-device", "virtio-net-pci,netdev=net0,romfile=",
    "-serial", "stdio"
)

Write-Host ""
Write-Host "  guacd アプライアンスを起動します" -ForegroundColor Cyan
Write-Host "  アクセラレータ: $Accel"
Write-Host "  ホスト側ポート: 127.0.0.1:$Port -> ゲスト 4822"
Write-Host "  停止するには Ctrl+C を押してください。"
Write-Host "  ------------------------------------------------------------" -ForegroundColor DarkGray

& $qemu @qemuArgs
exit $LASTEXITCODE
