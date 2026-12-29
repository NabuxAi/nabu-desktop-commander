#!/bin/sh
# Build the checkout in place. Keep the caller's working directory for relative paths.
set -eu
umask 077

case "${1-}" in
    -h|--help|help)
        cat <<'USAGE'
Nabu Commander · Linux / macOS · Go 1.25+
  sh run.sh                              Start locally on port 8787 or a free port if busy
  sh run.sh local --port 8788            Require this exact loopback port
  sh run.sh local --show-token           Print the private dashboard key and exit
  sh run.sh connect --no-browser         Pair with Nabu Cloud using a separate browser
  sh run.sh agent --config ./agent.json  Connect an enrolled agent in the foreground
  sh run.sh gateway --state ./state.json Use a configured NABULINK_ADMIN_TOKEN
  sh run.sh studio-check notes           Test date, note creation, edit and readback over local MCP
  sh run.sh studio-check blender         Build one new .blend using your installed Blender
  sh run.sh studio --allow checks,notes  Start a local stdio MCP server
  sh run.sh mcp-client --http URL        List tools on a trusted MCP endpoint
  sh run.sh version                      Print the Commander version

Other arguments go directly to the Commander CLI. See docs/linux.md for SSH access.
USAGE
        exit 0
        ;;
esac
if [ "$#" -eq 0 ]; then
    set -- local
fi

root=$(CDPATH='' cd -P "$(dirname "$0")" && pwd)
if ! go version 2>/dev/null | grep -q '^go version '; then
    echo 'Go 1.25+ is required to build this checkout. A prebuilt Commander binary can run "local" directly.' >&2
    exit 1
fi

mkdir -p "$root/bin"
go build -C "$root/src" -trimpath -o "$root/bin/nabu-commander" .
exec "$root/bin/nabu-commander" "$@"
