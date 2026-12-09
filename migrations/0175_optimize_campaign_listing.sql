-- Run outside a transaction: concurrent index builds preserve normal writes.
-- Matches the latest-per-campaign finalization metadata lookup.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_transactions_campaign_finalization_latest
    ON transactions ((metadata->>'campaign_id'), id DESC)
    WHERE metadata->>'source' = 'campaign_update'
      AND metadata->>'operation' = 'reserve_budget'
      AND type = 'freeze' AND status = 'completed'
      AND deleted_at IS NULL;

-- Customer-scoped primary ordering, PostgreSQL can incrementally sort schedule
-- ties. Backward scans also support ascending click rates with NULLS FIRST.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_campaigns_customer_click_rate
    ON campaigns (customer_id, click_rate DESC NULLS LAST);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_campaigns_customer_updated_at
    ON campaigns (customer_id, updated_at DESC);
