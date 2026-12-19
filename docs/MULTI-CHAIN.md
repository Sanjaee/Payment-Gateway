# Multi-Chain Architecture (`btc-gateway` / Zacrypt)

Zacrypt extends its existing Go + Next.js 15 + PostgreSQL 17 architecture to support **Bitcoin (BTC)**, **Solana (SOL)**, and **USDC (SPL Token on Solana)** with **zero self-hosted blockchain nodes in production**.

## Supported Chains & Networks

| Chain | Network | Assets | Production Infrastructure | Local Dev Mode |
| --- | --- | --- | --- | --- |
| `bitcoin` | `mainnet` | `BTC` (satoshis, `BIGINT`) | Multi-provider (`QuickNode`, `NOWNodes`, `Mempool.space`, `Blockstream`) | N/A |
| `bitcoin` | `signet` | `BTC` | Local `bitcoind` or `BTC_PROVIDER_MODE=multi` | Optional `bitcoind` |
| `bitcoin` | `regtest` | `BTC` | Local `bitcoind` (mining/faucet/E2E) | Preserved |
| `solana` | `mainnet-beta` | `SOL` (lamports), `USDC` (6 decimals) | Multi-provider (`Helius`, `QuickNode`, `Triton`) | External RPC |
| `solana` | `devnet` | `SOL`, Devnet `USDC` | External RPC (`SOL_NETWORK=devnet`) | External RPC |

## Strict Chain Isolation
- Independent `provider.Manager` (Bitcoin) and `provider.SolanaManager` (Solana).
- Independent WebSocket monitors (`WSMonitor` & `SolanaWSMonitor`) with 1 shared connection per provider, bounded queues, exponential backoff reconnect, and `security.SafeDialContext` SSRF protection.
- Independent reconcilers (`blockchain.Reconciler` & `blockchain.SolanaReconciler`) writing durable checkpoints (`blockchain_checkpoints` / `chain_checkpoints`).
- A Solana outage never stops Bitcoin monitoring, and vice versa.

## Unified Merchant Invoice API (`POST /v1/invoices` & `POST /api/v1/invoices`)
- **BTC (backward compatible):** omit `chain` or pass `"chain": "bitcoin"`.
- **SOL:** `{ "chain": "solana", "network": "mainnet-beta", "asset": "SOL", "amount": "1.5", "order_id": "ORDER-002" }`
- **USDC:** `{ "chain": "solana", "network": "mainnet-beta", "asset": "USDC", "amount": "25.00", "order_id": "ORDER-003" }`

Backend enforces trusted USDC SPL mint addresses from `token_registry` / `solana.TrustedUSDCMint` and parses all amounts into exact integer base units (`math/big.Rat` in Go, `BigInt` in TypeScript).

## Health & Observability Endpoints
- `GET /health`
- `GET /health/bitcoin`
- `GET /health/solana`
- `GET /health/providers`
- `GET /metrics` (restricted to loopback in production Nginx)
