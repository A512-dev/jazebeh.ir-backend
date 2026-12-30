BEGIN;
DROP TRIGGER IF EXISTS campaigns_sync_schedule ON campaigns;
DROP FUNCTION IF EXISTS sync_campaign_scheduled_at();
ALTER TABLE campaigns DROP COLUMN IF EXISTS scheduled_at;
COMMIT;
