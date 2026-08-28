param([switch]$Volumes)
$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

if ($Volumes) {
    docker compose -f deploy/docker-compose.yml down -v
} else {
    docker compose -f deploy/docker-compose.yml down
}
