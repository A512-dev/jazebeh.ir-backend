package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	// ErrCampaignReviewNotFound reports that the campaign has no persisted
	// review. It is distinct from a review whose stages are unconfigured: that
	// review exists and carries an explicit unconfigured decision.
	ErrCampaignReviewNotFound = errors.New("campaign review not found")
	// ErrCampaignReviewAlreadyExists reports that another evaluation already
	// owns this campaign's single review row. The caller must not run a second
	// evaluation; it should reload the existing row instead.
	ErrCampaignReviewAlreadyExists = errors.New("campaign review already exists")
)

// CampaignReviewRepository owns the single persisted review per campaign. It
// never writes campaign status, budgets, or financial rows: automatic approval
// is a separate, guarded step that verifies the frozen input hash first.
type CampaignReviewRepository interface {
	// Create inserts the campaign's review row. A duplicate returns
	// ErrCampaignReviewAlreadyExists and leaves the existing row untouched.
	Create(ctx context.Context, review *models.CampaignReview) error
	// Update rewrites the mutable lifecycle and stage-outcome columns of the
	// campaign's existing row. It never changes the frozen input snapshot or
	// campaign identity.
	Update(ctx context.Context, review *models.CampaignReview) error
	// ByCampaignID returns the campaign's review row, or
	// ErrCampaignReviewNotFound when the campaign was never reviewed.
	ByCampaignID(ctx context.Context, campaignID uint) (*models.CampaignReview, error)
	// SummariesByCampaignIDs returns a summary per reviewed campaign. Campaigns
	// without a review row are simply absent from the map, so a missing review
	// can never be confused with an unclassified one.
	SummariesByCampaignIDs(ctx context.Context, campaignIDs []uint) (map[uint]models.CampaignReviewSummary, error)
}

// campaignReviewRepository implements CampaignReviewRepository. It owns the
// single persisted review per campaign and never writes campaign status,
// budgets, or financial rows: automatic approval is a separate, guarded step
// that verifies the frozen input hash first.
type campaignReviewRepository struct{ db *gorm.DB }

// NewCampaignReviewRepository creates a campaign review repository.
func NewCampaignReviewRepository(db *gorm.DB) CampaignReviewRepository {
	return &campaignReviewRepository{db: db}
}

func (r *campaignReviewRepository) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *campaignReviewRepository) Create(ctx context.Context, review *models.CampaignReview) error {
	if review == nil {
		return errors.New("campaign review is nil")
	}
	if err := r.getDB(ctx).Create(review).Error; err != nil {
		if isCampaignReviewDuplicateError(err) {
			return fmt.Errorf("%w: campaign %d", ErrCampaignReviewAlreadyExists, review.CampaignID)
		}
		return fmt.Errorf("create campaign review for campaign %d: %w", review.CampaignID, err)
	}
	return nil
}

func (r *campaignReviewRepository) ByCampaignID(ctx context.Context, campaignID uint) (*models.CampaignReview, error) {
	var review models.CampaignReview
	err := r.getDB(ctx).Where("campaign_id = ?", campaignID).First(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: campaign %d", ErrCampaignReviewNotFound, campaignID)
	}
	if err != nil {
		return nil, fmt.Errorf("load campaign review for campaign %d: %w", campaignID, err)
	}
	return &review, nil
}

func (r *campaignReviewRepository) Update(ctx context.Context, review *models.CampaignReview) error {
	if review == nil {
		return errors.New("campaign review is nil")
	}
	now := time.Now().UTC()
	review.UpdatedAt = now
	result := r.getDB(ctx).
		Model(&models.CampaignReview{}).
		Where("campaign_id = ?", review.CampaignID).
		Updates(campaignReviewUpdateValues(review, now))
	if result.Error != nil {
		return fmt.Errorf("update campaign review for campaign %d: %w", review.CampaignID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: campaign %d", ErrCampaignReviewNotFound, review.CampaignID)
	}
	return nil
}

func (r *campaignReviewRepository) SummariesByCampaignIDs(
	ctx context.Context,
	campaignIDs []uint,
) (map[uint]models.CampaignReviewSummary, error) {
	summaries := make(map[uint]models.CampaignReviewSummary, len(campaignIDs))
	if len(campaignIDs) == 0 {
		return summaries, nil
	}
	var rows []models.CampaignReviewSummary
	if err := r.getDB(ctx).
		Model(&models.CampaignReview{}).
		Select("campaign_id, progress, final_result, algorithmic_decision, ai_decision, updated_at").
		Where("campaign_id IN ?", campaignIDs).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list campaign review summaries: %w", err)
	}
	for _, row := range rows {
		summaries[row.CampaignID] = row
	}
	return summaries, nil
}

