-- Platform Fee (2% Non-Custodial PSBT Split) & Treasury Watch-Only Tracking
ALTER TABLE withdrawals
    ADD COLUMN IF NOT EXISTS platform_fee_sats BIGINT NOT NULL DEFAULT 0 CHECK (platform_fee_sats >= 0),
    ADD COLUMN IF NOT EXISTS platform_fee_address TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS platform_fee_index INTEGER,
    ADD COLUMN IF NOT EXISTS platform_fee_bps INTEGER NOT NULL DEFAULT 0 CHECK (platform_fee_bps >= 0);

CREATE TABLE IF NOT EXISTS platform_treasury_state (
    network TEXT PRIMARY KEY CHECK (network IN ('regtest', 'signet', 'mainnet')),
    treasury_xpub TEXT NOT NULL DEFAULT '',
    next_index INTEGER NOT NULL DEFAULT 0 CHECK (next_index >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS platform_fee_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    withdrawal_id UUID NOT NULL UNIQUE REFERENCES withdrawals(id) ON DELETE CASCADE,
    withdrawal_public_id TEXT NOT NULL,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    fee_bps INTEGER NOT NULL CHECK (fee_bps > 0),
    withdrawal_amount_sats BIGINT NOT NULL CHECK (withdrawal_amount_sats > 0),
    fee_sats BIGINT NOT NULL CHECK (fee_sats > 0),
    treasury_address TEXT NOT NULL,
    derivation_index INTEGER NOT NULL CHECK (derivation_index >= 0),
    txid TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending_signature' CHECK (status IN (
        'pending_signature', 'broadcast', 'confirming', 'confirmed', 'cancelled', 'failed'
    )),
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    broadcast_at TIMESTAMPTZ,
    confirmed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_platform_fee_records_net_status ON platform_fee_records(network, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_platform_fee_records_txid ON platform_fee_records(network, txid) WHERE txid <> '';
