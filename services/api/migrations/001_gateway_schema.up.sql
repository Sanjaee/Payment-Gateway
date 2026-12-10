CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- 1. Users & Google OAuth Identity
CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    full_name TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS oauth_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider TEXT NOT NULL CHECK (provider IN ('google')),
    provider_subject TEXT NOT NULL,
    email TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (provider, provider_subject),
    UNIQUE (user_id, provider)
);

CREATE TABLE IF NOT EXISTS sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    csrf_token TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',
    ip_address TEXT NOT NULL DEFAULT '',
    device_label TEXT NOT NULL DEFAULT 'Web Browser',
    expires_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sessions_user_active ON sessions(user_id, revoked_at, expires_at);

-- 2. Merchants & White-Label Branding
CREATE TABLE IF NOT EXISTS merchants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    name TEXT NOT NULL,
    default_currency TEXT NOT NULL DEFAULT 'USD' CHECK (default_currency IN ('BTC', 'IDR', 'USD', 'EUR')),
    required_confirmations INTEGER NOT NULL DEFAULT 1 CHECK (required_confirmations BETWEEN 1 AND 12),
    quote_validity_minutes INTEGER NOT NULL DEFAULT 15 CHECK (quote_validity_minutes BETWEEN 5 AND 120),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, network)
);

CREATE TABLE IF NOT EXISTS merchant_branding (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL UNIQUE REFERENCES merchants(id) ON DELETE CASCADE,
    display_name TEXT NOT NULL,
    logo_url TEXT NOT NULL DEFAULT '',
    primary_color TEXT NOT NULL DEFAULT '#0F172A',
    accent_color TEXT NOT NULL DEFAULT '#F7931A',
    support_email TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3. Non-Custodial Wallets, Accounts (BIP84 + BIP86), & Derived Addresses
CREATE TABLE IF NOT EXISTS wallets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    label TEXT NOT NULL DEFAULT 'Primary Merchant Wallet',
    master_fingerprint TEXT NOT NULL,
    mnemonic_word_count INTEGER NOT NULL DEFAULT 12 CHECK (mnemonic_word_count IN (12, 24)),
    has_bip39_passphrase BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, network)
);

CREATE TABLE IF NOT EXISTS wallet_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    wallet_id UUID NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    purpose TEXT NOT NULL CHECK (purpose IN ('bip84', 'bip86')),
    account_index INTEGER NOT NULL DEFAULT 0 CHECK (account_index >= 0),
    derivation_path TEXT NOT NULL,
    account_xpub TEXT NOT NULL,
    external_descriptor TEXT NOT NULL,
    internal_descriptor TEXT NOT NULL,
    next_external_index INTEGER NOT NULL DEFAULT 0 CHECK (next_external_index >= 0),
    next_internal_index INTEGER NOT NULL DEFAULT 0 CHECK (next_internal_index >= 0),
    gap_limit INTEGER NOT NULL DEFAULT 20 CHECK (gap_limit >= 20),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (wallet_id, purpose, account_index),
    UNIQUE (network, account_xpub, purpose)
);

CREATE TABLE IF NOT EXISTS wallet_addresses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    wallet_id UUID NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    wallet_account_id UUID NOT NULL REFERENCES wallet_accounts(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    purpose TEXT NOT NULL CHECK (purpose IN ('bip84', 'bip86')),
    chain TEXT NOT NULL CHECK (chain IN ('external', 'internal')),
    derivation_index INTEGER NOT NULL CHECK (derivation_index >= 0),
    derivation_path TEXT NOT NULL,
    address TEXT NOT NULL,
    script_pubkey BYTEA NOT NULL,
    pubkey_hex TEXT NOT NULL,
    address_role TEXT NOT NULL DEFAULT 'general' CHECK (address_role IN ('general', 'invoice', 'change')),
    is_used BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, address),
    UNIQUE (wallet_account_id, chain, derivation_index)
);

CREATE INDEX IF NOT EXISTS idx_wallet_addresses_wallet ON wallet_addresses(wallet_id, network, purpose, chain);
CREATE INDEX IF NOT EXISTS idx_wallet_addresses_script ON wallet_addresses(network, script_pubkey);

