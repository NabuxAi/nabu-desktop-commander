$task = 'Nabu Desktop Commander (User)'
Stop-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName $task -Confirm:$false -ErrorAction SilentlyContinue
Write-Host 'Agent stopped and startup removed. Configuration and logs retained.'
