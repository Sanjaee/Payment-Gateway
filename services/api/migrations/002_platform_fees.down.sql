DROP TABLE IF EXISTS platform_fee_records;
DROP TABLE IF EXISTS platform_treasury_state;

ALTER TABLE withdrawals
    DROP COLUMN IF EXISTS platform_fee_bps,
    DROP COLUMN IF EXISTS platform_fee_index,
    DROP COLUMN IF EXISTS platform_fee_address,
    DROP COLUMN IF EXISTS platform_fee_sats;
