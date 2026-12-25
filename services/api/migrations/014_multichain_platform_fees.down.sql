DROP TABLE IF EXISTS evm_platform_fee_records;

ALTER TABLE solana_platform_fee_records
    DROP COLUMN IF EXISTS token_mint,
    DROP COLUMN IF EXISTS asset;
