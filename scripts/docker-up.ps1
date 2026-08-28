$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

if (-not (Test-Path '.env')) {
    Copy-Item '.env.example' '.env'
    Write-Host 'Created .env from .env.example. Review secrets before non-local deployment.' -ForegroundColor Yellow
}

docker compose -f deploy/docker-compose.yml config | Out-Null
docker compose -f deploy/docker-compose.yml up -d --build

docker compose -f deploy/docker-compose.yml ps
Write-Host 'FlashSale stack started. Web: http://localhost:8080  API: http://localhost:8081  RabbitMQ: http://localhost:15672' -ForegroundColor Green
