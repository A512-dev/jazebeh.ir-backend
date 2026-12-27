package repository

import (
	"context"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CampaignMonitorRepository provides the database operations shared by the
// delivery-rate and click-integrity daily monitors.
type CampaignMonitorRepository interface {
	ListNewCandidates(ctx context.Context, monitorType string, from, to time.Time, staleBefore time.Time) ([]*models.CampaignMonitorCandidate, error)
	ClickDiscrepancies(ctx context.Context, processedCampaignID uint) ([]*models.CampaignClickIntegrityDiscrepancy, error)
	ClaimEvaluation(ctx context.Context, evaluation *models.CampaignMonitorEvaluation, discrepancies []*models.CampaignClickIntegrityDiscrepancy, staleBefore time.Time) (bool, error)
	PendingNotifications(ctx context.Context, monitorType string, maxAttempts int, staleBefore time.Time) ([]*models.CampaignMonitorEvaluation, error)
	ListAmbiguousNotifications(ctx context.Context, monitorType string, staleBefore time.Time) ([]*models.CampaignMonitorEvaluation, error)
	MarkAmbiguousNotification(ctx context.Context, id uint, message string) error
	BeginNotification(ctx context.Context, id uint) (bool, error)
	CompleteEvaluation(ctx context.Context, id uint, notificationAttempts int, notifiedAt *time.Time) error
	FailNotification(ctx context.Context, id uint, notificationAttempts int, message string) error
}

type CampaignMonitorRepositoryImpl struct {
	db *gorm.DB
}

func NewCampaignMonitorRepository(db *gorm.DB) CampaignMonitorRepository {
	return &CampaignMonitorRepositoryImpl{db: db}
}

func (r *CampaignMonitorRepositoryImpl) ListNewCandidates(ctx context.Context, monitorType string, from, to time.Time, staleBefore time.Time) ([]*models.CampaignMonitorCandidate, error) {
	var rows []*models.CampaignMonitorCandidate
	const query = `
		SELECT pc.id AS processed_campaign_id, pc.campaign_id,
			COALESCE(NULLIF(LOWER(TRIM(pc.campaign_json ->> 'platform')), ''), 'sms') AS platform,
			pc.created_at AS executed_at, pc.statistics, cardinality(pc.audience_ids) AS audience_count,
			(SELECT COUNT(*) FROM short_link_clicks slc
			 WHERE slc.campaign_id = pc.campaign_id AND NOT slc.is_test) AS total_clicks
		FROM processed_campaigns pc
		WHERE pc.is_current
			AND pc.created_at >= ? AND pc.created_at < ?
			AND COALESCE(NULLIF(LOWER(TRIM(pc.campaign_json ->> 'platform')), ''), 'sms') IN ('sms', 'bale', 'rubika', 'splus')
			AND NOT EXISTS (
				SELECT 1 FROM campaign_monitor_evaluations e
				WHERE e.processed_campaign_id = pc.id
					AND e.monitor_type = ?
					AND (e.status <> ? OR e.updated_at >= ?)
			)
		ORDER BY pc.created_at, pc.id`
	start := time.Now()
	err := r.db.WithContext(ctx).Raw(query, from, to, monitorType, models.CampaignMonitorEvaluationPending, staleBefore).Scan(&rows).Error
	querylog.LogQuery("CampaignMonitor.ListNewCandidates", time.Since(start), err, "", query)
	return rows, err
}

func (r *CampaignMonitorRepositoryImpl) ClickDiscrepancies(ctx context.Context, processedCampaignID uint) ([]*models.CampaignClickIntegrityDiscrepancy, error) {
	var rows []*models.CampaignClickIntegrityDiscrepancy
	const query = `
		WITH sent AS (
            SELECT s.phone_number, st.total_parts, st.total_delivered_parts
            FROM sent_sms s LEFT JOIN sms_status_results st ON st.processed_campaign_id = s.processed_campaign_id AND st.tracking_id = s.tracking_id
            WHERE s.processed_campaign_id = ?
            UNION ALL
            SELECT s.phone_number, st.total_parts, st.total_delivered_parts
            FROM sent_bale_messages s LEFT JOIN bale_status_results st ON st.processed_campaign_id = s.processed_campaign_id AND st.tracking_id = s.tracking_id
            WHERE s.processed_campaign_id = ? AND s.is_current
            UNION ALL
            SELECT s.phone_number, st.total_parts, st.total_delivered_parts
            FROM sent_rubika_messages s LEFT JOIN rubika_status_results st ON st.processed_campaign_id = s.processed_campaign_id AND st.tracking_id = s.tracking_id
            WHERE s.processed_campaign_id = ?
            UNION ALL
            SELECT s.phone_number, st.total_parts, st.total_delivered_parts
            FROM sent_splus_messages s LEFT JOIN splus_status_results st ON st.processed_campaign_id = s.processed_campaign_id AND st.tracking_id = s.tracking_id
            WHERE s.processed_campaign_id = ?
        ), recipients AS (
            SELECT phone_number, COUNT(*) AS sent_count,
                COUNT(*) FILTER (WHERE total_parts > 0 AND total_parts = total_delivered_parts) AS successful_sent_count,
                COALESCE(SUM(total_delivered_parts), 0) AS delivered_parts
            FROM sent GROUP BY phone_number
        )
		SELECT slc.id AS click_id, slc.campaign_id, COALESCE(slc.phone_number, '') AS phone_number,
			CASE
				WHEN slc.phone_number IS NULL OR BTRIM(slc.phone_number) = '' THEN 'missing_phone_number'
				WHEN r.phone_number IS NULL THEN 'missing_sent_message'
				WHEN r.successful_sent_count <> r.sent_count THEN 'not_all_messages_successful'
				WHEN r.delivered_parts <> r.sent_count THEN 'delivered_parts_mismatch'
				ELSE 'untraceable_click'
			END AS reason,
			COALESCE(r.sent_count, 0) AS sent_count,
			COALESCE(r.successful_sent_count, 0) AS successful_sent_count,
			COALESCE(r.delivered_parts, 0) AS delivered_parts,
			slc.created_at AS clicked_at
		FROM short_link_clicks slc
		JOIN processed_campaigns pc ON pc.id = ? AND pc.campaign_id = slc.campaign_id
		LEFT JOIN recipients r ON r.phone_number = slc.phone_number
		WHERE NOT slc.is_test
			AND (r.phone_number IS NULL OR r.successful_sent_count <> r.sent_count
				OR r.delivered_parts <> r.sent_count)
		ORDER BY slc.id`
	start := time.Now()
	err := r.db.WithContext(ctx).Raw(query, processedCampaignID, processedCampaignID, processedCampaignID, processedCampaignID, processedCampaignID).Scan(&rows).Error
	querylog.LogQuery("CampaignMonitor.ClickDiscrepancies", time.Since(start), err, "", query)
	return rows, err
}

func (r *CampaignMonitorRepositoryImpl) ClaimEvaluation(ctx context.Context, evaluation *models.CampaignMonitorEvaluation, discrepancies []*models.CampaignClickIntegrityDiscrepancy, staleBefore time.Time) (bool, error) {
	claimed := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "monitor_type"}, {Name: "processed_campaign_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"status":                models.CampaignMonitorEvaluationPending,
				"details":               evaluation.Details,
				"total_sent":            evaluation.TotalSent,
				"total_parts":           evaluation.TotalParts,
				"total_delivered_parts": evaluation.TotalDeliveredParts,
				"delivery_rate":         evaluation.DeliveryRate,
				"total_clicks":          evaluation.TotalClicks,
				"discrepancy_count":     evaluation.DiscrepancyCount,
				"notification_required": evaluation.NotificationRequired,
				"evaluated_at":          evaluation.EvaluatedAt,
				"updated_at":            evaluation.UpdatedAt,
				"last_error":            nil,
			}),
			Where: clause.Where{Exprs: []clause.Expression{
				clause.Eq{Column: clause.Column{Table: "campaign_monitor_evaluations", Name: "status"}, Value: models.CampaignMonitorEvaluationPending},
				clause.Lt{Column: clause.Column{Table: "campaign_monitor_evaluations", Name: "updated_at"}, Value: staleBefore},
			}},
		}).Create(evaluation)
		if result.Error != nil {
			return result.Error
		}
		claimed = result.RowsAffected == 1
		if !claimed {
			return nil
		}
		if err := tx.Where("evaluation_id = ?", evaluation.ID).Delete(&models.CampaignClickIntegrityDiscrepancy{}).Error; err != nil {
			return err
		}
		if len(discrepancies) > 0 {
			for _, discrepancy := range discrepancies {
				discrepancy.EvaluationID = evaluation.ID
			}
			if err := tx.Create(&discrepancies).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return claimed, err
}

