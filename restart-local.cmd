@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0deploy\fork-local\restart.ps1"
exit /b %errorlevel%
