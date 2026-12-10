# Testing Guide — BTC Gateway

## 1. Go Unit Tests
```powershell
Push-Location services/api
go vet ./...
go test -v ./...
Pop-Location
```

## 2. Frontend Unit Tests, Typecheck & Build
```powershell
Push-Location apps/web
npm run test
npm run typecheck
npm run build
Pop-Location
```

## 3. Live Regtest End-to-End Verification
Boots `deployments/regtest/docker-compose.yml` (`bitcoind` 28.1, `postgres` 17, `redis` 7, `api`, `listener`, `web`, `nginx`), runs Go integration tests (`-tags=integration`, including real Bitcoin Core payments, reorgs via `invalidateblock`, webhook HMAC delivery, and P2WPKH+P2TR PSBT withdrawals), and runs Playwright E2E:
```powershell
.\scripts\run-regtest-tests.ps1
```
