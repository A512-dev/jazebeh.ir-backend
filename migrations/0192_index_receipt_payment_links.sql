-- Run outside a transaction to allow concurrent writes.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_requests_receipt_link
    ON payment_requests ((metadata->>'deposit_receipt_uuid'), customer_id)
    WHERE deleted_at IS NULL AND status = 'completed'
      AND metadata->>'source' = 'deposit_receipt';
