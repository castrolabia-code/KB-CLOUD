@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0firmar.ps1" %*
pause
