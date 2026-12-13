-- Extend the existing single regular-review row without changing legacy scores.
BEGIN;
ALTER TABLE campaign_reviews
    ADD COLUMN final_result VARCHAR(32),
    ADD COLUMN final_explanation TEXT,
    ADD COLUMN total_points INTEGER,
    ADD COLUMN score_complete BOOLEAN,
    ADD COLUMN criteria JSONB,
    ADD COLUMN approval_progress VARCHAR(32),
    ADD CONSTRAINT ck_campaign_reviews_final_result CHECK (final_result IS NULL OR final_result IN ('approved', 'suspicious')),
    ADD CONSTRAINT ck_campaign_reviews_total_points CHECK (total_points IS NULL OR total_points >= 0),
    ADD CONSTRAINT ck_campaign_reviews_criteria CHECK (criteria IS NULL OR jsonb_typeof(criteria) = 'array');

-- These attempts belong exclusively to the single-number preview endpoint.
CREATE TABLE campaign_review_preview_attempts (
    id BIGSERIAL PRIMARY KEY,
    campaign_id BIGINT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL,
    idempotency_key TEXT NOT NULL,
    input_fingerprint CHAR(64) NOT NULL,
    recipient TEXT NOT NULL,
    input_snapshot JSONB,
    preparation JSONB,
    preparation_state VARCHAR(32) NOT NULL DEFAULT 'pending',
    review_state VARCHAR(32) NOT NULL DEFAULT 'pending',
    final_result VARCHAR(32),
    final_explanation TEXT,
    total_points INTEGER,
    score_complete BOOLEAN,
    criteria JSONB,
    technical_error_code TEXT,
    delivery_state VARCHAR(32) NOT NULL DEFAULT 'not_started',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uk_campaign_review_preview_attempt_key UNIQUE (customer_id, idempotency_key),
    CONSTRAINT ck_campaign_review_preview_fingerprint CHECK (length(trim(input_fingerprint)) = 64),
    CONSTRAINT ck_campaign_review_preview_result CHECK (final_result IS NULL OR final_result IN ('approved', 'suspicious')),
    CONSTRAINT ck_campaign_review_preview_points CHECK (total_points IS NULL OR total_points >= 0),
    CONSTRAINT ck_campaign_review_preview_criteria CHECK (criteria IS NULL OR jsonb_typeof(criteria) = 'array'),
    CONSTRAINT ck_campaign_review_preview_preparation CHECK (preparation_state IN ('pending', 'completed', 'failed')),
    CONSTRAINT ck_campaign_review_preview_review CHECK (review_state IN ('pending', 'processing', 'completed', 'failed')),
    CONSTRAINT ck_campaign_review_preview_delivery CHECK (delivery_state IN ('not_started', 'claimed', 'accepted', 'failed', 'uncertain'))
);
CREATE INDEX idx_campaign_review_preview_attempts_campaign_created
    ON campaign_review_preview_attempts(campaign_id, created_at DESC);

CREATE TABLE campaign_review_notifications (
    id BIGSERIAL PRIMARY KEY,
    campaign_id BIGINT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    notification_type VARCHAR(32) NOT NULL,
    recipient TEXT NOT NULL,
    delivery_state VARCHAR(32) NOT NULL DEFAULT 'pending',
    error_code TEXT,
    attempted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uk_campaign_review_notification UNIQUE (campaign_id, notification_type, recipient),
    CONSTRAINT ck_campaign_review_notification_state CHECK (delivery_state IN ('pending', 'attempted', 'accepted', 'failed', 'uncertain'))
);
COMMIT;
