@echo off
rem Removes BandScribe: its data in LOCALAPPDATA\BandScribe (and what older
rem releases left in APPDATA and USERPROFILE\.cache), then this folder.
rem Exported scores stay where they were saved.
setlocal
set "APPDIR=%~dp0"
set "APPDIR=%APPDIR:~0,-1%"
taskkill /f /im BandScribe.exe >nul 2>&1
taskkill /f /im audiocpp_cli.exe >nul 2>&1
"%APPDIR%\bandscribe-cli.exe" uninstall
if errorlevel 1 (
    echo.
    pause
    exit /b 1
)
echo Removing %APPDIR%
ping -n 3 127.0.0.1 >nul
cd /d "%TEMP%"
(goto) 2>nul & rmdir /s /q "%APPDIR%"
