-- Removes only the campaign-tag action metric table introduced by 0196.
-- Existing bundle, campaign and tag ATR tables are untouched.
BEGIN;

DROP TABLE IF EXISTS campaign_tag_action_metrics;

COMMIT;
