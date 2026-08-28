param(
    [int]$LoadUsers = 50,
    [int]$LoadStock = 10,
    [switch]$SkipLoad,
    [switch]$SkipFaults,
    [switch]$SkipChaos
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root
$Compose = 'deploy/docker-compose.yml'

function Invoke-PythonScript([string]$Script) {
    if (Get-Command python -ErrorAction SilentlyContinue) {
        & python $Script
    } elseif (Get-Command py -ErrorAction SilentlyContinue) {
        & py -3 $Script
    } else {
        throw 'Python 3 is required for FlashSale verification.'
    }
    if ($LASTEXITCODE -ne 0) {
        throw "Python verification script failed: $Script"
    }
}

function Wait-Ready([int]$Seconds = 180) {
    $deadline = (Get-Date).AddSeconds($Seconds)
    do {
        try {
            $ready = Invoke-RestMethod -Uri 'http://127.0.0.1:8081/readyz' -TimeoutSec 5
            if ($ready.code -eq 200) { return }
        } catch {}
        Start-Sleep -Seconds 2
    } while ((Get-Date) -lt $deadline)
    throw 'API did not become ready.'
}

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw 'Docker Desktop with Compose v2 is required.'
}

if (-not (Test-Path '.env')) {
    Copy-Item '.env.example' '.env'
    Write-Host 'Created .env from .env.example for local FlashSale verification.' -ForegroundColor Yellow
}

$PreviousFault = $env:FAULT_INJECTION_ENABLED
$PreviousMock = $env:PAYMENT_ENABLE_MOCK
$Succeeded = $false

try {
    # Full-stack verification temporarily enables deterministic faults and the
    # local-only mock payment endpoint. `finally` restores the caller/.env mode.
    $env:FAULT_INJECTION_ENABLED = 'true'
    $env:PAYMENT_ENABLE_MOCK = 'true'

    Write-Host '1. Validate Docker Compose and build the application stack' -ForegroundColor Cyan
    docker compose -f $Compose config | Out-Null
    docker compose -f $Compose up -d --build
    Wait-Ready

    Write-Host '2. Normal full-chain smoke test' -ForegroundColor Cyan
    Invoke-PythonScript 'tests/integration/smoke_test.py'

    if (-not $SkipFaults) {
        Write-Host '3. Deterministic transaction/message fault windows' -ForegroundColor Cyan
        Invoke-PythonScript 'tests/fault/fault_test.py'
    } else {
        Write-Host '3. Deterministic fault test skipped by request.' -ForegroundColor Yellow
    }

    if (-not $SkipLoad) {
        Write-Host '4. Concurrent load + shared-product inventory competition' -ForegroundColor Cyan
        $env:FLASHSALE_LOAD_USERS = [string]$LoadUsers
        $env:FLASHSALE_LOAD_STOCK = [string]$LoadStock
        Invoke-PythonScript 'tests/load/load_test.py'
    } else {
        Write-Host '4. Load test skipped by request.' -ForegroundColor Yellow
    }

    if (-not $SkipChaos) {
        Write-Host '5. Real Docker service outage/recovery drills' -ForegroundColor Cyan
        Invoke-PythonScript 'tests/chaos/chaos_test.py'
    } else {
        Write-Host '5. Real chaos test skipped by request.' -ForegroundColor Yellow
    }

    Write-Host '6. Database/message consistency audit' -ForegroundColor Cyan
    Invoke-PythonScript 'tests/integration/consistency_audit.py'
    $Succeeded = $true
}
finally {
    Write-Host '7. Restore the stack to the caller/.env runtime mode' -ForegroundColor Cyan

    if ($null -eq $PreviousFault) {
        Remove-Item Env:FAULT_INJECTION_ENABLED -ErrorAction SilentlyContinue
    } else {
        $env:FAULT_INJECTION_ENABLED = $PreviousFault
    }

    if ($null -eq $PreviousMock) {
        Remove-Item Env:PAYMENT_ENABLE_MOCK -ErrorAction SilentlyContinue
    } else {
        $env:PAYMENT_ENABLE_MOCK = $PreviousMock
    }

    # Recreate only services whose runtime behavior depends on the temporary
    # verification flags. Dependencies are started automatically if a chaos case
    # left any of them stopped.
    docker compose -f $Compose up -d --force-recreate flashsale-rpc api web
    try { Wait-Ready } catch { Write-Host 'Warning: stack restoration readiness check failed.' -ForegroundColor Yellow }
}

if (-not $Succeeded) {
    throw 'FlashSale verification did not complete successfully.'
}

docker compose -f $Compose ps
Write-Host 'FlashSale full-chain verification passed.' -ForegroundColor Green
