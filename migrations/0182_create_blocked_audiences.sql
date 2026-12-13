-- Global campaign-audience denylist. No existing campaign allocations are changed.
-- The primary key is the unique B-tree index used by every eligibility anti-join
-- and by audience-profile deletion/cascade checks.

BEGIN;

CREATE TABLE IF NOT EXISTS blocked_audiences (
    audience_id BIGINT NOT NULL REFERENCES audience_profiles(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT blocked_audiences_pkey PRIMARY KEY (audience_id)
);

COMMENT ON TABLE blocked_audiences IS
    'Audience profiles excluded from selection for every campaign and targeting method';

COMMIT;
