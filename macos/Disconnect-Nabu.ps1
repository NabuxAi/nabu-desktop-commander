# User-session only. The caller has already matched the enrollment, executable
# and start time. Recheck the PID immediately before a graceful stop.
param(
    [Parameter(Mandatory)][int]$TargetPid,
    [Parameter(Mandatory)][ValidateSet('com.nabuxai.desktop-commander','com.nabuxai.nabucommander.central-agent','foreground')][string]$JobLabel,
    [Parameter(Mandatory)][string]$StartedAt
)
$ErrorActionPreference = 'Stop'
if (-not $IsMacOS -or $TargetPid -le 1) { exit 2 }
$uidText = (& /usr/bin/id -u).Trim()
if ($uidText -notmatch '^[1-9][0-9]*$') { exit 2 }
if ($JobLabel -ne 'foreground') {
    $job = "gui/$uidText/$JobLabel"
    $description = (& /bin/launchctl print $job 2>$null) -join "`n"
    if ($LASTEXITCODE -ne 0 -or $description -notmatch "(?m)^\s*pid = $TargetPid\s*$") { exit 3 }
}
$owner = (& /bin/ps -p $TargetPid -o uid=).Trim()
$processName = [System.IO.Path]::GetFileName((& /bin/ps -ww -p $TargetPid -o comm=).Trim())
if ($processName -cnotin @('nabu-commander', 'nabu-darwin-arm64', 'nabu-darwin-amd64', 'nabu-commander-darwin-arm64', 'nabu-commander-darwin-amd64')) { exit 3 }
$started = (& /bin/ps -p $TargetPid -o lstart=).Trim()
if ($owner -ne $uidText -or $started -ne $StartedAt) { exit 3 }
if ($JobLabel -eq 'foreground') {
    & /bin/kill -INT $TargetPid
} else {
    & /bin/launchctl bootout $job
}
exit $LASTEXITCODE
