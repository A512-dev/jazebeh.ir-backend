BEGIN;

CREATE TABLE campaign_monitor_evaluations (
    id BIGSERIAL PRIMARY KEY,
    monitor_type VARCHAR(32) NOT NULL,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id) ON DELETE CASCADE,
    campaign_id BIGINT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    platform VARCHAR(32) NOT NULL,
    status VARCHAR(32) NOT NULL,
    total_sent BIGINT NOT NULL DEFAULT 0,
    total_parts BIGINT NOT NULL DEFAULT 0,
    total_delivered_parts BIGINT NOT NULL DEFAULT 0,
    delivery_rate DOUBLE PRECISION,
    total_clicks BIGINT NOT NULL DEFAULT 0,
    discrepancy_count BIGINT NOT NULL DEFAULT 0,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    notification_required BOOLEAN NOT NULL DEFAULT FALSE,
    notification_attempts INTEGER NOT NULL DEFAULT 0,
    notification_sent_at TIMESTAMPTZ,
    last_error TEXT,
    evaluated_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT (CURRENT_TIMESTAMP AT TIME ZONE 'UTC'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT (CURRENT_TIMESTAMP AT TIME ZONE 'UTC'),
    CONSTRAINT uk_campaign_monitor_evaluation UNIQUE (monitor_type, processed_campaign_id),
    CONSTRAINT ck_campaign_monitor_type CHECK (monitor_type IN ('delivery_rate', 'click_integrity')),
    CONSTRAINT ck_campaign_monitor_status CHECK (status IN ('pending', 'succeeded', 'notification_failed', 'notifying')),
    CONSTRAINT ck_campaign_monitor_attempts CHECK (notification_attempts >= 0),
    CONSTRAINT ck_campaign_monitor_totals CHECK (
        total_sent >= 0 AND total_parts >= 0 AND total_delivered_parts >= 0
        AND total_clicks >= 0 AND discrepancy_count >= 0
    )
);

CREATE INDEX idx_campaign_monitor_evaluations_campaign_id ON campaign_monitor_evaluations(campaign_id);
CREATE INDEX idx_campaign_monitor_evaluations_status ON campaign_monitor_evaluations(status);
CREATE INDEX idx_campaign_monitor_evaluations_updated_at ON campaign_monitor_evaluations(updated_at);
CREATE INDEX idx_campaign_monitor_notification_retry
    ON campaign_monitor_evaluations(monitor_type, status, notification_attempts)
    WHERE notification_required AND status = 'notification_failed';

CREATE TABLE campaign_click_integrity_discrepancies (
    id BIGSERIAL PRIMARY KEY,
    evaluation_id BIGINT NOT NULL REFERENCES campaign_monitor_evaluations(id) ON DELETE CASCADE,
    click_id BIGINT NOT NULL REFERENCES short_link_clicks(id) ON DELETE CASCADE,
    campaign_id BIGINT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    phone_number VARCHAR(20) NOT NULL DEFAULT '',
    reason VARCHAR(64) NOT NULL,
    sent_count BIGINT NOT NULL DEFAULT 0,
    successful_sent_count BIGINT NOT NULL DEFAULT 0,
    delivered_parts BIGINT NOT NULL DEFAULT 0,
    clicked_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT (CURRENT_TIMESTAMP AT TIME ZONE 'UTC'),
    CONSTRAINT uk_campaign_click_discrepancy UNIQUE (evaluation_id, click_id),
    CONSTRAINT ck_campaign_click_discrepancy_totals CHECK (
        sent_count >= 0 AND successful_sent_count >= 0 AND delivered_parts >= 0
    )
);

CREATE INDEX idx_campaign_click_discrepancies_evaluation_id ON campaign_click_integrity_discrepancies(evaluation_id);
CREATE INDEX idx_campaign_click_discrepancies_campaign_id ON campaign_click_integrity_discrepancies(campaign_id);

COMMIT;
