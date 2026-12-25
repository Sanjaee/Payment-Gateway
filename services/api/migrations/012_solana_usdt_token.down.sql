-- Rollback Migration 012: Remove USDT SPL Token Registry Entries

DELETE FROM token_registry
WHERE chain_code = 'solana'
  AND symbol = 'USDT'
  AND network_code IN ('mainnet-beta', 'devnet');
