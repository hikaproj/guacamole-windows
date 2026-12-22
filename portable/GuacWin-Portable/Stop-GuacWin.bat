@echo off
rem ---------------------------------------------------------------------------
rem GuacWin portable edition - stop the stack and the console.
rem ---------------------------------------------------------------------------
chcp 65001 >nul
setlocal
cd /d "%~dp0"

set "EXE=guacwin.exe"
if exist "GuacWin-Portable.exe" set "EXE=GuacWin-Portable.exe"

if not exist "%EXE%" (
    echo [NG] %EXE% が見つかりません。
    pause
    exit /b 1
)

"%EXE%" stop --root "%~dp0"
timeout /t 2 >nul
taskkill /IM guacwin.exe /F >nul 2>nul
taskkill /IM GuacWin-Portable.exe /F >nul 2>nul
echo 停止しました。
exit /b 0
