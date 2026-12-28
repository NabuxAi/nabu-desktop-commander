#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
exec /bin/bash ./Build-Mac.command --owner-sign
