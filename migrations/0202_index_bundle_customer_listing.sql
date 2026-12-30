-- Matches customer-scoped bundle lists and counts. Run outside a transaction.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_bundles_customer_updated_id
    ON bundles (customer_id, updated_at DESC, id DESC);
