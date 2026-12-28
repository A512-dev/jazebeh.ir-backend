BEGIN;

UPDATE campaign_reviews AS r
SET progress = 'superseded',
    current_stage = NULL,
    approval_progress = NULLIF(r.approval_progress, 'in_progress'),
    completed_at = COALESCE(r.completed_at, CURRENT_TIMESTAMP),
    updated_at = CURRENT_TIMESTAMP
FROM campaigns AS c
WHERE c.id = r.campaign_id
  AND c.status IN ('approved', 'running', 'executed', 'expired', 'interrupted',
                   'rejected', 'cancelled', 'cancelled-by-admin')
  AND r.progress IN ('processing', 'manual_review');

UPDATE campaign_reviews
SET approval_progress = NULL, updated_at = CURRENT_TIMESTAMP
WHERE progress = 'superseded' AND approval_progress = 'in_progress';

ALTER TABLE campaign_reviews ADD CONSTRAINT ck_campaign_reviews_superseded_approval
    CHECK (progress <> 'superseded' OR approval_progress IS DISTINCT FROM 'in_progress');

COMMIT;
