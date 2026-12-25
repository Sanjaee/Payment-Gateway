DROP TABLE IF EXISTS payment_invoice_tx_claims;
DROP INDEX IF EXISTS idx_payment_invoices_ref;
ALTER TABLE payment_invoices
    DROP COLUMN IF EXISTS baseline_signature,
    DROP COLUMN IF EXISTS baseline_slot,
    DROP COLUMN IF EXISTS reference_pubkey;
