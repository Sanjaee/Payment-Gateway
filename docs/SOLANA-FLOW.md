# Solana Non-Custodial Wallet & Payment Flow

## Non-Custodial Custody Boundary
- Seed phrases (BIP39) and Ed25519 private keys **never leave the browser**.
- Encrypted at rest in IndexedDB via the existing `PBKDF2-SHA256 (600k iterations) + AES-256-GCM` local vault (`apps/web/src/lib/bitcoin/vault.ts`), reused by `apps/web/src/lib/solana/vault.ts`.
- Derivation uses standard **SLIP-0010 Ed25519** (`@noble/hashes/hmac`, `@noble/hashes/sha512`, `@noble/curves/ed25519.js`) with explicit selectable paths:
  - Phantom / Solflare: `m/44'/501'/0'/0'`
  - Solana CLI / Legacy: `m/44'/501'/0'`
  - Account #1: `m/44'/501'/1'/0'`
- The Go backend stores only **watch-only public addresses** (`solana_wallets` table).

## Local Transaction Signing
Before signing a native SOL transfer (`apps/web/src/lib/solana/signer.ts`), the client verifies:
1. Cluster/network matches user intent (`mainnet-beta` vs `devnet`).
2. Destination Base58 public key matches user input.
3. Exact `BigInt` lamports match user input.
4. Derived public key matches sender address.
5. Intermediate secret key buffers are zeroed immediately after signing (`zeroBytes`).

## On-Chain Payment Verification (SOL & USDC)
1. `SolanaWSMonitor` & `POST /api/v1/webhooks/solana` (HMAC/secret-checked) act strictly as **wake-up hints**.
2. `SolanaReconciler` fetches verified transaction data via `SolanaManager.GetParsedTransaction`.
3. For **SOL**: confirms `meta.err == nil`, positive recipient balance delta, and cross-checks `SystemProgram.transfer` instructions.
4. For **USDC SPL**: confirms `meta.err == nil`, trusted mint (`EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v` on Mainnet-beta, `4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU` on Devnet), official SPL Token program, exact `decimals = 6`, and positive `postTokenBalances - preTokenBalances` delta.
5. Credits are recorded atomically and idempotently via `RecordChainPaymentAtomic` inside a PostgreSQL transaction using `chain_transaction_events` uniqueness keys.
