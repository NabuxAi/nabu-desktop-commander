#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
umask 077
export PYTHONDONTWRITEBYTECODE=1
exec python3 scripts/mobile_release.py "$@"
