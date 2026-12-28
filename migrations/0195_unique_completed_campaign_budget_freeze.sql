-- Reconcile historical duplicates before installing this guard. A plain index
-- build is transactional, including failure when duplicates already exist.
CREATE UNIQUE INDEX uq_transactions_completed_campaign_budget_freeze
    ON transactions (((metadata->>'campaign_id')::bigint))
    WHERE deleted_at IS NULL AND type = 'freeze' AND status = 'completed'
      AND metadata->>'source' = 'campaign_update'
      AND metadata->>'operation' = 'reserve_budget';
