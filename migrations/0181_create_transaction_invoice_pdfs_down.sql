-- Migration: 0181_create_transaction_invoice_pdfs_down.sql
-- Description: Remove transaction invoice PDF metadata.

BEGIN;

DROP TABLE IF EXISTS transaction_invoice_pdfs;

COMMIT;
