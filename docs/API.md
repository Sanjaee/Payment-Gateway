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

### Example: `GET /v1/currencies?amount_usd=1.00[&code=BTC]` (API Key Required)
```bash
curl -s "https://zacrypt.com/v1/currencies?amount_usd=1.00" \
  -H "X-API-Key: $ZACRYPT_PK" \
  -H "X-API-Secret: $ZACRYPT_SK"
```
```json
{
  "quote_currency": "USD",
  "quote_amount_usd": "1.00",
  "currencies": [
    { "code": "BTC", "currency": "BTC", "chain": "bitcoin", "image_url": "https://lostmedia.pro/uploads/chain-btc.png", "icon": "https://lostmedia.pro/uploads/chain-btc.png", "price_usd": "49261.18", "estimated_amount": "0.00002030", "estimated_units": 2030, "meets_minimum": true, "min_amount_usd": "0.27" },
    { "code": "SOL", "currency": "SOL", "chain": "solana", "image_url": "https://lostmedia.pro/uploads/chain-sol.png", "icon": "https://lostmedia.pro/uploads/chain-sol.png", "price_usd": "61.28", "estimated_amount": "0.016318538", "estimated_units": 16318538, "meets_minimum": true, "min_amount_usd": "0.01" },
    { "code": "USDC_SOL", "currency": "USDC", "chain": "solana", "image_url": "https://lostmedia.pro/uploads/chain-usdc.png", "icon": "https://lostmedia.pro/uploads/chain-usdc.png", "price_usd": "1.00", "estimated_amount": "1.00", "estimated_units": 1000000, "meets_minimum": true, "min_amount_usd": "0.01" },
    { "code": "USDT_SOL", "currency": "USDT", "chain": "solana", "image_url": "https://lostmedia.pro/uploads/chain-usdt.png", "icon": "https://lostmedia.pro/uploads/chain-usdt.png", "price_usd": "1.00", "estimated_amount": "1.00", "estimated_units": 1000000, "meets_minimum": true, "min_amount_usd": "0.01" },
    { "code": "HYPE", "currency": "HYPE", "chain": "hyperevm", "image_url": "https://lostmedia.pro/uploads/chain-hype.png", "icon": "https://lostmedia.pro/uploads/chain-hype.png", "price_usd": "69.04", "estimated_amount": "0.014484356", "estimated_units": 14484356, "meets_minimum": true, "min_amount_usd": "0.01" }
  ]
}
```
Pass `"code"` and `"amount_usd"` directly into `POST /v1/invoices` (e.g. `{"code":"BTC","amount_usd":"1.00","mode":"whitelabel","white_label":true}`) — Zacrypt converts USD using live global rates and locks the exact crypto amount. Append `?all=true` to list coins not yet enabled on your merchant account.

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
