BEGIN;

ALTER TABLE line_numbers DROP CONSTRAINT IF EXISTS chk_line_numbers_provider;
ALTER TABLE line_numbers ADD CONSTRAINT chk_line_numbers_provider CHECK (provider IN ('payamsms', 'candoo', 'persiafava'));

ALTER TABLE sent_sms DROP CONSTRAINT IF EXISTS chk_sent_sms_provider;
ALTER TABLE sent_sms ADD CONSTRAINT chk_sent_sms_provider CHECK (provider IN ('payamsms', 'candoo', 'persiafava'));

ALTER TABLE campaign_status_jobs DROP CONSTRAINT IF EXISTS chk_campaign_status_jobs_sms_provider;
ALTER TABLE campaign_status_jobs ADD CONSTRAINT chk_campaign_status_jobs_sms_provider CHECK (provider IS NULL OR provider IN ('payamsms', 'candoo', 'persiafava'));

ALTER TABLE sms_status_results DROP CONSTRAINT IF EXISTS chk_sms_status_results_provider;
ALTER TABLE sms_status_results ADD CONSTRAINT chk_sms_status_results_provider CHECK (provider IN ('payamsms', 'candoo', 'persiafava'));

ALTER TABLE sms_provider_send_attempts DROP CONSTRAINT IF EXISTS chk_sms_provider_send_attempts_provider;
ALTER TABLE sms_provider_send_attempts ADD CONSTRAINT chk_sms_provider_send_attempts_provider CHECK (provider IN ('payamsms', 'candoo', 'persiafava'));

-- Extended provider message IDs are not documented with a maximum length.
ALTER TABLE sent_sms ALTER COLUMN server_id TYPE TEXT;

CREATE SEQUENCE IF NOT EXISTS persiafava_request_id_seq AS BIGINT MINVALUE 1 MAXVALUE 2176782335 NO CYCLE;
CREATE TABLE IF NOT EXISTS persiafava_send_intents (
 request_uniqueid VARCHAR(6) PRIMARY KEY CHECK (request_uniqueid ~ '^[0-9A-Z]{6}$' AND request_uniqueid <> '000000'),
 processed_campaign_id BIGINT REFERENCES processed_campaigns(id) ON DELETE RESTRICT,
 tracking_ids TEXT[] NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

COMMIT;
