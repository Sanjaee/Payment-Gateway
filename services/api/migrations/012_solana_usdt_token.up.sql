-- Migration 012: Trusted Tether USDT SPL Token Registry Entries (Solana Mainnet + Devnet)

INSERT INTO token_registry (chain_code, network_code, symbol, name, mint_address, decimals, is_trusted, is_enabled) VALUES
    ('solana', 'mainnet-beta', 'USDT', 'Tether USD', 'Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB', 6, TRUE, TRUE),
    ('solana', 'devnet', 'USDT', 'Tether USD (Devnet)', 'EJwZgeZrdC8TXTQbQBoL6bfuAnFUUy1PVCMB4DYPzVaS', 6, TRUE, TRUE)
ON CONFLICT (chain_code, network_code, symbol) DO NOTHING;
