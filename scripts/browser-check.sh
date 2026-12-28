#!/usr/bin/env bash
# Local/CI release gate. Never reports success for a skipped live test.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if ! command -v go >/dev/null || ! go version | grep -Eq '^go version go1\.(2[5-9]|[3-9][0-9])([. ]|$)'; then
  echo "BLOCKED: Go 1.25+ SDK is required" >&2
  exit 2
fi
for bin in node npm python3; do
  command -v "$bin" >/dev/null || { echo "BLOCKED: $bin required" >&2; exit 2; }
done
chrome="${NABU_BROWSER_CHROME_BIN:-}"
if [[ -z "$chrome" ]]; then
  chrome="$(command -v google-chrome || command -v google-chrome-stable || command -v chromium || true)"
fi
if [[ -z "$chrome" && -x '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' ]]; then
  chrome='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
fi
if [[ -z "$chrome" ]]; then echo 'BLOCKED: Chrome 150+ required' >&2; exit 2; fi
if [[ "$chrome" != /* || ! -f "$chrome" || ! -x "$chrome" ]]; then
  echo 'BLOCKED: NABU_BROWSER_CHROME_BIN must name an absolute, executable browser file' >&2
  exit 2
fi
# Run the MCP check with the same executable whose version was verified here.
export NABU_BROWSER_CHROME_BIN="$chrome"
version="$("$chrome" --version)"
echo "$version"
major="$(printf '%s\n' "$version" | sed -nE 's/^[^0-9]*([0-9]+).*/\1/p')"
if [[ ! "$major" =~ ^[0-9]+$ || "$major" -lt 150 ]]; then
  echo 'BLOCKED: Chrome 150+ required' >&2; exit 2
fi
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
npm install --prefix "$tmp" --no-audit --no-fund --save-exact chrome-devtools-mcp@1.17.0
export NABU_BROWSER_LIVE_ENTRY
NABU_BROWSER_LIVE_ENTRY="$(node - "$tmp" <<'JS'
const fs = require('node:fs'), path = require('node:path');
const dir = path.resolve(process.argv[2], 'node_modules/chrome-devtools-mcp');
const manifest = JSON.parse(fs.readFileSync(path.join(dir,'package.json'),'utf8'));
if(manifest.version !== '1.17.0') throw Error('Unexpected MCP package version');
const entry = path.resolve(dir,manifest.bin['chrome-devtools-mcp']);
if(!entry.startsWith(dir+path.sep)||!fs.statSync(entry).isFile()) throw Error('Invalid MCP entry');
console.log(entry);
JS
)"
cd "$root/src"
go test -count=1 -v ./... | tee "$tmp/go-tests.log"
grep -q '^--- PASS: TestBrowserLiveMCP ' "$tmp/go-tests.log" || { echo 'BLOCKED: live Chrome test did not pass' >&2; exit 1; }
go vet ./...
go build ./...
python3 "$root/scripts/test-browser-crm-report.py" -v
node "$root/scripts/test-browser-dashboard.cjs"
echo 'Full Go, live Chrome MCP, dashboard plan and CRM contract gates passed.'
