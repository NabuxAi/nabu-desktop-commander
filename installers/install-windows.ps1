# Run from a normal, non-elevated PowerShell session. No execution-policy changes.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$dialog = New-Object System.Windows.Forms.OpenFileDialog
$dialog.Title = 'Select your enrolled Nabu Commander agent.json'
$dialog.Filter = 'JSON files (*.json)|*.json'
if ($dialog.ShowDialog() -ne 'OK') { return }
if ([System.Windows.Forms.MessageBox]::Show('Install Nabu Desktop Commander for this user and start it at sign-in? Only use a trusted gateway. You can stop it through Task Scheduler.','Nabu Desktop Commander','OKCancel','Information') -ne 'OK') { return }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') {'arm64'} else {'amd64'}
$base = Join-Path $env:LOCALAPPDATA 'NabuCommander'
New-Item -ItemType Directory -Force -Path $base | Out-Null
$exe = Join-Path $base 'nabu-commander.exe'
$cfg = Join-Path $base 'agent.json'
$task = 'Nabu Desktop Commander (User)'
Stop-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue
Copy-Item (Join-Path $PSScriptRoot "..\bin\nabu-commander-windows-$arch.exe") $exe -Force
Copy-Item $dialog.FileName $cfg -Force
$identity = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
$action = New-ScheduledTaskAction -Execute $exe -Argument ('agent --config "'+$cfg+'"')
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $identity
$principal = New-ScheduledTaskPrincipal -UserId $identity -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -MultipleInstances IgnoreNew
Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName $task
[System.Windows.Forms.MessageBox]::Show('Installed. Use uninstall-windows.ps1 to remove startup.','Nabu Desktop Commander') | Out-Null
