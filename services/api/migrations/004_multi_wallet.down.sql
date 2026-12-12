DROP INDEX IF EXISTS idx_wallets_user_net_list;
DROP INDEX IF EXISTS idx_wallets_one_active_per_user_net;

ALTER TABLE sessions
    DROP COLUMN IF EXISTS auth_method;

ALTER TABLE wallets
    DROP COLUMN IF EXISTS archived_at,
    DROP COLUMN IF EXISTS is_active;
