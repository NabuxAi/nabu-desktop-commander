@echo off
setlocal
cd /d "%~dp0"
if exist ".venv\Scripts\python.exe" if exist ".venv\ink-version" (
  ".venv\Scripts\python.exe" install_panel.py
  goto end
)
where py >nul 2>&1
if not errorlevel 1 (
  for %%v in (3.12 3.13 3.11 3.10 3.9) do (
    py -%%v -c "import sys" >nul 2>&1
    if not errorlevel 1 (
      py -%%v install_panel.py
      goto end
    )
  )
)
where uv >nul 2>&1
if not errorlevel 1 (
  uv run --no-project --python 3.12 install_panel.py
  goto end
)
python install_panel.py
:end
if errorlevel 1 (
  echo Setup failed. Check the connection and use 64-bit Python 3.12 or uv.
  pause
  exit /b 1
)
exit /b 0
