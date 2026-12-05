@echo off
rem ---------------------------------------------------------------------------
rem GuacWin installer launcher (cmd).
rem
rem Double-clicking this file starts Install-GuacWin.ps1 with administrator
rem privileges. PowerShell 5.1 (included in Windows 10 and 11) is enough.
rem ---------------------------------------------------------------------------
chcp 65001 >nul
setlocal
cd /d "%~dp0"

echo.
echo   GuacWin インストーラ
echo   ------------------------------------------------------------
echo   管理者権限で PowerShell を起動します。
echo.

where powershell.exe >nul 2>&1
if errorlevel 1 (
    echo [NG] powershell.exe が見つかりません。
    pause
    exit /b 1
)

powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath powershell.exe -Verb RunAs -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-File','\"%~dp0Install-GuacWin.ps1\"'"

if errorlevel 1 (
    echo.
    echo [NG] インストーラを起動できませんでした。
    echo      PowerShell を右クリックして「管理者として実行」し、
    echo      Install-GuacWin.ps1 を手動で実行してください。
    pause
    exit /b 1
)

echo.
echo インストーラを別ウィンドウで起動しました。完了するまでお待ちください。
timeout /t 3 >nul
exit /b 0