-- 4. Exchange Rate Snapshots & Invoices
CREATE TABLE IF NOT EXISTS exchange_rate_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    base_currency TEXT NOT NULL DEFAULT 'BTC',
    quote_currency TEXT NOT NULL,
    rate_numeric NUMERIC(24, 8) NOT NULL CHECK (rate_numeric > 0),
    source TEXT NOT NULL,
    fetched_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS invoices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    public_id TEXT NOT NULL UNIQUE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    wallet_account_id UUID NOT NULL REFERENCES wallet_accounts(id) ON DELETE RESTRICT,
    wallet_address_id UUID NOT NULL UNIQUE REFERENCES wallet_addresses(id) ON DELETE RESTRICT,
    exchange_rate_snapshot_id UUID REFERENCES exchange_rate_snapshots(id) ON DELETE SET NULL,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    external_id TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    requested_currency TEXT NOT NULL,
    requested_amount_numeric NUMERIC(24, 8) NOT NULL CHECK (requested_amount_numeric > 0),
    required_sats BIGINT NOT NULL CHECK (required_sats > 0),
    received_sats BIGINT NOT NULL DEFAULT 0 CHECK (received_sats >= 0),
    confirmed_sats BIGINT NOT NULL DEFAULT 0 CHECK (confirmed_sats >= 0),
    required_confirmations INTEGER NOT NULL DEFAULT 1 CHECK (required_confirmations BETWEEN 1 AND 12),
    deposit_address TEXT NOT NULL,
    script_type TEXT NOT NULL DEFAULT 'bip84' CHECK (script_type IN ('bip84', 'bip86')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending', 'detected', 'confirming', 'confirmed',
        'underpaid', 'overpaid', 'expired', 'late_payment', 'failed'
    )),
    success_url TEXT NOT NULL DEFAULT '',
    cancel_url TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at TIMESTAMPTZ NOT NULL,
    paid_at TIMESTAMPTZ,
    confirmed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_invoices_merchant_status ON invoices(merchant_id, network, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_invoices_address ON invoices(network, deposit_address);
CREATE INDEX IF NOT EXISTS idx_invoices_expiry ON invoices(status, expires_at);

-- 5. Blockchain Indexing, UTXOs, Invoice Payments, Withdrawals & Ledger
CREATE TABLE IF NOT EXISTS blocks (
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    block_hash TEXT NOT NULL,
    height INTEGER NOT NULL CHECK (height >= 0),
    prev_block_hash TEXT NOT NULL DEFAULT '',
    block_time TIMESTAMPTZ NOT NULL,
    is_canonical BOOLEAN NOT NULL DEFAULT TRUE,
    indexed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (network, block_hash)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_blocks_canonical_height ON blocks(network, height) WHERE is_canonical = TRUE;

CREATE TABLE IF NOT EXISTS sync_checkpoints (
    network TEXT PRIMARY KEY CHECK (network IN ('regtest', 'signet', 'mainnet')),
    last_height INTEGER NOT NULL DEFAULT -1,
    last_block_hash TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO sync_checkpoints (network, last_height, last_block_hash)
VALUES ('regtest', -1, ''), ('signet', -1, ''), ('mainnet', -1, '')
ON CONFLICT (network) DO NOTHING;

CREATE TABLE IF NOT EXISTS blockchain_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    txid TEXT NOT NULL,
    block_hash TEXT,
    block_height INTEGER,
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    vsize INTEGER NOT NULL DEFAULT 0,
    fee_sats BIGINT NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'mempool' CHECK (status IN ('mempool', 'confirming', 'confirmed', 'reorged', 'conflicted')),
    raw_hex TEXT NOT NULL DEFAULT '',
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    confirmed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, txid)
);

CREATE INDEX IF NOT EXISTS idx_blockchain_tx_height ON blockchain_transactions(network, block_height, status);

CREATE TABLE IF NOT EXISTS transaction_inputs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    txid TEXT NOT NULL,
    vin INTEGER NOT NULL CHECK (vin >= 0),
    prev_txid TEXT NOT NULL,
    prev_vout INTEGER NOT NULL CHECK (prev_vout >= 0),
    address TEXT NOT NULL DEFAULT '',
    value_sats BIGINT NOT NULL DEFAULT 0,
    UNIQUE (network, txid, vin)
);

