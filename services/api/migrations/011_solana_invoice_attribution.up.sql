-- Migration 011: Solana Invoice Attribution, Creation Watermarks & Exclusive TX Claims
-- Prevents historical transaction replay and unrelated deposit misattribution on shared addresses.

ALTER TABLE payment_invoices
    ADD COLUMN IF NOT EXISTS reference_pubkey TEXT NOT NULL DEFAULT '';

ALTER TABLE payment_invoices
    ADD COLUMN IF NOT EXISTS baseline_slot BIGINT NOT NULL DEFAULT 0;

ALTER TABLE payment_invoices
    ADD COLUMN IF NOT EXISTS baseline_signature TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_payment_invoices_ref
    ON payment_invoices(chain_code, network_code, reference_pubkey)
    WHERE reference_pubkey <> '';

CREATE TABLE IF NOT EXISTS payment_invoice_tx_claims (
    chain_code TEXT NOT NULL REFERENCES chains(code),
    network_code TEXT NOT NULL,
    tx_id TEXT NOT NULL,
    invoice_id UUID NOT NULL REFERENCES payment_invoices(id) ON DELETE CASCADE,
    claimed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (chain_code, network_code, tx_id)
);

-- Backfill existing credited invoices so historical transactions can never be replayed.
INSERT INTO payment_invoice_tx_claims (chain_code, network_code, tx_id, invoice_id, claimed_at)
SELECT DISTINCT ON (chain_code, network_code, tx_id)
    chain_code,
    network_code,
    tx_id,
    id,
    COALESCE(settled_at, confirmed_at, created_at)
FROM payment_invoices
WHERE tx_id <> ''
ORDER BY chain_code, network_code, tx_id, created_at ASC
ON CONFLICT (chain_code, network_code, tx_id) DO NOTHING;
