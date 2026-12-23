# The same checks as verify.sh, started from PowerShell with the bash of Git for Windows.
param([switch]$Quick, [switch]$Full, [switch]$Strict)
$git = (Get-Command git -ErrorAction Stop).Source
$bash = $null
for ($dir = Split-Path $git; $dir -and -not $bash; $dir = Split-Path $dir) {
    $try = Join-Path $dir 'bin\bash.exe'
    if ((Test-Path $try) -and (Test-Path (Join-Path $dir 'git-bash.exe'))) { $bash = $try }
}
if (-not $bash) { Write-Error 'Git for Windows is needed: its bash.exe was not found.'; exit 2 }
$options = @()
if ($Quick) { $options += '--quick' }
if ($Full) { $options += '--full' }
if ($Strict) { $options += '--strict' }
& $bash (Join-Path $PSScriptRoot 'verify.sh').Replace('\', '/') @options
exit $LASTEXITCODE
