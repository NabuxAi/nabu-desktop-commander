@echo off
setlocal
cd /d "%~dp0"
title Nabu Pilot - Windows setup
echo Nabu Pilot for Windows x64. Close any earlier Pilot before continuing.
echo This installs Pilot for your Windows account. A local dialog will offer
echo to allow Commander Cloud to open only Nabu Pilot.
echo Setup uses the Internet for Python 3.12 if needed, dependencies and speech models.
echo Please keep this window open until the setup finishes.
if not exist "Pilot\install_panel.py" goto missing
if not exist "Pilot\bundle.json" goto missing
if not exist "Runtime\uv.exe" goto missing
"%~dp0Runtime\uv.exe" run --no-project --no-config --python 3.12 -- python -E -s "%~dp0Pilot\install_panel.py" --review-cloud
if errorlevel 1 goto failed
exit /b 0
:missing
echo Extract the entire ZIP first and keep the Pilot and Runtime folders beside this file.
goto end
:failed
echo Setup did not finish. Review the message above, check internet access, then retry.
:end
pause
exit /b 1
