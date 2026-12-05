-- Materialize per-campaign click count and click rate. The ClickRateScheduler
-- maintains campaigns.click_count by folding new short_link_clicks rows in
-- bounded batches and advancing a durable cursor; campaigns.click_rate is a
-- generated column derived from the click count and the delivery-denominator
-- statistic. PostgreSQL updates the generated rate when either input changes.

BEGIN;

ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS click_count BIGINT NOT NULL DEFAULT 0;

ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS click_rate NUMERIC GENERATED ALWAYS AS (
    CASE
        WHEN COALESCE(
            NULLIF(BTRIM(statistics->>'aggregatedTotalSent'), '')::double precision,
            0
        ) > 0 THEN
            click_count::double precision
            / NULLIF(BTRIM(statistics->>'aggregatedTotalSent'), '')::double precision
        ELSE NULL
    END
) STORED;

CREATE INDEX IF NOT EXISTS idx_campaigns_click_rate
    ON campaigns (click_rate DESC NULLS LAST);

CREATE TABLE IF NOT EXISTS click_rate_scheduler_state (
    id SMALLINT PRIMARY KEY,
    last_click_id BIGINT NOT NULL DEFAULT 0,
    backfill_target_id BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT click_rate_scheduler_state_singleton CHECK (id = 1)
);

INSERT INTO click_rate_scheduler_state (id)
VALUES (1)
ON CONFLICT (id) DO NOTHING;

-- A UID contributes at most once to each campaign, even across batches.
CREATE TABLE IF NOT EXISTS campaign_click_rate_recipients (
    campaign_id BIGINT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    uid VARCHAR(64) NOT NULL,
    PRIMARY KEY (campaign_id, uid)
);

-- Local flush retries use a stable event UUID. Existing clicks have no UUID.
ALTER TABLE short_link_clicks ADD COLUMN IF NOT EXISTS event_uuid UUID;
CREATE UNIQUE INDEX IF NOT EXISTS idx_short_link_clicks_event_uuid ON short_link_clicks (event_uuid) WHERE event_uuid IS NOT NULL;

-- Deployment stops click writers before migrations; later inserts are
-- materialized in their own import/flush transactions.
UPDATE click_rate_scheduler_state SET backfill_target_id = (SELECT COALESCE(MAX(id), 0) FROM short_link_clicks) WHERE id = 1;

COMMIT;
