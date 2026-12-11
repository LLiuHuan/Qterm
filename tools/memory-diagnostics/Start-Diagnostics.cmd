@echo off
setlocal
set "QTERM_WEBVIEW2_DEBUG_PORT=9222"
"%~dp0qterm.exe" %*
endlocal
