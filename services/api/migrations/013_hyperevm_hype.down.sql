-- Rollback Migration 013: Remove HyperEVM tables and rows

DROP TABLE IF EXISTS evm_wallet_transactions;
DROP TABLE IF EXISTS evm_wallets;

DELETE FROM chain_checkpoints WHERE chain_code = 'hyperevm';
DELETE FROM chain_networks WHERE chain_code = 'hyperevm';
DELETE FROM payment_invoice_tx_claims WHERE chain_code = 'hyperevm';
DELETE FROM payment_invoices WHERE chain_code = 'hyperevm';
DELETE FROM chains WHERE code = 'hyperevm';

ALTER TABLE chain_networks DROP CONSTRAINT IF EXISTS chain_networks_network_code_check;
ALTER TABLE chain_networks ADD CONSTRAINT chain_networks_network_code_check
    CHECK (network_code IN ('mainnet', 'mainnet-beta', 'signet', 'regtest', 'devnet'));

ALTER TABLE webhook_events DROP CONSTRAINT IF EXISTS webhook_events_network_check;
ALTER TABLE webhook_events ADD CONSTRAINT webhook_events_network_check
    CHECK (network IN ('regtest', 'signet', 'mainnet', 'mainnet-beta', 'devnet'));

ALTER TABLE chains DROP CONSTRAINT IF EXISTS chains_code_check;
ALTER TABLE chains ADD CONSTRAINT chains_code_check
    CHECK (code IN ('bitcoin', 'solana'));
