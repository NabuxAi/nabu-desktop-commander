#!/bin/bash
set -eu
cd -P "$(dirname "$0")"
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
exec /bin/bash ./Assist-Mac.command --offline
