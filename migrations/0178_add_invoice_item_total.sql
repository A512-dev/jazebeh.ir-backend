BEGIN;
ALTER TABLE transaction_invoice_items ADD COLUMN total BIGINT;
-- PostgreSQL checks BIGINT overflow; any invalid backfill rolls back atomically.
UPDATE transaction_invoice_items SET total = line_total + COALESCE(discount_amount, 0)
WHERE line_total IS NOT NULL;
COMMENT ON COLUMN transaction_invoice_items.line_total IS 'Calculated as total minus discount_amount';
COMMIT;
