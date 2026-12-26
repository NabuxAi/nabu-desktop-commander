#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ "$(uname -sm)" != "Linux x86_64" ]; then echo "Linux x86-64 required"; exit 1; fi
if command -v uv >/dev/null 2>&1; then
    exec uv run --no-project --python 3.12 --no-config install_panel.py
fi
exec python3 install_panel.py
