-- Correct the contribution of empty UIDs already materialized before the filter
-- fix. Preserve raw click history and the backfill cursor. At most one empty
-- pair exists per campaign, and DELETE RETURNING makes this repair idempotent.
-- Serialize with backfill, local flushes, and external imports.
BEGIN;
SELECT pg_advisory_xact_lock(1498697044, 1129468756);

WITH removed AS (
    DELETE FROM campaign_click_rate_recipients
    WHERE uid = ''
    RETURNING campaign_id
)
UPDATE campaigns AS campaign
SET click_count = GREATEST(campaign.click_count - 1, 0)
FROM removed
WHERE campaign.id = removed.campaign_id;

COMMIT;
-- No down migration: restoring invalid counts would reintroduce the bug.
