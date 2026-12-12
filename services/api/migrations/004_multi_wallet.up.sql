-- Migration 004: Multi-Wallet Support for Google-Authenticated Accounts & Session Auth Method

ALTER TABLE wallets
    DROP CONSTRAINT IF EXISTS wallets_user_id_network_key;

ALTER TABLE wallets
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;

WITH ranked AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY user_id, network
               ORDER BY is_active DESC, created_at ASC, id ASC
           ) AS rn
    FROM wallets
    WHERE archived_at IS NULL
)
UPDATE wallets w
SET is_active = (ranked.rn = 1)
FROM ranked
WHERE w.id = ranked.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_wallets_one_active_per_user_net
    ON wallets(user_id, network)
    WHERE is_active = TRUE AND archived_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_wallets_user_net_list
    ON wallets(user_id, network, archived_at, is_active DESC, created_at ASC);

ALTER TABLE sessions
    ADD COLUMN IF NOT EXISTS auth_method TEXT NOT NULL DEFAULT 'google'
        CHECK (auth_method IN ('google', 'wallet'));

UPDATE sessions s
SET auth_method = 'wallet'
FROM users u
WHERE s.user_id = u.id AND u.email LIKE '%@wallet.local';