// campaignReviewUpdateValues lists every mutable column explicitly so a cleared
// field (for example an error that no longer applies) is written as NULL instead
// of being skipped as a zero value.
func campaignReviewUpdateValues(review *models.CampaignReview, now time.Time) map[string]any {
	return map[string]any{
		"final_result":                   review.FinalResult,
		"final_explanation":              review.FinalExplanation,
		"total_points":                   review.TotalPoints,
		"score_complete":                 review.ScoreComplete,
		"criteria":                       review.Criteria,
		"approval_progress":              review.ApprovalProgress,
		"progress":                       review.Progress,
		"current_stage":                  campaignReviewStageValue(review.CurrentStage),
		"algorithmic_decision":           campaignReviewDecisionValue(review.AlgorithmicDecision),
		"algorithmic_score":              review.AlgorithmicScore,
		"algorithmic_explanation":        review.AlgorithmicExplanation,
		"algorithmic_error_code":         review.AlgorithmicErrorCode,
		"algorithmic_error_message":      review.AlgorithmicErrorMessage,
		"algorithmic_rule_contributions": review.AlgorithmicRuleContributions,
		"algorithmic_evaluated_at":       review.AlgorithmicEvaluatedAt,
		"ai_decision":                    campaignReviewDecisionValue(review.AIDecision),
		"ai_score":                       review.AIScore,
		"ai_explanation":                 review.AIExplanation,
		"ai_error_code":                  review.AIErrorCode,
		"ai_error_message":               review.AIErrorMessage,
		"ai_model_name":                  review.AIModelName,
		"ai_provider_response_id":        review.AIProviderResponse,
		"ai_evaluated_at":                review.AIEvaluatedAt,
		"completed_at":                   review.CompletedAt,
		"updated_at":                     now,
	}
}

func campaignReviewStageValue(stage *models.CampaignReviewStage) any {
	if stage == nil {
		return nil
	}
	return stage.String()
}

func campaignReviewDecisionValue(decision *models.ReviewDecision) any {
	if decision == nil {
		return nil
	}
	return decision.String()
}

// isCampaignReviewDuplicateError detects the unique campaign_id violation.
// Either PostgreSQL driver can surface it, and any duplicate insert means the
// review row already exists, so no evaluation may start.
func isCampaignReviewDuplicateError(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == "23505"
}

var (
	ErrCampaignReviewPreviewAttemptNotFound = errors.New("campaign review preview attempt not found")
	ErrCampaignReviewPreviewAttemptExists   = errors.New("campaign review preview attempt already exists")
	ErrCampaignReviewNotificationNotFound   = errors.New("campaign review notification not found")
	ErrCampaignReviewNotificationExists     = errors.New("campaign review notification already exists")
)

