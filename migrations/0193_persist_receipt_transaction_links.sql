-- Store one authoritative receipt link on the depositor's credit transaction.
BEGIN;

ALTER TABLE transactions
    ADD COLUMN receipt_method boolean NOT NULL DEFAULT false,
    ADD COLUMN deposit_receipt_id bigint REFERENCES deposit_receipts(id) ON DELETE SET NULL,
    ADD CONSTRAINT transactions_receipt_link_requires_method
        CHECK (deposit_receipt_id IS NULL OR receipt_method);

-- Historical links are derived once from the existing payment provenance.
-- Ambiguous, missing, or cross-customer receipts are not assigned arbitrarily.
WITH credits AS (
    SELECT t.id AS transaction_id, r.id AS receipt_id
    FROM transactions t
    JOIN payment_requests p ON p.correlation_id = t.correlation_id
        AND p.customer_id = t.customer_id AND p.wallet_id = t.wallet_id
        AND t.metadata->>'payment_request_id' = p.id::text
        AND p.deleted_at IS NULL AND p.status = 'completed'
        AND p.metadata->>'source' = 'deposit_receipt'
    LEFT JOIN deposit_receipts r ON r.uuid::text = p.metadata->>'deposit_receipt_uuid'
        AND r.customer_id = p.customer_id AND r.deleted_at IS NULL AND r.status = 'approved'
    WHERE t.deleted_at IS NULL AND t.status = 'completed' AND t.type = 'deposit'
        AND t.metadata->>'source' = 'payment_callback_increase_customer_free_plus_credit'
        AND t.metadata->>'operation' = 'increase_customer_free_plus_credit'
), candidates AS (
    SELECT transaction_id, receipt_id, count(*) OVER (PARTITION BY receipt_id) AS receipt_count
    FROM credits
)
UPDATE transactions t SET receipt_method = true,
    deposit_receipt_id = CASE WHEN c.receipt_count = 1 THEN c.receipt_id END
FROM candidates c WHERE t.id = c.transaction_id;

CREATE UNIQUE INDEX uk_transactions_deposit_receipt_id
    ON transactions (deposit_receipt_id) WHERE deposit_receipt_id IS NOT NULL;

COMMIT;
