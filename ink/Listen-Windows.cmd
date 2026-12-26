@echo off
echo Nabu Pilot will start one microphone session after setup. Wait for the ready sound.
setlocal
cd /d "%~dp0"
if exist ".venv\Scripts\python.exe" if exist ".venv\ink-version" (
  ".venv\Scripts\python.exe" start.py --listen-once
  goto end
)
where py >nul 2>&1
if not errorlevel 1 (
  for %%v in (3.12 3.13 3.11 3.10 3.9) do (
    py -%%v -c "import sys" >nul 2>&1
    if not errorlevel 1 (
      py -%%v start.py --listen-once
      goto end
    )
  )
)
where uv >nul 2>&1
if not errorlevel 1 (
  uv run --no-project --python 3.12 start.py --listen-once
  goto end
)
python start.py --listen-once
:end
if errorlevel 1 (
  echo Setup failed. Check the connection and use 64-bit Python 3.12 or uv.
  pause
  exit /b 1
)
exit /b 0
