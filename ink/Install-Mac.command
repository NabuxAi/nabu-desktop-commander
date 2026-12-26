#!/bin/bash
set -eu
cd "$(dirname "$0")"
if [ -x .venv/bin/python ] && [ -f .venv/ink-version ]; then
  exec .venv/bin/python install_panel.py
fi
for p in python3.12 python3.13 python3.11 python3.10; do
  if command -v "$p" >/dev/null 2>&1; then exec "$p" install_panel.py; fi
done
if command -v uv >/dev/null 2>&1; then
  exec uv run --no-project --python 3.12 install_panel.py
fi
if command -v python3 >/dev/null 2>&1; then exec python3 install_panel.py; fi
echo 'Install Python 3.12 from python.org or uv and reopen this launcher.'
exit 1