func (r *CampaignMonitorRepositoryImpl) PendingNotifications(ctx context.Context, monitorType string, maxAttempts int, staleBefore time.Time) ([]*models.CampaignMonitorEvaluation, error) {
	var rows []*models.CampaignMonitorEvaluation
	err := r.db.WithContext(ctx).Raw(`
		UPDATE campaign_monitor_evaluations SET status = ?, updated_at = ?, notification_attempts = notification_attempts + 1
		WHERE id IN (
			SELECT id FROM campaign_monitor_evaluations
			WHERE monitor_type = ? AND notification_required AND notification_attempts < ?
				AND status = ?
			ORDER BY id FOR UPDATE SKIP LOCKED
		)
		RETURNING *`,
		models.CampaignMonitorEvaluationNotifying, time.Now().UTC(), monitorType, maxAttempts,
		models.CampaignMonitorEvaluationNotificationFailed,
	).Scan(&rows).Error
	return rows, err
}

func (r *CampaignMonitorRepositoryImpl) ListAmbiguousNotifications(ctx context.Context, monitorType string, staleBefore time.Time) ([]*models.CampaignMonitorEvaluation, error) {
	var rows []*models.CampaignMonitorEvaluation
	err := r.db.WithContext(ctx).Where("monitor_type = ? AND status = ? AND updated_at < ?", monitorType, models.CampaignMonitorEvaluationNotifying, staleBefore).Find(&rows).Error
	return rows, err
}