CREATE INDEX IF NOT EXISTS idx_tx_inputs_prev ON transaction_inputs(network, prev_txid, prev_vout);

CREATE TABLE IF NOT EXISTS transaction_outputs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    txid TEXT NOT NULL,
    vout INTEGER NOT NULL CHECK (vout >= 0),
    value_sats BIGINT NOT NULL CHECK (value_sats >= 0),
    script_pubkey BYTEA NOT NULL,
    address TEXT NOT NULL DEFAULT '',
    wallet_id UUID REFERENCES wallets(id) ON DELETE SET NULL,
    wallet_address_id UUID REFERENCES wallet_addresses(id) ON DELETE SET NULL,
    invoice_id UUID REFERENCES invoices(id) ON DELETE SET NULL,
    UNIQUE (network, txid, vout)
);

CREATE INDEX IF NOT EXISTS idx_tx_outputs_wallet ON transaction_outputs(wallet_id, network);
CREATE INDEX IF NOT EXISTS idx_tx_outputs_invoice ON transaction_outputs(invoice_id);

CREATE TABLE IF NOT EXISTS utxos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    wallet_id UUID NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    wallet_account_id UUID NOT NULL REFERENCES wallet_accounts(id) ON DELETE CASCADE,
    wallet_address_id UUID NOT NULL REFERENCES wallet_addresses(id) ON DELETE CASCADE,
    txid TEXT NOT NULL,
    vout INTEGER NOT NULL CHECK (vout >= 0),
    amount_sats BIGINT NOT NULL CHECK (amount_sats > 0),
    script_pubkey BYTEA NOT NULL,
    address TEXT NOT NULL,
    purpose TEXT NOT NULL CHECK (purpose IN ('bip84', 'bip86')),
    chain TEXT NOT NULL CHECK (chain IN ('external', 'internal')),
    derivation_index INTEGER NOT NULL CHECK (derivation_index >= 0),
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    block_height INTEGER,
    is_spent BOOLEAN NOT NULL DEFAULT FALSE,
    spent_by_txid TEXT,
    spent_at_height INTEGER,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, txid, vout)
);

CREATE INDEX IF NOT EXISTS idx_utxos_spendable ON utxos(wallet_id, network, is_spent, confirmations);

CREATE TABLE IF NOT EXISTS invoice_payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    invoice_id UUID NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
    txid TEXT NOT NULL,
    vout INTEGER NOT NULL CHECK (vout >= 0),
    amount_sats BIGINT NOT NULL CHECK (amount_sats > 0),
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    block_height INTEGER,
    status TEXT NOT NULL DEFAULT 'detected' CHECK (status IN ('detected', 'confirming', 'confirmed', 'reorged', 'conflicted')),
    detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    confirmed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, invoice_id, txid, vout)
);

