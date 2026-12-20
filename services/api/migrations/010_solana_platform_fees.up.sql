-- Migration 010: Solana Non-Custodial Platform Fee Ledger (Separated from BTC Treasury)

CREATE TABLE IF NOT EXISTS solana_platform_fee_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet-beta', 'devnet')),
    withdrawal_public_id TEXT NOT NULL UNIQUE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    fee_bps INTEGER NOT NULL CHECK (fee_bps > 0),
    withdrawal_amount_lamports BIGINT NOT NULL CHECK (withdrawal_amount_lamports > 0),
    fee_lamports BIGINT NOT NULL CHECK (fee_lamports > 0),
    treasury_address TEXT NOT NULL,
    tx_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'broadcast' CHECK (status IN ('broadcast', 'confirmed', 'finalized', 'failed')),
    slot BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    broadcast_at TIMESTAMPTZ,
    confirmed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sol_platform_fee_records_net_status
    ON solana_platform_fee_records(network_code, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sol_platform_fee_records_txid
    ON solana_platform_fee_records(network_code, tx_id) WHERE tx_id <> '';
