BEGIN;

DROP INDEX IF EXISTS idx_short_link_clicks_event_uuid;
ALTER TABLE short_link_clicks DROP COLUMN IF EXISTS event_uuid;

DROP TABLE IF EXISTS campaign_click_rate_recipients;

DROP TABLE IF EXISTS click_rate_scheduler_state;

DROP INDEX IF EXISTS idx_campaigns_click_rate;
ALTER TABLE campaigns DROP COLUMN IF EXISTS click_rate;
ALTER TABLE campaigns DROP COLUMN IF EXISTS click_count;

COMMIT;
