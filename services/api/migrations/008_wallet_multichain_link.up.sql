-- Migration 008: Link Solana watch-only wallets 1-to-1 with Bitcoin master wallet records

ALTER TABLE solana_wallets
    ADD COLUMN IF NOT EXISTS wallet_id UUID REFERENCES wallets(id) ON DELETE CASCADE;

ALTER TABLE solana_wallets
    ADD COLUMN IF NOT EXISTS master_fingerprint TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_solana_wallets_wallet_link
    ON solana_wallets(wallet_id, network_code);

CREATE INDEX IF NOT EXISTS idx_solana_wallets_fp_link
    ON solana_wallets(user_id, network_code, master_fingerprint);
