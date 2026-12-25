# Opens the local stack to Telegram through a temporary HTTPS tunnel (Cloudflare quick tunnel).
#
#   powershell -ExecutionPolicy Bypass -File scripts\tunnel.ps1         # start, or restart with a new address
#   powershell -ExecutionPolicy Bypass -File scripts\tunnel.ps1 -Stop   # stop, back to local-only mode
#
# Start: runs the tunnel, writes its address to WEBAPP_URL in .env, switches DEV_AUTH off
# (the app becomes reachable from the internet, fake logins must not work) and restarts the backend.
# Stop: removes the tunnel and restores WEBAPP_URL=http://localhost:<HTTP_PORT> and DEV_AUTH=true.
param([switch]$Stop)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$envFile = Join-Path $root ".env"
if (-not (Test-Path $envFile)) { throw ".env not found: copy .env.example to .env first" }

function Set-EnvValue([string]$name, [string]$value) {
    $lines = [System.IO.File]::ReadAllLines($envFile)
    $found = $false
    $lines = $lines | ForEach-Object {
        if ($_ -match "^\s*$name\s*=") { $found = $true; "$name=$value" } else { $_ }
    }
    if (-not $found) { $lines += "$name=$value" }
    [System.IO.File]::WriteAllLines($envFile, [string[]]$lines, (New-Object System.Text.UTF8Encoding $false))
}

function Get-EnvValue([string]$name, [string]$default) {
    $line = Select-String -Path $envFile -Pattern "^\s*$name\s*=(.*)$" | Select-Object -First 1
    if ($line) { return $line.Matches[0].Groups[1].Value.Trim() }
    return $default
}

if ($Stop) {
    docker compose --profile tunnel rm --stop --force tunnel | Out-Null
    $port = Get-EnvValue "HTTP_PORT" "8090"
    Set-EnvValue "WEBAPP_URL" "http://localhost:$port"
    Set-EnvValue "DEV_AUTH" "true"
    docker compose up -d --force-recreate backend | Out-Null
    Write-Host "Tunnel stopped. Local mode: http://localhost:$port (DEV_AUTH=true)"
    exit 0
}

# A quick tunnel gets a new address on every start, so always start a fresh one.
docker compose --profile tunnel rm --stop --force tunnel | Out-Null
docker compose --profile tunnel up -d tunnel | Out-Null

$url = $null
for ($i = 0; $i -lt 60 -and -not $url; $i++) {
    Start-Sleep -Seconds 1
    # via cmd: in Windows PowerShell 5.1 "2>&1" on a native command turns stderr into errors
    $logs = cmd /c "docker compose --profile tunnel logs tunnel 2>&1" | Out-String
    $m = [regex]::Match($logs, "https://[a-z0-9-]+\.trycloudflare\.com")
    if ($m.Success) { $url = $m.Value }
}
if (-not $url) { throw "Tunnel address did not appear in 60 s. See: docker compose --profile tunnel logs tunnel" }

Set-EnvValue "WEBAPP_URL" $url
Set-EnvValue "DEV_AUTH" "false"
docker compose up -d --force-recreate backend | Out-Null

Write-Host ""
Write-Host "Tunnel is up: $url"
Write-Host "  Telegram: send /start to the bot; the menu button and message buttons now open the Mini App."
Write-Host "  Browser:  $url  (one login form: the cabinet or the worker app opens by the role)"
Write-Host ""
Write-Host "WARNING: the app is now reachable from the internet. DEV_AUTH is off, but the demo staff passwords"
Write-Host "(scripts/demo_data.py) and ADMIN_PASSWORD work for anyone with the address - change them if it leaks."
Write-Host "Stop: powershell -ExecutionPolicy Bypass -File scripts\tunnel.ps1 -Stop"
