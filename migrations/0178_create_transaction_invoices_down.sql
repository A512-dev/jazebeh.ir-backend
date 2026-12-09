-- Migration: 0178_create_transaction_invoices_down.sql
-- Description: Remove editable transaction invoices and ordered line items.

BEGIN;

DROP TABLE IF EXISTS transaction_invoice_items;
DROP TABLE IF EXISTS transaction_invoices;
DROP SEQUENCE IF EXISTS transaction_invoice_number_seq;

COMMIT;
