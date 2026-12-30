-- Install the writer first. Release the schema lock before the backfill.
BEGIN;
ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS scheduled_at timestamptz;

CREATE OR REPLACE FUNCTION sync_campaign_scheduled_at()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.scheduled_at := yamata_try_timestamptz(NULLIF(NEW.spec->>'schedule_at', ''));
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS campaigns_sync_schedule ON campaigns;
CREATE TRIGGER campaigns_sync_schedule
BEFORE INSERT OR UPDATE OF spec, scheduled_at ON campaigns
FOR EACH ROW EXECUTE FUNCTION sync_campaign_scheduled_at();
COMMIT;

-- The trigger parses the current spec, including after a concurrent edit.
UPDATE campaigns SET scheduled_at = NULL
WHERE scheduled_at IS NULL AND NULLIF(spec->>'schedule_at', '') IS NOT NULL;
