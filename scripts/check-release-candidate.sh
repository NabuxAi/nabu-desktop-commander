#!/usr/bin/env bash
# Compile all supported agent targets and exercise OTA signing with an ephemeral
# test key. Never publish these unsigned artifacts or use production secrets.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p candidate/bin
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
(
  cd src
  go test ./...
  go vet ./...
  for os in linux darwin windows; do
    for arch in amd64 arm64; do
      ext=''
      if [[ "$os" == windows ]]; then ext='.exe'; fi
      CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -o "../candidate/bin/nabu-commander-$os-$arch$ext" .
    done
  done
)
# Signing tests run only with test artifacts and an ephemeral key.
go test -v scripts/sign-ota.go scripts/sign-ota_test.go
echo 'All six agent targets compiled; OTA signing checks passed.'
