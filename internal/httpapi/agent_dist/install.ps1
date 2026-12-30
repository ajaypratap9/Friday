# Auto-detect Windows installer served by FRIDAY coordinator (GET /install.ps1).
# Usage in PowerShell:
#   $env:FRIDAY_TOKEN="<TOKEN>"; irm https://43.204.217.190:18443/install.ps1 | iex
$ErrorActionPreference = "Stop"

$Server = if ($env:FRIDAY_SERVER) { $env:FRIDAY_SERVER.TrimEnd('/') } else { "__FRIDAY_SERVER_URL__" }
$Token = $env:FRIDAY_TOKEN
if (-not $Token) {
  $Token = Read-Host "Paste your FRIDAY device/admin token"
}
if (-not $Token) {
  throw "FRIDAY_TOKEN is required."
}

$Arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
Write-Host "[FRIDAY Installer] Detected Windows ($Arch) -> $Server"

$InstallDir = Join-Path $env:USERPROFILE ".friday"
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

$Python = (Get-Command python -ErrorAction SilentlyContinue)
if (-not $Python) { $Python = (Get-Command python3 -ErrorAction SilentlyContinue) }
if (-not $Python) {
  throw "Python 3 is required. Install Python 3 from python.org or Microsoft Store and re-run."
}

$CaPath = Join-Path $InstallDir "ca.crt"
$AgentPath = Join-Path $InstallDir "friday_agent.py"
$EnvPath = Join-Path $InstallDir "pc-agent.env"

Invoke-WebRequest -UseBasicParsing -Uri "$Server/install/ca.crt" -OutFile $CaPath
Invoke-WebRequest -UseBasicParsing -Uri "$Server/install/agent.py" -OutFile $AgentPath

$EnvLines = @(
  "FRIDAY_COORDINATOR_URL=$Server",
  "FRIDAY_DEV_TOKEN=$Token",
  "FRIDAY_CA_FILE=$CaPath"
)
if ($env:FRIDAY_DEVICE_NAME) { $EnvLines += "FRIDAY_DEVICE_NAME=$($env:FRIDAY_DEVICE_NAME)" }
if ($env:FRIDAY_DEVICE_ID)   { $EnvLines += "FRIDAY_DEVICE_ID=$($env:FRIDAY_DEVICE_ID)" }
$EnvLines | Set-Content -Encoding UTF8 -Path $EnvPath

Write-Host "[FRIDAY Installer] Testing connection..."
& $Python.Source $AgentPath --once

$Startup = [Environment]::GetFolderPath("Startup")
$CmdFile = Join-Path $Startup "FRIDAY-Agent.cmd"
"@echo off`r`nstart `"`" /min `"$($Python.Source)`" `"$AgentPath`"" | Set-Content -Encoding ASCII -Path $CmdFile

try {
  $Action = New-ScheduledTaskAction -Execute $Python.Source -Argument "`"$AgentPath`""
  $Trigger = New-ScheduledTaskTrigger -AtLogOn
  $Settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
  Register-ScheduledTask -TaskName "FRIDAYCompanionAgent" -Action $Action -Trigger $Trigger -Settings $Settings -Force | Out-Null
} catch {
  # Startup folder launcher above remains active on restricted accounts.
}

Start-Process -WindowStyle Hidden -FilePath $Python.Source -ArgumentList "`"$AgentPath`""
Write-Host "[FRIDAY Installer] Done! Persistent Windows background service active."
