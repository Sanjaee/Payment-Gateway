# AGENTS.md — Non-Custodial White-Label Bitcoin Payment Gateway (`btc-gateway`)

Persistent context for AI coding agents.

## 1. Product & Non-Negotiable Invariants
- **Goal**: Production-oriented, non-custodial white-label Bitcoin payment gateway (inspired by Midtrans, Xendit, Coinbase Commerce) backed by Bitcoin Core (`regtest` -> `signet` -> `mainnet`), PostgreSQL 17, Redis 7, Go services, and Next.js App Router.
- **Google-Only Auth**: Users sign in exclusively via Google OAuth (`email_verified = true`); no password-based login. Google identity never controls or replaces Bitcoin private keys.
- **Integer Satoshi Accounting**: All Bitcoin financial math uses integer satoshis (`BIGINT` in PostgreSQL, `math/big.Rat` in Go, `BigInt` in TypeScript). Fiat values (`IDR`, `USD`, `EUR`) are informational/quote references only.
- **Non-Custodial Boundary**:
  - Browser (`apps/web`) owns CSPRNG entropy, BIP39 mnemonics (12/24 words + optional passphrase), IndexedDB `PBKDF2-SHA256 + AES-256-GCM` local encrypted vault, BIP84/BIP86 key derivation, and local PSBT signing.
  - Go backend (`services/api`) and PostgreSQL **MUST NEVER** receive, log, or store mnemonics, seeds, `xprv`/`tprv`, or private keys. Backend tracks watch-only account `xpub`/`tpub` and public descriptors (`wpkh(...)` + `tr(...)`).
  - Never broadcast a withdrawal before explicit user review and local PSBT signing.

## 2. Monorepo Layout
```text
.
├── AGENTS.md
├── README.md
├── docker-compose.yml              # Points to deployments/regtest/docker-compose.yml
├── apps/web/                       # Next.js 15 App Router + TS strict + Tailwind v4 + TanStack Query + RHF + Zod + Zustand
│   ├── e2e/                        # Playwright E2E tests against live Regtest stack
│   └── src/
│       ├── app/                    # /, /login, /onboarding, /checkout/[invoiceId], /dashboard, /wallet, /invoices, /transactions, /withdrawals, /api-keys, /ip-allowlist, /webhooks, /developers, /white-label, /security, /settings
│       ├── components/             # layout/DashboardShell.tsx, ui/primitives.tsx, providers.tsx
│       └── lib/
│           ├── bitcoin/            # networks.ts, mnemonic.ts, derivation.ts, address.ts, phantom.ts, signer.ts, vault.ts
│           ├── stores/             # vaultStore.ts, themeStore.ts
│           └── api/                # client.ts, schemas.ts, ws.ts
├── services/api/                   # Go module (btc-gateway/api: cmd/api + cmd/listener)
│   ├── cmd/api/                    # REST (/v1/* & /api/v1/*) + WebSocket + Checkout SSE HTTP server
│   ├── cmd/listener/               # ZMQ + sequential block scanner + invoice expiration + webhook delivery worker
│   ├── internal/
│   │   ├── address/                # BIP84 + BIP86 watch-only descriptor & address derivation
│   │   ├── auth/                   # Google OAuth PKCE, session cookies, CSRF
│   │   ├── bitcoin/                # Bitcoin Core JSON-RPC client
│   │   ├── blockchain/             # Block scanner, confirmation tracker, reorg rollback
│   │   ├── config/                 # Network & secret validation
│   │   ├── invoice/                # Invoice creation, state machine, expiration worker
│   │   ├── observability/          # Structured slog JSON + OpenTelemetry + secret redaction
│   │   ├── rates/                  # Rational fiat/BTC exchange-rate snapshots + Redis cache
│   │   ├── redisclient/            # Redis rate limiting & caching
│   │   ├── repository/             # Atomic PostgreSQL queries, ledger, checkpoints
│   │   ├── security/               # Trusted-proxy CIDR allowlist, API keys, AES-GCM, CORS, headers
│   │   ├── webhook/                # HMAC-SHA256 signing & exponential-backoff delivery worker
│   │   ├── websocket/              # Merchant WS hub + public checkout SSE stream
│   │   └── withdrawal/             # Unsigned BIP174/BIP371 PSBT builder & broadcast verifier
│   └── migrations/                 # Normalized PostgreSQL SQL migrations (001_gateway_schema)
├── deployments/{regtest,signet,mainnet}/
├── scripts/                        # Regtest test runner, mining/faucet helpers, PG backup scripts
└── docs/                           # ARCHITECTURE, DATABASE, API, WALLET-FLOW, SECURITY, TESTING, DEPLOYMENT
```

## 3. Verification Commands
- Go unit tests: `Push-Location services/api; go vet ./...; go test -v ./...; Pop-Location`
- Frontend unit + typecheck + build: `Push-Location apps/web; npm run test; npm run typecheck; npm run build; Pop-Location`
- Full live Regtest suite: `.\scripts\run-regtest-tests.ps1`
