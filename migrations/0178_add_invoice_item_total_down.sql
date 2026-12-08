BEGIN;
ALTER TABLE transaction_invoice_items DROP COLUMN total;
COMMENT ON COLUMN transaction_invoice_items.line_total IS 'Entered by the admin; quantity and unit price are informational';
COMMIT;
