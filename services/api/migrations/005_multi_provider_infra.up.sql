-- Migration 005: Multi-Provider Bitcoin Infrastructure, Health Scoring, Failover, Event Journal & Reconciliation

CREATE TABLE IF NOT EXISTS bitcoin_providers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('bitcoind', 'quicknode', 'nownodes', 'mempool', 'esplora', 'jsonrpc')),
    endpoint_label TEXT NOT NULL DEFAULT '',
    priority INTEGER NOT NULL DEFAULT 50,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    supports_ws BOOLEAN NOT NULL DEFAULT FALSE,
    supports_block_scan BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, name)
);

CREATE TABLE IF NOT EXISTS provider_health (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID REFERENCES bitcoin_providers(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    provider_name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('healthy', 'degraded', 'inconsistent', 'rate_limited', 'unhealthy')),
    score INTEGER NOT NULL DEFAULT 0 CHECK (score BETWEEN 0 AND 100),
    block_height BIGINT NOT NULL DEFAULT 0,
    tip_hash TEXT NOT NULL DEFAULT '',
    lag_blocks BIGINT NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    ws_connected BOOLEAN NOT NULL DEFAULT FALSE,
    hash_consistent BOOLEAN NOT NULL DEFAULT TRUE,
    circuit_state TEXT NOT NULL DEFAULT 'closed' CHECK (circuit_state IN ('closed', 'open', 'half_open')),
    error_message TEXT NOT NULL DEFAULT '',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_provider_health_lookup ON provider_health(network, provider_name, checked_at DESC);

CREATE TABLE IF NOT EXISTS provider_metrics (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID REFERENCES bitcoin_providers(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    provider_name TEXT NOT NULL,
    requests_total BIGINT NOT NULL DEFAULT 0,
    requests_failed BIGINT NOT NULL DEFAULT 0,
    rate_limit_hits BIGINT NOT NULL DEFAULT 0,
    avg_latency_ms INTEGER NOT NULL DEFAULT 0,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_provider_metrics_lookup ON provider_metrics(network, provider_name, recorded_at DESC);

CREATE TABLE IF NOT EXISTS provider_failover_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    from_provider TEXT NOT NULL DEFAULT '',
    to_provider TEXT NOT NULL,
    reason TEXT NOT NULL,
    from_score INTEGER NOT NULL DEFAULT 0,
    to_score INTEGER NOT NULL DEFAULT 0,
    verified_height BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_provider_failover_net ON provider_failover_events(network, created_at DESC);

CREATE TABLE IF NOT EXISTS blockchain_checkpoints (
    network TEXT PRIMARY KEY CHECK (network IN ('regtest', 'signet', 'mainnet')),
    verified_height BIGINT NOT NULL DEFAULT -1,
    verified_block_hash TEXT NOT NULL DEFAULT '',
    active_provider TEXT NOT NULL DEFAULT '',
    last_reconciled_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO blockchain_checkpoints (network, verified_height, verified_block_hash)
VALUES ('regtest', -1, ''), ('signet', -1, ''), ('mainnet', -1, '')
ON CONFLICT (network) DO NOTHING;

CREATE TABLE IF NOT EXISTS monitored_addresses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    address TEXT NOT NULL,
    wallet_id UUID REFERENCES wallets(id) ON DELETE CASCADE,
    invoice_id UUID REFERENCES invoices(id) ON DELETE SET NULL,
    address_role TEXT NOT NULL DEFAULT 'general' CHECK (address_role IN ('general', 'invoice', 'change')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    last_checked_at TIMESTAMPTZ,
    last_seen_txid TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, address)
);

CREATE INDEX IF NOT EXISTS idx_monitored_addr_active ON monitored_addresses(network, is_active, last_checked_at NULLS FIRST);

CREATE TABLE IF NOT EXISTS bitcoin_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    txid TEXT NOT NULL,
    provider_name TEXT NOT NULL DEFAULT '',
    block_height BIGINT,
    block_hash TEXT NOT NULL DEFAULT '',
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    status TEXT NOT NULL DEFAULT 'mempool' CHECK (status IN ('mempool', 'confirming', 'confirmed', 'reorged', 'conflicted')),
    fee_sats BIGINT NOT NULL DEFAULT 0,
    vsize INTEGER NOT NULL DEFAULT 0,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, txid)
);

CREATE INDEX IF NOT EXISTS idx_bitcoin_tx_status ON bitcoin_transactions(network, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS transaction_confirmations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    txid TEXT NOT NULL,
    block_height BIGINT NOT NULL,
    block_hash TEXT NOT NULL,
    confirmations INTEGER NOT NULL CHECK (confirmations >= 0),
    verified_by_provider TEXT NOT NULL DEFAULT '',
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, txid, block_hash, confirmations)
);

CREATE INDEX IF NOT EXISTS idx_tx_confirmations_lookup ON transaction_confirmations(network, txid, observed_at DESC);

CREATE TABLE IF NOT EXISTS transaction_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    txid TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN (
        'detected', 'confirming', 'confirmed', 'replaced', 'conflicted', 'reorged', 'reconciled'
    )),
    provider_name TEXT NOT NULL DEFAULT '',
    block_height BIGINT,
    block_hash TEXT NOT NULL DEFAULT '',
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    idempotency_key TEXT NOT NULL UNIQUE,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_tx_events_pending ON transaction_events(network, processed_at NULLS FIRST, created_at ASC);

CREATE TABLE IF NOT EXISTS reconciliation_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    trigger_reason TEXT NOT NULL DEFAULT 'scheduled',
    provider_name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'completed', 'failed')),
    addresses_checked INTEGER NOT NULL DEFAULT 0,
    txs_discovered INTEGER NOT NULL DEFAULT 0,
    confirmations_updated INTEGER NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_reconciliation_jobs_net ON reconciliation_jobs(network, started_at DESC);

CREATE TABLE IF NOT EXISTS payment_webhook_deliveries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    invoice_public_id TEXT NOT NULL DEFAULT '',
    event_type TEXT NOT NULL,
    webhook_delivery_id UUID REFERENCES webhook_deliveries(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'retrying', 'delivered', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_pay_wh_deliv_net ON payment_webhook_deliveries(network, status, created_at DESC);
