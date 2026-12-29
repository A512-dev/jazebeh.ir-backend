-- Campaign-scoped, tag-scoped action metrics for the campaign tag performance
-- report. The existing bundle, campaign and tag ATR tables are unchanged.
--
-- The composite primary key is the only index added by this migration, so no
-- index is built against existing large recipient, delivery or click tables.
-- It serves the bundle-scoped cleanup and the campaign-scoped report read.
BEGIN;

CREATE TABLE IF NOT EXISTS campaign_tag_action_metrics (
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),

    campaign_id INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,

    tag_id BIGINT NOT NULL REFERENCES tags(id),

    action_count BIGINT NOT NULL DEFAULT 0,

    eligible_delivered_count BIGINT NOT NULL DEFAULT 0,

    campaign_atr NUMERIC GENERATED ALWAYS AS (
        CASE
            WHEN eligible_delivered_count = 0 THEN NULL
            ELSE action_count::NUMERIC
                / eligible_delivered_count::NUMERIC
        END
    ) STORED,

    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT pk_campaign_tag_action_metrics
        PRIMARY KEY (bundle_id, campaign_id, tag_id),

    CONSTRAINT campaign_tag_action_counts_valid
        CHECK (
            action_count >= 0
            AND eligible_delivered_count >= 0
            AND action_count <= eligible_delivered_count
        )
);

COMMIT;
