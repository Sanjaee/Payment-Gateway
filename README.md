# BTC Gateway — Non-Custodial White-Label Bitcoin Payment Infrastructure

Production-oriented, non-custodial Bitcoin payment gateway inspired by Midtrans, Xendit, and Coinbase Commerce, built with **Next.js App Router (TypeScript)**, **Go (Golang)**, **PostgreSQL**, **Redis**, **Bitcoin Core (Regtest / Signet / Mainnet)**, and **Nginx**.

## Core Architecture & Non-Negotiable Principles

- **Non-Custodial by Default**: BIP39 recovery phrases (12 or 24 words + optional passphrase) are generated in the browser via CSPRNG and encrypted locally in IndexedDB (`PBKDF2-SHA256` 600,000 rounds + `AES-256-GCM`). Private keys and mnemonics are **never** transmitted to or stored by the Go backend or PostgreSQL.
- **Phantom-Compatible HD Derivation**:
  - Native SegWit (BIP84): `m/84'/0'/0'/0/index` (Mainnet `bc1q...`), `m/84'/1'/0'/0/index` (Signet `tb1q...` / Regtest `bcrt1q...`)
  - Taproot (BIP86): `m/86'/0'/0'/0/index` (Mainnet `bc1p...`), `m/86'/1'/0'/0/index` (Signet `tb1p...` / Regtest `bcrt1p...`)
- **Unique Deposit Address Per Invoice**: Each invoice locks `wallet_accounts` atomically and derives the next sequential unused HD address from the merchant's watch-only `xpub`/`tpub`.
- **Integer Satoshi Accounting**: All Bitcoin calculations use integer satoshis (`BIGINT` in PostgreSQL, `math/big.Rat` for fiat-to-satoshi conversion in Go, `BigInt` in TypeScript). Zero floating-point financial arithmetic.
- **Real-Time Blockchain Engine**: Bitcoin Core ZMQ (`rawtx` + `hashblock`) paired with a sequential block scanner, PostgreSQL advisory locks, reorg rollback + `reorg_reversal` ledger entries, and WebSocket/SSE live UI updates.
- **Non-Custodial Withdrawals**: Backend builds an unsigned BIP174/BIP371 PSBT; the browser verifies recipient, amount, fee, and locally re-derived change ownership, signs locally, and submits the signed raw transaction for `testmempoolaccept` + `sendrawtransaction`.

## Quick Start (Regtest Development Stack)

```powershell
# 1. Start Bitcoin Core Regtest, PostgreSQL 17, Redis 7, Go API, Listener, Next.js Web, and Nginx
docker compose -f deployments/regtest/docker-compose.yml up -d --build

# 2. Check health (db, redis, bitcoin_rpc)
Invoke-RestMethod http://localhost:3000/api/v1/health

# 3. Open Web Application
# http://localhost:3000
```

## Automated Verification Suites

```powershell
# Go unit tests
Push-Location services/api
go test -v ./...
Pop-Location

# Frontend Vitest (BIP39, Phantom BIP84/BIP86 vectors, AES-256-GCM vault, P2WPKH/P2TR PSBT signing)
Push-Location apps/web
npm run test
npm run typecheck
npm run build
Pop-Location

# Full live Regtest suite (Docker Compose + Go Integration + Playwright E2E)
.\scripts\run-regtest-tests.ps1
```

## Documentation

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
- [docs/DATABASE.md](docs/DATABASE.md)
- [docs/API.md](docs/API.md)
- [docs/WALLET-FLOW.md](docs/WALLET-FLOW.md)
- [docs/SECURITY.md](docs/SECURITY.md)
- [docs/TESTING.md](docs/TESTING.md)
- [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)
