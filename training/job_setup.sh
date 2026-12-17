#!/bin/sh
# Shared setup for the Hugging Face Jobs below, on the python:3.12 image
# (Debian): a virtual X desktop and the tools the Pilot's Linux backend uses,
# Go, and this repository at the commit in $NABU_SHA.
set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq --no-install-recommends xvfb xdotool imagemagick python3-tk fonts-dejavu-core git ca-certificates curl >/dev/null
curl -fsSL "https://go.dev/dl/go1.24.7.linux-amd64.tar.gz" | tar -C /usr/local -xz
export PATH=/usr/local/go/bin:$PATH
mkdir -p /work
git init -q /work/repo
cd /work/repo
git fetch -q --depth 1 https://github.com/NabuxAi/nabu-desktop-commander "$NABU_SHA"
git checkout -q FETCH_HEAD
cd src
go build -o /work/nc .
go test -c -o /work/pilot.test .
echo "setup done at $(git -C /work/repo rev-parse HEAD)"
