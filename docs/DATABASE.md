# Database Schema — PostgreSQL 17

Defined in [001_gateway_schema.up.sql](../services/api/migrations/001_gateway_schema.up.sql).

## Core Tables
- **Identity & Auth**: `users`, `oauth_accounts`, `sessions`
- **Merchants & Branding**: `merchants`, `merchant_branding`, `notification_preferences`
- **Non-Custodial Wallets**: `wallets`, `wallet_accounts` (`bip84` + `bip86`), `wallet_addresses` (unique `(network, address)` and `(wallet_account_id, chain, derivation_index)`)
- **Gateway & Rates**: `exchange_rate_snapshots`, `invoices` (unique `public_id` & `wallet_address_id`), `invoice_payments`
- **Blockchain Indexer & Ledger**: `blocks`, `sync_checkpoints`, `blockchain_transactions`, `transaction_inputs`, `transaction_outputs`, `utxos`, `withdrawals`, `ledger_entries` (append-only immutable ledger with `idempotency_key`)
- **Developer & Security**: `api_keys`, `api_permissions`, `api_ip_allowlists` (`CIDR`), `idempotency_keys`, `webhook_endpoints`, `webhook_events`, `webhook_deliveries`, `audit_logs`

## Financial Integrity Rules
- Every Bitcoin balance/amount is stored as integer satoshis (`BIGINT`).
- `CreateInvoiceAtomic` locks `wallet_accounts FOR UPDATE` to prevent address reuse.
- `ConnectBlockAtomic` and `RollbackToAncestorAtomic` execute inside atomic SQL transactions (`BEGIN`/`COMMIT`), maintaining `utxos`, `invoice_payments`, `invoices`, `withdrawals`, `ledger_entries`, `webhook_events`, and `sync_checkpoints` consistently.
