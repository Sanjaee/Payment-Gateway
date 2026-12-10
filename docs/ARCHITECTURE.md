# Architecture — BTC Gateway

## Monorepo Topology
- `apps/web/`: Next.js 15 App Router (TypeScript strict, Tailwind CSS v4, TanStack Query, React Hook Form + Zod, Zustand, `@scure/bip39`, `@scure/bip32`, `@scure/btc-signer`). Runs as a standalone Node 24 server on port `3000` behind Nginx.
- `services/api/`: Go 1.26 (`btc-gateway/api`) providing two binaries:
  - `cmd/api`: HTTP/REST + WebSocket + SSE server (`:8081`) using `chi`, `pgx/v5`, `go-redis/v9`, `gorilla/websocket`, `btcd`, and OpenTelemetry tracing + `log/slog` JSON structured logs.
  - `cmd/listener`: Background workers running Bitcoin Core ZMQ + sequential block scanner, invoice expiration sweeper, and HMAC-SHA256 webhook delivery worker.
- `deployments/{regtest,signet,mainnet}/`: Strictly isolated Docker Compose stacks (`bitcoind`, `postgres`, `redis`, `api`, `listener`, `web`, `nginx`).
- `scripts/`: Regtest mining (`regtest-mine.ps1`), Regtest faucet (`regtest-faucet.ps1`), full Regtest test runner (`run-regtest-tests.ps1`), and PostgreSQL backups (`backup-postgres.sh`, `backup-postgres.ps1`).

## Non-Custodial Trust Boundary
- **Browser (`apps/web`)**: Owns CSPRNG entropy, BIP39 mnemonic generation/import, optional BIP39 passphrase, IndexedDB `PBKDF2-SHA256 + AES-256-GCM` encrypted vault, BIP84/BIP86 key derivation, and local PSBT verification & signing.
- **Backend (`services/api` + PostgreSQL + Redis)**: Stores only watch-only account `xpub`/`tpub` and `wpkh(...)`/`tr(...)` descriptors, public addresses, invoices, UTXOs, ledger entries, API key hashes, encrypted webhook secrets, and audit logs. Never handles mnemonics, seeds, `xprv`, or private keys.
