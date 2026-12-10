# Security & Threat Model — BTC Gateway

## Implemented Controls
- **Zero Server Custody**: Go backend rejects `xprv`/`tprv` keys during registration (`address.ValidateAccountDescriptor`). Private keys and mnemonics never leave the browser.
- **Google OAuth + Session Hardening**: PKCE `S256` + `state` cookie, `email_verified = true` enforcement, `HttpOnly` + `SameSite=Lax` + `Secure` (HTTPS) session cookies, constant-time `X-CSRF-Token` validation, device session revocation.
- **API Credentials & IP Allowlist**: CSPRNG credentials, SHA-256 secret hashing with constant-time compare, `TRUSTED_PROXY_CIDRS`-gated `X-Forwarded-For` parsing, fail-closed Live IP allowlist, `api.ip_rejected` audit logging, Redis rate limiting.
- **Webhook Verification**: AES-256-GCM encrypted secrets at rest, `X-BTCGateway-Signature: t=<ts>,v1=<hmac_sha256>` with replay timestamp check.
- **Headers & Input Safety**: Strict CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, 2MB body cap, parameterized `pgx` SQL queries, secret redaction in logs (`observability.RedactSecrets`).

## Threat Matrix
1. **Compromised Merchant API Credentials**: Mitigated via IP allowlist (fail-closed live), least-privilege permissions, key rotation/revocation, and `withdrawals:request` never signing or broadcasting autonomously.
2. **Invoice Manipulation / Fake Payment Notifications**: Deposit addresses are derived sequentially from locked `wallet_accounts`; payments are verified solely against Bitcoin Core RPC/ZMQ; webhooks use timestamped HMAC-SHA256.
3. **Duplicate Blockchain Events / Reorgs**: Unique DB keys `(network, txid, vout)`, idempotent `ledger_entries`, and `RollbackToAncestorAtomic` with `reorg_reversal`.
4. **Replayed API Requests**: `Idempotency-Key` table with SHA-256 request body hash check (`409` on mismatch).
5. **Malicious Browser Scripts / Compromised Devices / Clipboard Hijackers**: Strict CSP, zero plaintext mnemonic persistence, in-app security warnings, local PSBT recipient + change verification before signing.
6. **Database Compromise**: Zero mnemonics, seeds, or raw private keys exist in PostgreSQL; API secrets are SHA-256 hashed; webhook secrets are AES-256-GCM encrypted.