func (r *CampaignMonitorRepositoryImpl) MarkAmbiguousNotification(ctx context.Context, id uint, message string) error {
	return r.db.WithContext(ctx).Model(&models.CampaignMonitorEvaluation{}).Where("id = ? AND status = ?", id, models.CampaignMonitorEvaluationNotifying).Update("last_error", message).Error
}

// BeginNotification records the external side effect before it is attempted.
// A stale notifying row needs manual reconciliation because acceptance may be ambiguous.
func (r *CampaignMonitorRepositoryImpl) BeginNotification(ctx context.Context, id uint) (bool, error) {
	result := r.db.WithContext(ctx).Model(&models.CampaignMonitorEvaluation{}).
		Where("id = ? AND status = ?", id, models.CampaignMonitorEvaluationPending).
		Updates(map[string]any{"status": models.CampaignMonitorEvaluationNotifying, "notification_attempts": gorm.Expr("notification_attempts + 1"), "updated_at": time.Now().UTC()})
	return result.RowsAffected == 1, result.Error
}

func (r *CampaignMonitorRepositoryImpl) CompleteEvaluation(ctx context.Context, id uint, notificationAttempts int, notifiedAt *time.Time) error {
	return r.db.WithContext(ctx).Model(&models.CampaignMonitorEvaluation{}).Where("id = ?", id).Updates(map[string]any{
		"status":                models.CampaignMonitorEvaluationSucceeded,
		"notification_attempts": notificationAttempts,
		"notification_sent_at":  notifiedAt,
		"completed_at":          time.Now().UTC(),
		"updated_at":            time.Now().UTC(),
		"last_error":            nil,
	}).Error
}

func (r *CampaignMonitorRepositoryImpl) FailNotification(ctx context.Context, id uint, notificationAttempts int, message string) error {
	return r.db.WithContext(ctx).Model(&models.CampaignMonitorEvaluation{}).Where("id = ?", id).Updates(map[string]any{
		"status":                models.CampaignMonitorEvaluationNotificationFailed,
		"notification_attempts": notificationAttempts,
		"updated_at":            time.Now().UTC(),
		"last_error":            message,
	}).Error
}
