@echo off
setlocal
cd /d %~dp0\..
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\load_test.ps1 %*
endlocal
