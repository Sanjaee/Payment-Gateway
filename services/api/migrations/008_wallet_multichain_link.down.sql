DROP INDEX IF EXISTS idx_solana_wallets_fp_link;
DROP INDEX IF EXISTS idx_solana_wallets_wallet_link;
ALTER TABLE solana_wallets DROP COLUMN IF EXISTS master_fingerprint;
ALTER TABLE solana_wallets DROP COLUMN IF EXISTS wallet_id;
