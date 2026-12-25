-- Migration 014: Multi-Chain Hybrid Platform Fee Ledgers (BTC static Taproot, SOL, SPL USDC/USDT, HyperEVM HYPE)

ALTER TABLE solana_platform_fee_records
    ADD COLUMN IF NOT EXISTS asset TEXT NOT NULL DEFAULT 'SOL',
    ADD COLUMN IF NOT EXISTS token_mint TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS evm_platform_fee_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_code TEXT NOT NULL DEFAULT 'hyperevm',
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet', 'testnet')),
    withdrawal_public_id TEXT NOT NULL UNIQUE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    asset TEXT NOT NULL DEFAULT 'HYPE',
    fee_bps INTEGER NOT NULL CHECK (fee_bps > 0),
    withdrawal_amount_wei NUMERIC(78, 0) NOT NULL CHECK (withdrawal_amount_wei > 0),
    fee_wei NUMERIC(78, 0) NOT NULL CHECK (fee_wei > 0),
    treasury_address TEXT NOT NULL,
    tx_hash TEXT NOT NULL DEFAULT '',
    fee_tx_hash TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'broadcast' CHECK (status IN ('broadcast', 'confirmed', 'failed')),
    block_number BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    broadcast_at TIMESTAMPTZ,
    confirmed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_evm_platform_fee_records_net_status
    ON evm_platform_fee_records(chain_code, network_code, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_evm_platform_fee_records_fee_tx
    ON evm_platform_fee_records(chain_code, network_code, fee_tx_hash) WHERE fee_tx_hash <> '';