// CampaignReviewPreviewAttemptRepository claims preview idempotency keys and
// stores preparation, review and delivery state independently of the regular
// campaign review row.
type CampaignReviewPreviewAttemptRepository interface {
	Claim(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error
	ByIdempotencyKey(ctx context.Context, customerID uint, key string) (*models.CampaignReviewPreviewAttempt, error)
	Update(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error
}

type campaignReviewPreviewAttemptRepository struct{ db *gorm.DB }

func NewCampaignReviewPreviewAttemptRepository(db *gorm.DB) CampaignReviewPreviewAttemptRepository {
	return &campaignReviewPreviewAttemptRepository{db: db}
}

func (r *campaignReviewPreviewAttemptRepository) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *campaignReviewPreviewAttemptRepository) Claim(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error {
	if attempt == nil {
		return errors.New("campaign review preview attempt is nil")
	}
	if attempt.CampaignID == 0 || attempt.CustomerID == 0 || strings.TrimSpace(attempt.IdempotencyKey) == "" || attempt.Recipient == "" {
		return errors.New("campaign review preview attempt is missing its campaign, customer, idempotency key or normalized recipient")
	}
	if len(attempt.InputFingerprint) != 64 {
		return errors.New("campaign review preview attempt fingerprint must be a SHA-256 hex digest")
	}
	if _, err := hex.DecodeString(attempt.InputFingerprint); err != nil {
		return errors.New("campaign review preview attempt fingerprint must be a SHA-256 hex digest")
	}
	if err := r.getDB(ctx).Create(attempt).Error; err != nil {
		if isCampaignReviewDuplicateError(err) {
			return fmt.Errorf("%w: customer %d", ErrCampaignReviewPreviewAttemptExists, attempt.CustomerID)
		}
		return fmt.Errorf("claim campaign review preview attempt for customer %d: %w", attempt.CustomerID, err)
	}
	return nil
}

func (r *campaignReviewPreviewAttemptRepository) ByIdempotencyKey(ctx context.Context, customerID uint, key string) (*models.CampaignReviewPreviewAttempt, error) {
	var attempt models.CampaignReviewPreviewAttempt
	err := r.getDB(ctx).Where("customer_id = ? AND idempotency_key = ?", customerID, key).First(&attempt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: customer %d", ErrCampaignReviewPreviewAttemptNotFound, customerID)
	}
	if err != nil {
		return nil, fmt.Errorf("load campaign review preview attempt: %w", err)
	}
	return &attempt, nil
}

func (r *campaignReviewPreviewAttemptRepository) Update(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error {
	if attempt == nil {
		return errors.New("campaign review preview attempt is nil")
	}
	now := time.Now().UTC()
	attempt.UpdatedAt = now
	result := r.getDB(ctx).Model(&models.CampaignReviewPreviewAttempt{}).
		Where("id = ?", attempt.ID).
		Updates(map[string]any{
			"input_snapshot":       attempt.InputSnapshot,
			"preparation":          attempt.Preparation,
			"preparation_state":    attempt.PreparationState,
			"review_state":         attempt.ReviewState,
			"final_result":         attempt.FinalResult,
			"final_explanation":    attempt.FinalExplanation,
			"total_points":         attempt.TotalPoints,
			"score_complete":       attempt.ScoreComplete,
			"criteria":             attempt.Criteria,
			"technical_error_code": attempt.TechnicalErrorCode,
			"delivery_state":       attempt.DeliveryState,
			"updated_at":           now,
		})
	if result.Error != nil {
		return fmt.Errorf("update campaign review preview attempt %d: %w", attempt.ID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: attempt %d", ErrCampaignReviewPreviewAttemptNotFound, attempt.ID)
	}
	return nil
}

// CampaignReviewNotificationRepository creates one durable delivery claim per
// campaign, notification kind and normalized recipient.
type CampaignReviewNotificationRepository interface {
	Claim(ctx context.Context, notification *models.CampaignReviewNotification) error
	ByRecipient(ctx context.Context, campaignID uint, notificationType, normalizedRecipient string) (*models.CampaignReviewNotification, error)
	Update(ctx context.Context, notification *models.CampaignReviewNotification) error
}

type campaignReviewNotificationRepository struct{ db *gorm.DB }

func NewCampaignReviewNotificationRepository(db *gorm.DB) CampaignReviewNotificationRepository {
	return &campaignReviewNotificationRepository{db: db}
}

func (r *campaignReviewNotificationRepository) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *campaignReviewNotificationRepository) Claim(ctx context.Context, notification *models.CampaignReviewNotification) error {
	if notification == nil {
		return errors.New("campaign review notification is nil")
	}
	if notification.CampaignID == 0 || strings.TrimSpace(notification.NotificationType) == "" || notification.Recipient == "" {
		return errors.New("campaign review notification is missing its campaign, type or normalized recipient")
	}
	if err := r.getDB(ctx).Create(notification).Error; err != nil {
		if isCampaignReviewDuplicateError(err) {
			return fmt.Errorf("%w: campaign %d, type %s", ErrCampaignReviewNotificationExists, notification.CampaignID, notification.NotificationType)
		}
		return fmt.Errorf("claim campaign review notification: %w", err)
	}
	return nil
}

func (r *campaignReviewNotificationRepository) ByRecipient(ctx context.Context, campaignID uint, notificationType, normalizedRecipient string) (*models.CampaignReviewNotification, error) {
	var notification models.CampaignReviewNotification
	err := r.getDB(ctx).
		Where("campaign_id = ? AND notification_type = ? AND recipient = ?", campaignID, notificationType, normalizedRecipient).
		First(&notification).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: campaign %d, type %s", ErrCampaignReviewNotificationNotFound, campaignID, notificationType)
	}
	if err != nil {
		return nil, fmt.Errorf("load campaign review notification: %w", err)
	}
	return &notification, nil
}

func (r *campaignReviewNotificationRepository) Update(ctx context.Context, notification *models.CampaignReviewNotification) error {
	if notification == nil {
		return errors.New("campaign review notification is nil")
	}
	now := time.Now().UTC()
	notification.UpdatedAt = now
	result := r.getDB(ctx).Model(&models.CampaignReviewNotification{}).
		Where("id = ?", notification.ID).
		Updates(map[string]any{
			"delivery_state": notification.DeliveryState,
			"error_code":     notification.ErrorCode,
			"attempted_at":   notification.AttemptedAt,
			"updated_at":     now,
		})
	if result.Error != nil {
		return fmt.Errorf("update campaign review notification %d: %w", notification.ID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: notification %d", ErrCampaignReviewNotificationNotFound, notification.ID)
	}
	return nil
}
