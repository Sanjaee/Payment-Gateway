-- Migration 007: Solana Non-Custodial Watch-Only Wallets, Trusted Token Registry & SPL Balances

CREATE TABLE IF NOT EXISTS token_registry (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chain_code TEXT NOT NULL REFERENCES chains(code) ON DELETE CASCADE,
    network_code TEXT NOT NULL,
    symbol TEXT NOT NULL,
    name TEXT NOT NULL,
    mint_address TEXT NOT NULL,
    program_id TEXT NOT NULL DEFAULT 'TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA',
    decimals INTEGER NOT NULL CHECK (decimals BETWEEN 0 AND 18),
    is_trusted BOOLEAN NOT NULL DEFAULT TRUE,
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (chain_code, network_code, symbol),
    UNIQUE (chain_code, network_code, mint_address)
);

-- Seed authoritative Circle USDC SPL token mints (NEVER trust user-supplied mint addresses).
INSERT INTO token_registry (chain_code, network_code, symbol, name, mint_address, decimals, is_trusted, is_enabled) VALUES
    ('solana', 'mainnet-beta', 'USDC', 'USD Coin', 'EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v', 6, TRUE, TRUE),
    ('solana', 'devnet', 'USDC', 'USD Coin (Devnet)', '4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU', 6, TRUE, TRUE)
ON CONFLICT (chain_code, network_code, symbol) DO NOTHING;

CREATE TABLE IF NOT EXISTS solana_wallets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    network_code TEXT NOT NULL CHECK (network_code IN ('mainnet-beta', 'devnet')),
    label TEXT NOT NULL DEFAULT 'Solana Wallet',
    public_address TEXT NOT NULL,
    derivation_path TEXT NOT NULL DEFAULT 'm/44''/501''/0''/0''',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    last_checked_slot BIGINT NOT NULL DEFAULT 0,
    last_signature TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network_code, public_address)
);

CREATE INDEX IF NOT EXISTS idx_solana_wallets_user ON solana_wallets(user_id, network_code, is_active);
CREATE INDEX IF NOT EXISTS idx_solana_wallets_merchant ON solana_wallets(merchant_id, network_code);

CREATE TABLE IF NOT EXISTS token_balances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id UUID NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    wallet_id UUID REFERENCES solana_wallets(id) ON DELETE CASCADE,
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    asset TEXT NOT NULL,
    mint_address TEXT NOT NULL DEFAULT '',
    decimals INTEGER NOT NULL DEFAULT 9 CHECK (decimals BETWEEN 0 AND 18),
    confirmed_units BIGINT NOT NULL DEFAULT 0 CHECK (confirmed_units >= 0),
    finalized_units BIGINT NOT NULL DEFAULT 0 CHECK (finalized_units >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (wallet_id, chain_code, network_code, asset)
);

CREATE INDEX IF NOT EXISTS idx_token_balances_merchant ON token_balances(merchant_id, chain_code, network_code);
