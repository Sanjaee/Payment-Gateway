-- Migration 006: Multi-Chain Infrastructure (Bitcoin + Solana) & Unified Payment Schema

CREATE TABLE IF NOT EXISTS chains (
    code TEXT PRIMARY KEY CHECK (code IN ('bitcoin', 'solana')),
    display_name TEXT NOT NULL,
    native_asset TEXT NOT NULL,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO chains (code, display_name, native_asset) VALUES
    ('bitcoin', 'Bitcoin', 'BTC'),
    ('solana', 'Solana', 'SOL')
ON CONFLICT (code) DO NOTHING;

-- Allow Solana network identifiers in shared webhook_events table cleanly.
ALTER TABLE webhook_events DROP CONSTRAINT IF EXISTS webhook_events_network_check;
ALTER TABLE webhook_events ADD CONSTRAINT webhook_events_network_check
    CHECK (network IN ('regtest', 'signet', 'mainnet', 'mainnet-beta', 'devnet'));

CREATE TABLE IF NOT EXISTS chain_networks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_code TEXT NOT NULL REFERENCES chains(code) ON DELETE CASCADE,
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet', 'mainnet-beta', 'signet', 'regtest', 'devnet')),
    is_testnet BOOLEAN NOT NULL DEFAULT FALSE,
    default_confirmations INTEGER NOT NULL DEFAULT 1,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chain_code, network_code)
);

INSERT INTO chain_networks (chain_code, network_code, is_testnet, default_confirmations) VALUES
    ('bitcoin', 'mainnet', FALSE, 1),
    ('bitcoin', 'signet', TRUE, 1),
    ('bitcoin', 'regtest', TRUE, 1),
    ('solana', 'mainnet-beta', FALSE, 1),
    ('solana', 'devnet', TRUE, 1)
ON CONFLICT (chain_code, network_code) DO NOTHING;

CREATE TABLE IF NOT EXISTS chain_providers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_code TEXT NOT NULL REFERENCES chains(code) ON DELETE CASCADE,
    network_code TEXT NOT NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    endpoint_label TEXT NOT NULL DEFAULT '',
    priority INTEGER NOT NULL DEFAULT 50,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    supports_ws BOOLEAN NOT NULL DEFAULT FALSE,
    last_status TEXT NOT NULL DEFAULT 'unhealthy',
    last_score INTEGER NOT NULL DEFAULT 0 CHECK (last_score BETWEEN 0 AND 100),
    last_height BIGINT NOT NULL DEFAULT 0,
    last_latency_ms INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chain_code, network_code, name)
);

CREATE TABLE IF NOT EXISTS chain_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    tx_id TEXT NOT NULL,
    asset TEXT NOT NULL,
    slot_or_height BIGINT NOT NULL DEFAULT 0,
    block_hash TEXT NOT NULL DEFAULT '',
    commitment_or_status TEXT NOT NULL DEFAULT 'detected' CHECK (commitment_or_status IN (
        'detected', 'processed', 'confirming', 'confirmed', 'finalized', 'failed', 'replaced', 'reorged'
    )),
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    fee_base_units BIGINT NOT NULL DEFAULT 0,
    provider_name TEXT NOT NULL DEFAULT '',
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chain_code, network_code, tx_id)
);

CREATE INDEX IF NOT EXISTS idx_chain_tx_status ON chain_transactions(chain_code, network_code, commitment_or_status, updated_at DESC);

CREATE TABLE IF NOT EXISTS chain_transaction_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    tx_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    provider_name TEXT NOT NULL DEFAULT '',
    slot_or_height BIGINT,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    idempotency_key TEXT NOT NULL UNIQUE,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_chain_tx_events_lookup ON chain_transaction_events(chain_code, network_code, created_at DESC);

CREATE TABLE IF NOT EXISTS chain_checkpoints (
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    last_slot_or_height BIGINT NOT NULL DEFAULT 0,
    last_cursor TEXT NOT NULL DEFAULT '',
    active_provider TEXT NOT NULL DEFAULT '',
    reconciliation_gap BOOLEAN NOT NULL DEFAULT FALSE,
    last_reconciled_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (chain_code, network_code)
);

INSERT INTO chain_checkpoints (chain_code, network_code) VALUES
    ('bitcoin', 'mainnet'),
    ('bitcoin', 'signet'),
    ('bitcoin', 'regtest'),
    ('solana', 'mainnet-beta'),
    ('solana', 'devnet')
ON CONFLICT (chain_code, network_code) DO NOTHING;

CREATE TABLE IF NOT EXISTS payment_invoices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    public_id TEXT NOT NULL UNIQUE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    external_id TEXT NOT NULL DEFAULT '',
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    asset TEXT NOT NULL,
    token_mint TEXT NOT NULL DEFAULT '',
    decimals INTEGER NOT NULL DEFAULT 8 CHECK (decimals BETWEEN 0 AND 18),
    expected_amount_units BIGINT NOT NULL CHECK (expected_amount_units > 0),
    received_amount_units BIGINT NOT NULL DEFAULT 0 CHECK (received_amount_units >= 0),
    expected_amount_display TEXT NOT NULL,
    receiving_address TEXT NOT NULL,
    tx_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'waiting_for_payment' CHECK (status IN (
        'created', 'waiting_for_payment', 'payment_detected', 'pending_confirmation',
        'confirmed', 'settled', 'underpaid', 'overpaid', 'expired', 'failed',
        'replaced', 'reorged', 'cancelled'
    )),
    settlement_policy TEXT NOT NULL DEFAULT 'confirmed',
    description TEXT NOT NULL DEFAULT '',
    success_url TEXT NOT NULL DEFAULT '',
    cancel_url TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    settled_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_invoices_merchant ON payment_invoices(merchant_id, chain_code, network_code, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_invoices_addr ON payment_invoices(chain_code, network_code, receiving_address);
CREATE INDEX IF NOT EXISTS idx_payment_invoices_active ON payment_invoices(chain_code, network_code, status) WHERE status IN ('waiting_for_payment', 'payment_detected', 'pending_confirmation', 'underpaid');

CREATE TABLE IF NOT EXISTS payment_confirmations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id UUID NOT NULL REFERENCES payment_invoices(id) ON DELETE CASCADE,
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    tx_id TEXT NOT NULL,
    slot_or_height BIGINT NOT NULL DEFAULT 0,
    amount_units BIGINT NOT NULL CHECK (amount_units >= 0),
    commitment_status TEXT NOT NULL,
    verified_by_provider TEXT NOT NULL DEFAULT '',
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (invoice_id, tx_id, commitment_status)
);
