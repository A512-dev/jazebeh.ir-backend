BEGIN;

-- Fail before changing any values if adding the offset would overflow BIGINT.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM transaction_invoices
        WHERE invoice_number > 9223372036854774807
    ) THEN
        RAISE EXCEPTION 'transaction invoice number cannot be increased by 1000 without BIGINT overflow';
    END IF;
END
$$;

-- Shift existing display numbers in place. The IDs and their references remain
-- stable; dropping the unique constraint avoids transient collisions while the
-- injective +1000 mapping is applied to every row (including soft-deleted rows).
ALTER TABLE transaction_invoices
    DROP CONSTRAINT uk_transaction_invoices_invoice_number;

UPDATE transaction_invoices
SET invoice_number = invoice_number + 1000;

ALTER TABLE transaction_invoices
    ADD CONSTRAINT uk_transaction_invoices_invoice_number UNIQUE (invoice_number);

-- The next allocation is above both the shifted invoices and the current
-- sequence position, and is at least 1000.
SELECT setval(
    'transaction_invoice_number_seq',
    GREATEST(
        999,
        COALESCE((SELECT MAX(invoice_number) FROM transaction_invoices), 0),
        (SELECT last_value FROM transaction_invoice_number_seq)
    ),
    true
);

COMMIT;
