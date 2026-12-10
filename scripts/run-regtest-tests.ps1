$ErrorActionPreference = "Stop"

Write-Host "1. Starting Regtest Docker Compose stack..."
docker compose -f deployments/regtest/docker-compose.yml up -d --build

Write-Host "2. Waiting for API health (DB + Redis + Bitcoin Core RPC)..."
$healthy = $false
for ($i = 0; $i -lt 45; $i++) {
    try {
        $resp = Invoke-RestMethod -Uri "http://localhost:3000/api/v1/health" -Method GET
        if ($resp.db -eq "up" -and $resp.redis -eq "up" -and $resp.bitcoin_rpc -eq "up") {
            $healthy = $true
            break
        }
    } catch {}
    Start-Sleep -Seconds 2
}
if (-not $healthy) {
    throw "Regtest stack did not become healthy in time."
}

Write-Host "3. Running Go Unit Tests..."
Push-Location services/api
go test -v ./...
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "Go unit tests failed." }

Write-Host "4. Running Go Regtest Integration Tests..."
$env:TEST_DATABASE_URL = "postgres://btcgateway:regtest-pg-pass@localhost:5432/btcgateway_regtest?sslmode=disable"
$env:TEST_REDIS_URL = "redis://localhost:6379/0"
$env:TEST_BITCOIN_RPC_URL = "http://127.0.0.1:18443"
$env:TEST_API_BASE_URL = "http://localhost:3000"
go test -tags=integration -v ./internal/blockchain/...
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "Go integration tests failed." }
Pop-Location

Write-Host "5. Running Frontend Unit Tests & Build Check..."
Push-Location apps/web
npm run test
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "Frontend Vitest failed." }

Write-Host "6. Running Live Regtest Gateway Playwright E2E..."
$env:REGTEST_BASE_URL = "http://localhost:3000"
npx playwright test e2e/regtest_gateway.spec.ts
if ($LASTEXITCODE -ne 0) { Pop-Location; throw "Playwright E2E failed." }
Pop-Location

Write-Host "All Regtest unit, integration, and E2E tests passed!"
