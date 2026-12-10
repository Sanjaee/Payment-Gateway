# API Reference — BTC Gateway

## Merchant Gateway REST API (`/v1/*`)
Authenticated via `X-API-Key` + `X-API-Secret` (or `Authorization: Bearer <pk>:<sk>`), validated against `api_ip_allowlists` (fail-closed for `live` when configured), Redis rate limiting, and granular `api_permissions`.

- `POST /v1/invoices` (`invoices:create`, supports `Idempotency-Key`)
- `GET /v1/invoices` (`invoices:read`)
- `GET /v1/invoices/{id}` (`invoices:read`)
- `GET /v1/transactions` (`transactions:read`)
- `GET /v1/balance` (`balance:read`)
- `GET/POST/DELETE /v1/webhooks` (`webhooks:manage`)
- `POST /v1/withdrawals/request` (`withdrawals:request` — creates `pending_signature` PSBT only)

## Dashboard Session API (`/api/v1/*`)
Authenticated via `btc_gw_session` HTTP-only cookie + `X-CSRF-Token` on all mutating methods:
- Auth & Sessions: `/api/v1/auth/google/start`, `/callback`, `/regtest-login` (regtest only), `/me`, `/logout`, `/sessions`
- Wallet: `/api/v1/wallets/register`, `/me`, `/addresses`, `/addresses/next`, `/utxos`
- Invoices & Overview: `/api/v1/dashboard/overview`, `/api/v1/invoices`, `/api/v1/transactions`
- Withdrawals: `/api/v1/withdrawals`, `/fee-estimate`, `/max-spend`, `/prepare`, `/{id}/broadcast`, `/{id}/cancel`
- Developer & Settings: `/api/v1/api-keys`, `/api/v1/ip-allowlists`, `/api/v1/webhooks/*`, `/api/v1/merchant/branding`, `/api/v1/settings/notifications`, `/api/v1/audit-logs`

## Public Hosted Checkout API (Unauthenticated)
- `GET /api/v1/checkout/{publicId}` — Public invoice & white-label branding only (zero secrets)
- `GET /api/v1/checkout/{publicId}/events` — Real-time Server-Sent Events stream
