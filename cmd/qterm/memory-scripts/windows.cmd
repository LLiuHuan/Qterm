@echo off
setlocal
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%~dp0windows.ps1" %*
set "qterm_memory_exit=%ERRORLEVEL%"
endlocal & exit /b %qterm_memory_exit%
