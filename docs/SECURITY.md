# Security & Threat Model — BTC Gateway

Standards baseline: **OWASP ASVS 5.0**, **OWASP Top 10**, **NIST SSDF**, and **CWE Top 25**. See [SECURITY.md](../SECURITY.md) for the permanent engineering policy.

## Implemented Controls

- **Zero Server Custody & Client-Side PSBT Verification**: Go backend rejects `xprv`/`tprv` keys during registration (`address.ValidateAccountDescriptor`) and enforces wallet `master_fingerprint` + `account_xpub` immutability once registered (`repository.ErrWalletImmutable`). Private keys and mnemonics never leave the browser. Before signing, `apps/web/src/lib/bitcoin/signer.ts` and `WithdrawModal.tsx` independently verify destination address, exact satoshi amount, platform fee ceiling (`MAX_PLATFORM_FEE_BPS = 1000`), `SIGHASH_ALL` flag, input `witnessUtxo.script` ownership against the local seed, change address local derivation ownership, vault fingerprint match, and an independent client-side fee limit.
- **Google OAuth + Session Hardening**: PKCE `S256` + HMAC-signed one-time `state` cookie, `email_verified = true` enforcement, recycled-email `provider_subject` collision rejection, `HttpOnly` + `SameSite=Lax` + `Secure` (HTTPS) session cookies, constant-time `X-CSRF-Token` validation, device session revocation, and 10-minute browser vault idle auto-lock with memory zeroing.
- **API Credentials & IP Allowlist**: CSPRNG credentials, SHA-256 secret hashing with constant-time compare, `TRUSTED_PROXY_CIDRS`-gated `X-Forwarded-For` parsing, fail-closed Live IP allowlist, `api.ip_rejected` audit logging, and Redis + in-memory fallback rate limiting (never fails open).
- **Withdrawal Anti-Replay & Risk Controls**: `BroadcastSignedWithdrawal` verifies `TxIn` UTXOs, witnesses, and outputs against `withdrawals` while locking per-withdrawal broadcast concurrency; PostgreSQL UTXO reservations exclude active `pending_signature` UTXOs (`wd.selected_utxos`); max 3 active pending withdrawals per wallet; 15-minute PSBT TTL; optional `MAX_SINGLE_WITHDRAWAL_SATS`; `MaxFeeRateSatVB = 1000`; and recycling of cancelled platform treasury indices.
- **Webhook SSRF & Verification**: AES-256-GCM encrypted secrets at rest, `X-BTCGateway-Signature: t=<ts>,v1=<hmac_sha256>` with replay timestamp check, `security.ValidateWebhookURL` + `security.SafeDialContext` blocking loopback/private/link-local/cloud metadata IPs, HTTP redirects disabled, and remote response bodies discarded.
- **Database Integrity & Least Privilege**: Strictly parameterized `pgx` SQL (`$1..$N`), PostgreSQL triggers blocking `UPDATE`/`DELETE` on `audit_logs` and `ledger_entries` (`003_security_hardening.up.sql`), `scripts/init-least-privilege-db.sql` for `btcgateway_app` vs `btcgateway_migrator`, bounds-checked BIP32 index conversions (`address.SafeBIP32Index`), and `sslmode=disable` forbidden on Mainnet.
- **Headers, Container Hardening & CI Scanners**: Strict Nginx CSP/HSTS/XFO/nosniff/Slowloris timeouts + `limit_conn`, 2MB body cap, sanitized HTTP 500 responses, secret redaction in structured JSON logs (`observability.RedactSecrets`), non-root Docker images (`appuser` UID 10001, `node` UID 1000) with `no-new-privileges:true`, `cap_drop: [ALL]`, and `read_only: true` + `tmpfs: [/tmp]` on Mainnet/Signet, and automated GitHub Actions gates (`Gitleaks`, `Semgrep`, `govulncheck`, `gosec`, `npm audit`, `Trivy`).

## OWASP ASVS 5.0 & Non-Custodial Verification Matrix

| Area | Control Verification |
|---|---|
| V2 / V3 Auth & Session | Google OAuth PKCE S256, HMAC state cookie, `provider_subject` pinning, constant-time CSRF, fail-HTTPS cookies |
| V4 Access Control | Session/merchant scoping on all SQL queries, API permission map, fail-closed Live IP CIDR allowlist |
| V5 Validation & Injection | Parameterized SQL (`pgx`), `os.OpenRoot` migrations, `ValidatePublicURL`, `ValidateHexColor`, `SanitizeCSVCell` |
| V6 Cryptography | WebCrypto PBKDF2-SHA256 (600k) + AES-256-GCM + AAD; Go `crypto/aes` GCM & `crypto/hmac`; no custom crypto |
| V7 Error Handling & Logging | Sanitized 500 JSON responses (`writeInternalError`); `slog` attribute secret redaction; validated `X-Request-ID` |
| V10 / V14 Supply Chain & Infra | `go 1.26.12`, OTel `v1.48.0`, `govulncheck` = 0, `gosec` = 0, `npm audit` = 0, non-root read-only containers |
| Bitcoin Custody Boundary | Zero private key material in Go/DB; multi-check client PSBT verification; sequential scanner + reorg rollback |

## Threat Matrix

1. **Compromised Merchant API Credentials**: Mitigated via IP allowlist (fail-closed live), least-privilege permissions, key rotation/revocation, and `withdrawals:request` never signing or broadcasting autonomously.
2. **Invoice Manipulation / Fake Payment Notifications**: Deposit addresses are derived sequentially from immutable `wallet_accounts`; payments are verified solely against Bitcoin Core RPC/ZMQ; webhooks use timestamped HMAC-SHA256.
3. **Duplicate Blockchain Events / Reorgs**: Unique DB keys `(network, txid, vout)`, immutable `ledger_entries`, and `RollbackToAncestorAtomic` with `reorg_reversal`.
4. **Replayed / Stale / Tampered Withdrawals**: `Idempotency-Key` SHA-256 request body check, 15-minute PSBT TTL, UTXO reservation locking, server `VerifySignedTxInputs` + client `witnessUtxo` & `SIGHASH_ALL` verification.
5. **Malicious Browser Scripts / Server Manipulation During Signing**: Strict CSP, zero plaintext mnemonic persistence, auto-lock vault timer, local client comparison against user-entered destination/amount, independent fee ceiling, and strict fingerprint match.
6. **Database Compromise**: Zero mnemonics, seeds, or raw private keys exist in PostgreSQL; API secrets are SHA-256 hashed; webhook secrets are AES-256-GCM encrypted; `audit_logs` and `ledger_entries` enforce DB-level immutability triggers.
