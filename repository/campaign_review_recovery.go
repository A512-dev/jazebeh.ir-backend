package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// RecoverInterruptedCampaignReviews closes abandoned work without repeating a
// provider call or touching campaign funds. State and age predicates are
// checked in the UPDATE so an active worker winning the row lock is respected.
func RecoverInterruptedCampaignReviews(ctx context.Context, db *gorm.DB, regularBefore, previewBefore time.Time) error {
	db = db.WithContext(ctx)
	if err := db.Exec(`UPDATE campaign_reviews
SET progress = 'manual_review', current_stage = NULL,
    approval_progress = CASE WHEN approval_progress = 'in_progress' THEN 'failed' ELSE approval_progress END,
    final_explanation = CASE WHEN final_result IS NULL THEN 'Review interrupted before completion' ELSE final_explanation END,
    score_complete = COALESCE(score_complete, false),
    final_result = COALESCE(final_result, 'suspicious'),
    completed_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
WHERE progress = 'processing' AND updated_at < ?`, regularBefore).Error; err != nil {
		return err
	}
	return db.Exec(`UPDATE campaign_review_preview_attempts
SET preparation_state = CASE WHEN preparation_state = 'pending' THEN 'failed' ELSE preparation_state END,
    review_state = CASE WHEN review_state IN ('pending', 'processing') THEN 'failed' ELSE review_state END,
    delivery_state = CASE WHEN delivery_state = 'claimed' THEN 'uncertain' ELSE delivery_state END,
    technical_error_code = CASE WHEN delivery_state = 'claimed' THEN 'DELIVERY_UNCERTAIN' ELSE 'REVIEW_INTERRUPTED' END,
    updated_at = CURRENT_TIMESTAMP
WHERE updated_at < ?
  AND COALESCE((input_snapshot->>'recovery_not_before_unix')::bigint, 0) <= EXTRACT(EPOCH FROM CURRENT_TIMESTAMP)
  AND (
    delivery_state = 'claimed' OR
    (delivery_state = 'not_started' AND
     (preparation_state = 'pending' OR (preparation_state = 'completed' AND review_state IN ('pending','processing'))))
)`, previewBefore).Error
}
