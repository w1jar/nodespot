@echo off
if not exist "%~dp0ambe-server.exe" (
  echo Extract the whole zip first, then start Install.cmd from there.
  pause
  exit /b 1
)
"%~dp0ambe-server.exe" install %*
if errorlevel 1 pause
