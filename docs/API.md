# API Reference — Zacrypt

## Merchant Gateway REST API (`/v1/*`)
Authenticated via `X-API-Key` + `X-API-Secret` (or `Authorization: Bearer <pk>:<sk>`), validated against `api_ip_allowlists` (fail-closed for `live` when configured), Redis rate limiting, and granular `api_permissions`.

- `GET /v1/currencies` (any active API key — returns enabled coins `BTC`, `SOL`, `USDC_SOL` with live USD prices and `code` for `POST /v1/invoices`)
- `POST /v1/invoices` (`invoices:create`, supports `Idempotency-Key` and `code`)
- `GET /v1/invoices` (`invoices:read`)
- `GET /v1/invoices/{id}` (`invoices:read`)
- `GET /v1/transactions` (`transactions:read`)
- `GET /v1/balance` (`balance:read`)
- `GET/POST/DELETE /v1/webhooks` (`webhooks:manage`)
- `POST /v1/withdrawals/request` (`withdrawals:request` — creates `pending_signature` PSBT only)

### Example: `GET /v1/currencies` (API Key Required)
```bash
curl -s https://zacrypt.com/v1/currencies \
  -H "X-API-Key: $ZACRYPT_PK" \
  -H "X-API-Secret: $ZACRYPT_SK"
```
```json
{
  "currencies": [
    { "code": "BTC", "currency": "BTC", "chain": "bitcoin", "network": "mainnet", "decimals": 8, "min_amount": "0.00000546", "price_usd": "85000.00" },
    { "code": "SOL", "currency": "SOL", "chain": "solana", "network": "mainnet-beta", "decimals": 9, "min_amount": "0.000100000", "price_usd": "180.00" },
    { "code": "USDC_SOL", "currency": "USDC", "chain": "solana", "network": "mainnet-beta", "decimals": 6, "min_amount": "0.01", "price_usd": "1.00" }
  ],
  "quote_currency": "USD"
}
```
Pass the returned `"code"` (e.g. `"BTC"`, `"SOL"`, `"USDC_SOL"`) into `POST /v1/invoices`. Append `?all=true` to list all coins including currencies not yet enabled on your merchant account.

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
