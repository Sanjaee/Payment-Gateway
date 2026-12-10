# Wallet & Transaction Flow — BTC Gateway

1. **Google OAuth + Onboarding**:
   - User authenticates via Google OAuth (`email_verified = true`).
   - If no wallet exists on the active network, user is routed to `/onboarding`.
   - Browser generates a 12- or 24-word BIP39 phrase locally (`crypto.getRandomValues`), confirms 3 words, encrypts the phrase in IndexedDB with `PBKDF2-SHA256` (600,000 iterations) + `AES-256-GCM`, verifies Phantom-compatible Mainnet BIP84 (`m/84'/0'/0'/0/0`) and BIP86 (`m/86'/0'/0'/0/0`) addresses locally, and submits **only** public `xpub`/`tpub` + descriptors to `/api/v1/wallets/register`.
2. **Invoice & Payment Monitoring**:
   - Creating an invoice locks `wallet_accounts` and derives a unique external address.
   - Bitcoin Core ZMQ `rawtx` detects mempool transactions (`status = detected`), while `hashblock` + sequential scanner track confirmations (`confirming` -> `confirmed` / `overpaid` / `underpaid` / `late_payment`).
3. **Non-Custodial Withdrawal**:
   - Backend selects confirmed UTXOs, allocates an internal change address, and returns an unsigned BIP174/BIP371 PSBT (`pending_signature`).
   - Browser verifies destination address, amount, locally re-derived change ownership, and fee ceiling before signing BIP84/BIP86 inputs locally and broadcasting via `testmempoolaccept` + `sendrawtransaction`.