CREATE TABLE IF NOT EXISTS withdrawals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    public_id TEXT NOT NULL UNIQUE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    destination_address TEXT NOT NULL,
    amount_sats BIGINT NOT NULL CHECK (amount_sats > 0),
    fee_sats BIGINT NOT NULL DEFAULT 0 CHECK (fee_sats >= 0),
    fee_rate_sat_vb INTEGER NOT NULL DEFAULT 1 CHECK (fee_rate_sat_vb >= 1),
    change_address TEXT NOT NULL DEFAULT '',
    change_index INTEGER,
    change_sats BIGINT NOT NULL DEFAULT 0 CHECK (change_sats >= 0),
    unsigned_psbt_base64 TEXT NOT NULL DEFAULT '',
    selected_utxos JSONB NOT NULL DEFAULT '[]'::jsonb,
    signed_tx_hex TEXT NOT NULL DEFAULT '',
    txid TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending_signature' CHECK (status IN (
        'pending_signature', 'broadcast', 'confirming', 'confirmed', 'failed', 'cancelled'
    )),
    confirmations INTEGER NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    requested_via_api_key_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    broadcast_at TIMESTAMPTZ,
    confirmed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_withdrawals_merchant ON withdrawals(merchant_id, network, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_withdrawals_txid ON withdrawals(network, txid) WHERE txid <> '';

CREATE TABLE IF NOT EXISTS ledger_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID NOT NULL REFERENCES wallets(id) ON DELETE CASCADE,
    entry_type TEXT NOT NULL CHECK (entry_type IN (
        'invoice_payment_confirmed', 'direct_deposit_confirmed', 'withdrawal_confirmed', 'fee_expense', 'reorg_reversal'
    )),
    reference_type TEXT NOT NULL CHECK (reference_type IN ('invoice', 'withdrawal', 'blockchain_tx')),
    reference_id TEXT NOT NULL,
    txid TEXT NOT NULL DEFAULT '',
    amount_sats BIGINT NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ledger_merchant ON ledger_entries(merchant_id, network, created_at DESC);

-- 6. Developer API Keys, Permissions, IP Allowlist & Idempotency
CREATE TABLE IF NOT EXISTS api_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    key_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    environment TEXT NOT NULL CHECK (environment IN ('test', 'live')),
    public_key TEXT NOT NULL UNIQUE,
    secret_hash TEXT NOT NULL,
    secret_prefix TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked', 'expired')),
    last_used_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_api_keys_merchant ON api_keys(merchant_id, environment, status);

CREATE TABLE IF NOT EXISTS api_permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    api_key_id UUID NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    permission TEXT NOT NULL CHECK (permission IN (
        'invoices:create', 'invoices:read', 'transactions:read',
        'balance:read', 'webhooks:manage', 'withdrawals:request'
    )),
    UNIQUE (api_key_id, permission)
);

CREATE TABLE IF NOT EXISTS api_ip_allowlists (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    environment TEXT NOT NULL CHECK (environment IN ('test', 'live')),
    cidr CIDR NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ip_allowlist_merchant ON api_ip_allowlists(merchant_id, environment, is_enabled);

CREATE TABLE IF NOT EXISTS idempotency_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    idempotency_key TEXT NOT NULL,
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_status INTEGER NOT NULL,
    response_body JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    UNIQUE (merchant_id, idempotency_key, method, path)
);

-- 7. Webhooks, Deliveries, Audit Logs & Notification Preferences
CREATE TABLE IF NOT EXISTS webhook_endpoints (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    secret_enc TEXT NOT NULL,
    events TEXT[] NOT NULL DEFAULT ARRAY[
        'invoice.created', 'payment.detected', 'payment.confirming', 'payment.confirmed',
        'payment.underpaid', 'payment.overpaid', 'invoice.expired', 'payment.late',
        'withdrawal.broadcast', 'withdrawal.confirmed'
    ]::TEXT[],
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS webhook_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    public_id TEXT NOT NULL UNIQUE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    network TEXT NOT NULL CHECK (network IN ('regtest', 'signet', 'mainnet')),
    event_type TEXT NOT NULL,
    resource_id TEXT NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_webhook_events_merchant ON webhook_events(merchant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    webhook_event_id UUID NOT NULL REFERENCES webhook_events(id) ON DELETE CASCADE,
    webhook_endpoint_id UUID NOT NULL REFERENCES webhook_endpoints(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'retrying', 'delivered', 'failed')),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 6,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_attempt_at TIMESTAMPTZ,
    response_status INTEGER,
    response_body TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_queue ON webhook_deliveries(status, next_attempt_at);

CREATE TABLE IF NOT EXISTS audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    merchant_id UUID REFERENCES merchants(id) ON DELETE SET NULL,
    network TEXT NOT NULL DEFAULT 'regtest',
    actor_type TEXT NOT NULL CHECK (actor_type IN ('user', 'api_key', 'system', 'anonymous')),
    actor_id TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL DEFAULT '',
    resource_id TEXT NOT NULL DEFAULT '',
    ip_address TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_merchant ON audit_logs(merchant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_user ON audit_logs(user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS notification_preferences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    email_payment_confirmed BOOLEAN NOT NULL DEFAULT TRUE,
    email_underpaid_alert BOOLEAN NOT NULL DEFAULT TRUE,
    email_withdrawal_alert BOOLEAN NOT NULL DEFAULT TRUE,
    realtime_sound BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
