@echo off
setlocal
cd /d %~dp0\..
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\run_gradient_stress.ps1 %*
endlocal
