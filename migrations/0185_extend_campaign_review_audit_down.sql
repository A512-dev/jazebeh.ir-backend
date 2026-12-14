-- Rollback removes the new audit results, preview attempts and notification ledger.
BEGIN;
DROP TABLE campaign_review_notifications;
DROP TABLE campaign_review_preview_attempts;
ALTER TABLE campaign_reviews
    DROP COLUMN approval_progress,
    DROP COLUMN criteria,
    DROP COLUMN score_complete,
    DROP COLUMN total_points,
    DROP COLUMN final_explanation,
    DROP COLUMN final_result;
COMMIT;
