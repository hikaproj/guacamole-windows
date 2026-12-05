@echo off
rem ---------------------------------------------------------------------------
rem GuacWin portable edition - start the management console.
rem
rem Everything (configuration, logs, VM state) stays inside this folder.
rem No registry keys, no administrator rights.
rem ---------------------------------------------------------------------------
chcp 65001 >nul
setlocal
cd /d "%~dp0"

if exist "GuacWin-Portable.exe" (
    start "" "GuacWin-Portable.exe" console --root "%~dp0"
    exit /b 0
)
if exist "guacwin.exe" (
    start "" "guacwin.exe" console --root "%~dp0"
    exit /b 0
)

echo.
echo   GuacWin ポータブル版
echo   ------------------------------------------------------------
echo   GuacWin-Portable.exe が見つかりません。
echo   配布物 (GuacWin-Portable.zip) を展開したフォルダーで実行してください。
echo.
pause
exit /b 1
