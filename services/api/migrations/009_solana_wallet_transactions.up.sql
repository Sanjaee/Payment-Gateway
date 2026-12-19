-- Migration 009: Solana Non-Custodial Wallet Transaction Ledger (Incoming & Outgoing SOL / SPL)

CREATE TABLE IF NOT EXISTS solana_wallet_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID NOT NULL REFERENCES solana_wallets(id) ON DELETE CASCADE,
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet-beta', 'devnet')),
    tx_id TEXT NOT NULL,
    asset TEXT NOT NULL,
    token_mint TEXT NOT NULL DEFAULT '',
    decimals INTEGER NOT NULL DEFAULT 9 CHECK (decimals BETWEEN 0 AND 18),
    direction TEXT NOT NULL CHECK (direction IN ('incoming', 'outgoing')),
    amount_units BIGINT NOT NULL CHECK (amount_units >= 0),
    amount_display TEXT NOT NULL,
    address TEXT NOT NULL,
    counterparty_address TEXT NOT NULL DEFAULT '',
    invoice_public_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'confirmed',
    slot BIGINT NOT NULL DEFAULT 0,
    fee_lamports BIGINT NOT NULL DEFAULT 0,
    provider_name TEXT NOT NULL DEFAULT '',
    block_time TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network_code, wallet_id, tx_id, asset)
);

CREATE INDEX IF NOT EXISTS idx_solana_wallet_txs_merchant
    ON solana_wallet_transactions(merchant_id, network_code, block_time DESC);
