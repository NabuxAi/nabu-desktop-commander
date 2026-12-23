# Installs the local testing mode for AI tools on this computer (this user only).
# It adds no startup entry and no background service: an AI tool starts it when
# needed. Run it again to update.
param(
  [Parameter(Mandatory)][string]$Exe,
  [string]$Target = (Join-Path $env:USERPROFILE '.nabu-commander')
)
$ErrorActionPreference = 'Stop'
$driver = 'chrome-devtools-mcp@1.17.0'

if (-not (Test-Path -LiteralPath $Exe -PathType Leaf)) { throw "Not found: $Exe" }
if (-not (Get-Command node -ErrorAction SilentlyContinue)) { throw 'Install Node.js LTS first; the browser part needs it.' }
$browser = Join-Path $Target 'browser'
New-Item -ItemType Directory -Force -Path $browser | Out-Null

# npm checks the package against the registry's hash; no package script runs.
& npm install $driver --prefix $browser --save-exact --ignore-scripts --no-audit --no-fund --prefer-offline
if ($LASTEXITCODE -ne 0) { throw 'The browser part could not be installed.' }

# A program in use cannot be overwritten, but it can be renamed.
$file = Join-Path $Target 'nabu-commander.exe'
Get-ChildItem -LiteralPath $Target -Filter 'nabu-commander.old-*.exe' | ForEach-Object {
  try { Remove-Item -LiteralPath $_.FullName -ErrorAction Stop } catch { }
}
if (Test-Path -LiteralPath $file) {
  Move-Item -LiteralPath $file -Destination (Join-Path $Target ("nabu-commander.old-{0:yyyyMMddHHmmss}.exe" -f (Get-Date)))
}
Copy-Item -LiteralPath $Exe -Destination $file

Write-Output "Installed: $file"
Write-Output 'Connect Claude Code:'
Write-Output "  claude mcp add --scope user nabu-commander -- `"$file`" local"
Write-Output 'Connect Codex:'
Write-Output "  codex mcp add nabu-commander -- `"$file`" local"
Write-Output "To remove it: run 'claude mcp remove --scope user nabu-commander' and 'codex mcp remove nabu-commander', then delete $Target"
