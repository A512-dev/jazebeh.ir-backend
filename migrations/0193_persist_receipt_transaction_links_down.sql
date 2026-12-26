BEGIN;
DROP INDEX IF EXISTS uk_transactions_deposit_receipt_id;
ALTER TABLE transactions
    DROP CONSTRAINT transactions_receipt_link_requires_method,
    DROP COLUMN deposit_receipt_id,
    DROP COLUMN receipt_method;
COMMIT;
