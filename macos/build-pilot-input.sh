#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
out="${1:-$PWD/dist}"
mkdir -p "$out"
xcrun swiftc -O -target "$(uname -m)-apple-macos13.0" PilotInput.swift -o "$out/NabuPilotInput"
codesign --force --sign "${SIGN_IDENTITY:--}" "$out/NabuPilotInput"
codesign --verify --strict "$out/NabuPilotInput"
echo "Built $out/NabuPilotInput; configure the absolute path locally and approve Accessibility in System Settings."
