-- Migration 013: HyperEVM (HYPE) Multi-Chain Support & Non-Custodial EVM Wallets
-- Uses NUMERIC(78,0) for full 18-decimal wei accounting (zero BIGINT overflow, zero floats).

ALTER TABLE chains DROP CONSTRAINT IF EXISTS chains_code_check;
ALTER TABLE chains ADD CONSTRAINT chains_code_check
    CHECK (code IN ('bitcoin', 'solana', 'hyperevm'));

INSERT INTO chains (code, display_name, native_asset) VALUES
    ('hyperevm', 'HyperEVM', 'HYPE')
ON CONFLICT (code) DO NOTHING;

ALTER TABLE webhook_events DROP CONSTRAINT IF EXISTS webhook_events_network_check;
ALTER TABLE webhook_events ADD CONSTRAINT webhook_events_network_check
    CHECK (network IN ('regtest', 'signet', 'mainnet', 'mainnet-beta', 'devnet', 'testnet'));

ALTER TABLE chain_networks DROP CONSTRAINT IF EXISTS chain_networks_network_code_check;
ALTER TABLE chain_networks ADD CONSTRAINT chain_networks_network_code_check
    CHECK (network_code IN ('mainnet', 'mainnet-beta', 'signet', 'regtest', 'devnet', 'testnet'));

INSERT INTO chain_networks (chain_code, network_code, is_testnet, default_confirmations) VALUES
    ('hyperevm', 'mainnet', FALSE, 1),
    ('hyperevm', 'testnet', TRUE, 1)
ON CONFLICT (chain_code, network_code) DO NOTHING;

INSERT INTO chain_checkpoints (chain_code, network_code) VALUES
    ('hyperevm', 'mainnet'),
    ('hyperevm', 'testnet')
ON CONFLICT (chain_code, network_code) DO NOTHING;

CREATE TABLE IF NOT EXISTS evm_wallets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID REFERENCES wallets(id) ON DELETE SET NULL,
    master_fingerprint TEXT NOT NULL DEFAULT '',
    chain_code TEXT NOT NULL DEFAULT 'hyperevm' REFERENCES chains(code) ON DELETE CASCADE,
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet', 'testnet')),
    label TEXT NOT NULL DEFAULT 'HyperEVM Wallet',
    public_address TEXT NOT NULL,
    derivation_path TEXT NOT NULL DEFAULT 'm/44''/60''/0''/0/0',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    balance_wei NUMERIC(78,0) NOT NULL DEFAULT 0 CHECK (balance_wei >= 0),
    last_checked_block BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chain_code, network_code, public_address)
);

CREATE INDEX IF NOT EXISTS idx_evm_wallets_user ON evm_wallets(user_id, chain_code, network_code, is_active);
CREATE INDEX IF NOT EXISTS idx_evm_wallets_merchant ON evm_wallets(merchant_id, chain_code, network_code);

CREATE TABLE IF NOT EXISTS evm_wallet_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID NOT NULL REFERENCES evm_wallets(id) ON DELETE CASCADE,
    chain_code TEXT NOT NULL DEFAULT 'hyperevm' REFERENCES chains(code) ON DELETE CASCADE,
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet', 'testnet')),
    tx_id TEXT NOT NULL,
    asset TEXT NOT NULL DEFAULT 'HYPE',
    decimals INTEGER NOT NULL DEFAULT 18 CHECK (decimals BETWEEN 0 AND 18),
    direction TEXT NOT NULL CHECK (direction IN ('incoming', 'outgoing')),
    amount_wei NUMERIC(78,0) NOT NULL CHECK (amount_wei >= 0),
    amount_display TEXT NOT NULL,
    address TEXT NOT NULL,
    counterparty_address TEXT NOT NULL DEFAULT '',
    invoice_public_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'confirmed',
    block_number BIGINT NOT NULL DEFAULT 0,
    fee_wei NUMERIC(78,0) NOT NULL DEFAULT 0,
    provider_name TEXT NOT NULL DEFAULT '',
    block_time TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chain_code, network_code, wallet_id, tx_id, asset)
);

CREATE INDEX IF NOT EXISTS idx_evm_wallet_txs_merchant
    ON evm_wallet_transactions(merchant_id, chain_code, network_code, block_time DESC);
