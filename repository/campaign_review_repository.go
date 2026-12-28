package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrCampaignReviewNotPending = errors.New("campaign is no longer waiting for approval")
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
	// LockForUpdate serializes review lifecycle changes inside an active repository transaction.
	LockForUpdate(ctx context.Context, campaignID uint) error
	// Create inserts the campaign's review row. A duplicate returns
	// ErrCampaignReviewAlreadyExists and leaves the existing row untouched.
	Create(ctx context.Context, review *models.CampaignReview) error
	// Update rewrites the mutable lifecycle and stage-outcome columns of the
	// campaign's existing row. It never changes the frozen input snapshot or
	// campaign identity. Once a row is approved or superseded, only an
	// idempotent write of the same state may change it; a stale pipeline write
	// returns models.ErrCampaignReviewClosed instead of reopening the decision.
	Update(ctx context.Context, review *models.CampaignReview) error
	// ByCampaignID returns the campaign's review row, or
	// ErrCampaignReviewNotFound when the campaign was never reviewed.
	ByCampaignID(ctx context.Context, campaignID uint) (*models.CampaignReview, error)
	// SummariesByCampaignIDs returns a summary per reviewed campaign. Campaigns
	// without a review row are simply absent from the map, so a missing review
	// can never be confused with an unclassified one.
	SummariesByCampaignIDs(ctx context.Context, campaignIDs []uint) (map[uint]models.CampaignReviewSummary, error)
	// ClaimApproval atomically assigns the single automatic-approval attempt.
	// It returns false when the review already has an approval state, which
	// makes a retried or competing dispatch a no-op instead of a second budget
	// transaction.
	ClaimApproval(ctx context.Context, campaignID uint, at time.Time) (bool, error)
	// FailApproval records a failed claimed approval and returns the review to
	// manual review. It only updates a processing review whose claim is still
	// in progress, so it cannot overwrite an administrator's terminal outcome.
	FailApproval(ctx context.Context, campaignID uint, at time.Time) (bool, error)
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

func (r *campaignReviewRepository) LockForUpdate(ctx context.Context, campaignID uint) error {
	tx, err := transactionForLock(ctx)
	if err != nil {
		return err
	}
	const query = "SELECT id FROM campaign_reviews WHERE campaign_id = ? FOR UPDATE"
	start := time.Now()
	err = tx.WithContext(ctx).Exec(query, campaignID).Error
	querylog.LogQuery("CampaignReview.LockForUpdate", time.Since(start), err, "", query)
	return err
}

func (r *campaignReviewRepository) Create(ctx context.Context, review *models.CampaignReview) error {
	if review == nil {
		return errors.New("campaign review is nil")
	}
	start := time.Now()
	// Campaign resolution takes the same campaign lock before superseding its review.
	// Keep the status check and insertion together even for a standalone caller.
	err := r.getDB(ctx).Transaction(func(tx *gorm.DB) error {
		var status models.CampaignStatus
		row := tx.Raw("SELECT status FROM campaigns WHERE id = ? FOR UPDATE", review.CampaignID).Row()
		if err := row.Scan(&status); err != nil {
			return err
		}
		if status != models.CampaignStatusWaitingForApproval {
			var exists bool
			if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM campaign_reviews WHERE campaign_id = ?)", review.CampaignID).Scan(&exists).Error; err != nil {
				return err
			}
			if exists {
				return ErrCampaignReviewAlreadyExists
			}
			return ErrCampaignReviewNotPending
		}
		return tx.Create(review).Error
	})
	querylog.LogQuery("CampaignReview.Create", time.Since(start), err, "", "")
	if err != nil {
		if isCampaignReviewDuplicateError(err) {
			return fmt.Errorf("%w: campaign %d", ErrCampaignReviewAlreadyExists, review.CampaignID)
		}
		return fmt.Errorf("create campaign review for campaign %d: %w", review.CampaignID, err)
	}
	return nil
}

func (r *campaignReviewRepository) ByCampaignID(ctx context.Context, campaignID uint) (*models.CampaignReview, error) {
	start := time.Now()
	var review models.CampaignReview
	err := r.getDB(ctx).Where("campaign_id = ?", campaignID).First(&review).Error
	querylog.LogQuery("CampaignReview.ByCampaignID", time.Since(start), err, "", "")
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
	// A terminal row is an administrator's or the automatic approver's final
	// decision. Only an idempotent write of the same terminal state may touch
	// it, so a pipeline update that was already in flight cannot reopen an
	// approved or superseded review.
	start := time.Now()
	query := r.getDB(ctx).Model(&models.CampaignReview{}).Where("campaign_id = ?", review.CampaignID)
	// Manual handoff (including crash recovery) can only be superseded by an administrator.
	switch review.Progress {
	case models.CampaignReviewProgressSuperseded:
		query = query.Where("progress IN ?", []models.CampaignReviewProgress{models.CampaignReviewProgressProcessing, models.CampaignReviewProgressManualReview, models.CampaignReviewProgressSuperseded})
	case models.CampaignReviewProgressApproved:
		query = query.Where("progress IN ?", []models.CampaignReviewProgress{models.CampaignReviewProgressProcessing, models.CampaignReviewProgressApproved})
	default:
		query = query.Where("progress = ?", models.CampaignReviewProgressProcessing)
	}
	result := query.Updates(campaignReviewUpdateValues(review, now))
	querylog.LogQuery("CampaignReview.Update", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return fmt.Errorf("update campaign review for campaign %d: %w", review.CampaignID, result.Error)
	}
	if result.RowsAffected == 0 {
		var current models.CampaignReview
		err := r.getDB(ctx).
			Select("progress").
			Where("campaign_id = ?", review.CampaignID).
			First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: campaign %d", ErrCampaignReviewNotFound, review.CampaignID)
		}
		if err != nil {
			return fmt.Errorf("read campaign review progress for campaign %d: %w", review.CampaignID, err)
		}
		return fmt.Errorf(
			"%w: campaign %d is %s, refusing %s update",
			models.ErrCampaignReviewClosed,
			review.CampaignID,
			current.Progress,
			review.Progress,
		)
	}
	return nil
}

// ClaimApproval performs a compare-and-set on the nullable approval state. Only
// a processing review with no prior claim can own the approval; every other
// state returns false without changing the row, so an approval retry cannot
// consume the reserved budget twice.
func (r *campaignReviewRepository) ClaimApproval(ctx context.Context, campaignID uint, at time.Time) (bool, error) {
	now := at.UTC()
	start := time.Now()
	result := r.getDB(ctx).
		Model(&models.CampaignReview{}).
		Where("campaign_id = ? AND progress = ? AND approval_progress IS NULL", campaignID, models.CampaignReviewProgressProcessing).
		Updates(map[string]any{
			"approval_progress": models.CampaignReviewApprovalInProgress,
			"updated_at":        now,
		})
	querylog.LogQuery("CampaignReview.ClaimApproval", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return false, fmt.Errorf("claim campaign review approval for campaign %d: %w", campaignID, result.Error)
	}
	return result.RowsAffected == 1, nil
}

// FailApproval reverses only the exact durable claim created by ClaimApproval.
// A competing administrator resolution changes progress away from processing,
// so this update affects no rows and the caller preserves that terminal state.
func (r *campaignReviewRepository) FailApproval(ctx context.Context, campaignID uint, at time.Time) (bool, error) {
	now := at.UTC()
	start := time.Now()
	result := r.getDB(ctx).
		Model(&models.CampaignReview{}).
		Where(
			"campaign_id = ? AND progress = ? AND approval_progress = ?",
			campaignID,
			models.CampaignReviewProgressProcessing,
			models.CampaignReviewApprovalInProgress,
		).
		Updates(map[string]any{
			"progress":          models.CampaignReviewProgressManualReview,
			"approval_progress": models.CampaignReviewApprovalFailed,
			"current_stage":     nil,
			"completed_at":      now,
			"updated_at":        now,
		})
	querylog.LogQuery("CampaignReview.FailApproval", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return false, fmt.Errorf("fail campaign review approval for campaign %d: %w", campaignID, result.Error)
	}
	return result.RowsAffected == 1, nil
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
	start := time.Now()
	err := r.getDB(ctx).
		Model(&models.CampaignReview{}).
		Select("campaign_id, progress, approval_progress, final_result, total_points, score_complete, algorithmic_decision, ai_decision, updated_at").
		Where("campaign_id IN ?", campaignIDs).
		Find(&rows).Error
	querylog.LogQuery("CampaignReview.SummariesByCampaignIDs", time.Since(start), err, "", "")
	if err != nil {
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
		"approval_progress":              campaignReviewApprovalValue(review.ApprovalProgress),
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

func campaignReviewApprovalValue(progress *models.CampaignReviewApprovalProgress) any {
	if progress == nil {
		return nil
	}
	return progress.String()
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
	ErrCampaignReviewPreviewAttemptNotFound   = errors.New("campaign review preview attempt not found")
	ErrCampaignReviewPreviewAttemptExists     = errors.New("campaign review preview attempt already exists")
	ErrCampaignReviewPreviewAttemptTransition = errors.New("campaign review preview attempt transition is not allowed")
	ErrCampaignReviewNotificationNotFound     = errors.New("campaign review notification not found")
	ErrCampaignReviewNotificationExists       = errors.New("campaign review notification already exists")
)

// CampaignReviewPreviewAttemptRepository claims preview idempotency keys and
// stores preparation, review and delivery state independently of the regular
// campaign review row.
//
// CompletePreparation, ClaimReview, CompleteReview, ClaimDelivery and
// RecordDelivery are guarded transitions. Each one updates only mutable
// columns and only from the state its owner is allowed to leave, so a
// concurrent worker cannot overwrite another attempt's preparation, review or
// delivery outcome. Stable identity columns (campaign, customer, key,
// fingerprint and recipient) are never rewritten after Claim.
type CampaignReviewPreviewAttemptRepository interface {
	Claim(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error
	ByIdempotencyKey(ctx context.Context, customerID uint, key string) (*models.CampaignReviewPreviewAttempt, error)
	Update(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error
	CompletePreparation(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error
	FailPreparation(ctx context.Context, attemptID uint64, technicalErrorCode string) error
	ClaimReview(ctx context.Context, attemptID uint64) error
	CompleteReview(ctx context.Context, attempt *models.CampaignReviewPreviewAttempt) error
	FailReview(ctx context.Context, attemptID uint64, technicalErrorCode string) error
	InvalidateReview(ctx context.Context, attemptID uint64, technicalErrorCode string) error
	ClaimDelivery(ctx context.Context, attemptID uint64) error
	RecordDelivery(
		ctx context.Context,
		attemptID uint64,
		state models.CampaignReviewPreviewDeliveryState,
		technicalErrorCode string,
	) error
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
	start := time.Now()
	err := r.getDB(ctx).Create(attempt).Error
	querylog.LogQuery("CampaignReviewPreviewAttempt.Claim", time.Since(start), err, "", "")
	if err != nil {
		if isCampaignReviewDuplicateError(err) {
			return fmt.Errorf("%w: customer %d", ErrCampaignReviewPreviewAttemptExists, attempt.CustomerID)
		}
		return fmt.Errorf("claim campaign review preview attempt for customer %d: %w", attempt.CustomerID, err)
	}
	return nil
}

func (r *campaignReviewPreviewAttemptRepository) ByIdempotencyKey(ctx context.Context, customerID uint, key string) (*models.CampaignReviewPreviewAttempt, error) {
	start := time.Now()
	var attempt models.CampaignReviewPreviewAttempt
	err := r.getDB(ctx).Where("customer_id = ? AND idempotency_key = ?", customerID, key).First(&attempt).Error
	querylog.LogQuery("CampaignReviewPreviewAttempt.ByIdempotencyKey", time.Since(start), err, "", "")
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
	start := time.Now()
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
	querylog.LogQuery("CampaignReviewPreviewAttempt.Update", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return fmt.Errorf("update campaign review preview attempt %d: %w", attempt.ID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: attempt %d", ErrCampaignReviewPreviewAttemptNotFound, attempt.ID)
	}
	return nil
}

// CompletePreparation persists the rendered preview facts but only while the
// claimed attempt is still waiting for preparation. Stable identity columns are
// intentionally absent from the update map.
func (r *campaignReviewPreviewAttemptRepository) CompletePreparation(
	ctx context.Context,
	attempt *models.CampaignReviewPreviewAttempt,
) error {
	if attempt == nil {
		return errors.New("campaign review preview attempt is nil")
	}
	if attempt.PreparationState != models.CampaignReviewPreviewPreparationCompleted {
		return fmt.Errorf("%w: attempt %d must be completed", ErrCampaignReviewPreviewAttemptTransition, attempt.ID)
	}
	start := time.Now()
	err := r.applyTransition(ctx, attempt.ID,
		map[string]any{
			"preparation_state": models.CampaignReviewPreviewPreparationPending,
			"review_state":      models.CampaignReviewPreviewReviewPending,
		},
		map[string]any{
			"preparation":          attempt.Preparation,
			"preparation_state":    models.CampaignReviewPreviewPreparationCompleted,
			"technical_error_code": nil,
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.CompletePreparation", time.Since(start), err, "", "")
	return err
}

// FailPreparation closes a claimed attempt whose link allocation or rendering
// failed before a reviewer ran. The failure is recorded on the detached
// context by the caller so a canceled request still leaves a terminal attempt.
func (r *campaignReviewPreviewAttemptRepository) FailPreparation(
	ctx context.Context,
	attemptID uint64,
	technicalErrorCode string,
) error {
	start := time.Now()
	err := r.applyTransition(ctx, attemptID,
		map[string]any{
			"preparation_state": models.CampaignReviewPreviewPreparationPending,
		},
		map[string]any{
			"preparation_state":    models.CampaignReviewPreviewPreparationFailed,
			"technical_error_code": previewErrorCode(technicalErrorCode),
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.FailPreparation", time.Since(start), err, "", "")
	return err
}

// ClaimReview transfers review ownership to the one caller that completed
// preparation. A second caller cannot start a provider call for the same
// attempt.
func (r *campaignReviewPreviewAttemptRepository) ClaimReview(ctx context.Context, attemptID uint64) error {
	start := time.Now()
	err := r.applyTransition(ctx, attemptID,
		map[string]any{
			"preparation_state": models.CampaignReviewPreviewPreparationCompleted,
			"review_state":      models.CampaignReviewPreviewReviewPending,
		},
		map[string]any{
			"review_state": models.CampaignReviewPreviewReviewProcessing,
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.ClaimReview", time.Since(start), err, "", "")
	return err
}

// CompleteReview stores the authoritative review result while the caller still
// owns the processing claim.
func (r *campaignReviewPreviewAttemptRepository) CompleteReview(
	ctx context.Context,
	attempt *models.CampaignReviewPreviewAttempt,
) error {
	if attempt == nil {
		return errors.New("campaign review preview attempt is nil")
	}
	if attempt.ReviewState != models.CampaignReviewPreviewReviewCompleted {
		return fmt.Errorf("%w: attempt %d must be completed", ErrCampaignReviewPreviewAttemptTransition, attempt.ID)
	}
	start := time.Now()
	err := r.applyTransition(ctx, attempt.ID,
		map[string]any{
			"review_state": models.CampaignReviewPreviewReviewProcessing,
		},
		map[string]any{
			"input_snapshot":       attempt.InputSnapshot,
			"review_state":         models.CampaignReviewPreviewReviewCompleted,
			"final_result":         attempt.FinalResult,
			"final_explanation":    attempt.FinalExplanation,
			"total_points":         attempt.TotalPoints,
			"score_complete":       attempt.ScoreComplete,
			"criteria":             attempt.Criteria,
			"technical_error_code": attempt.TechnicalErrorCode,
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.CompleteReview", time.Since(start), err, "", "")
	return err
}

// FailReview closes a processing claim without producing a final result. A
// failed review never authorizes delivery.
func (r *campaignReviewPreviewAttemptRepository) FailReview(
	ctx context.Context,
	attemptID uint64,
	technicalErrorCode string,
) error {
	start := time.Now()
	err := r.applyTransition(ctx, attemptID,
		map[string]any{
			"review_state": models.CampaignReviewPreviewReviewProcessing,
		},
		map[string]any{
			"review_state":         models.CampaignReviewPreviewReviewFailed,
			"technical_error_code": previewErrorCode(technicalErrorCode),
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.FailReview", time.Since(start), err, "", "")
	return err
}

// InvalidateReview closes a completed approval when its campaign inputs changed
// before delivery. The stored review result remains available for diagnosis,
// while the failed state prevents a retry from treating it as sendable.
func (r *campaignReviewPreviewAttemptRepository) InvalidateReview(
	ctx context.Context,
	attemptID uint64,
	technicalErrorCode string,
) error {
	start := time.Now()
	err := r.applyTransition(ctx, attemptID,
		map[string]any{
			"preparation_state": models.CampaignReviewPreviewPreparationCompleted,
			"review_state":      models.CampaignReviewPreviewReviewCompleted,
			"delivery_state":    models.CampaignReviewPreviewDeliveryNotStarted,
		},
		map[string]any{
			"review_state":         models.CampaignReviewPreviewReviewFailed,
			"technical_error_code": previewErrorCode(technicalErrorCode),
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.InvalidateReview", time.Since(start), err, "", "")
	return err
}

// ClaimDelivery is the single-use delivery gate. It requires a completed,
// approved review and an unclaimed delivery, so a duplicate request or a
// suspicious review can never reach a provider.
func (r *campaignReviewPreviewAttemptRepository) ClaimDelivery(ctx context.Context, attemptID uint64) error {
	start := time.Now()
	err := r.applyTransition(ctx, attemptID,
		map[string]any{
			"preparation_state": models.CampaignReviewPreviewPreparationCompleted,
			"review_state":      models.CampaignReviewPreviewReviewCompleted,
			"final_result":      models.CampaignReviewFinalResultApproved,
			"score_complete":    true,
			"delivery_state":    models.CampaignReviewPreviewDeliveryNotStarted,
		},
		map[string]any{
			"delivery_state": models.CampaignReviewPreviewDeliveryClaimed,
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.ClaimDelivery", time.Since(start), err, "", "")
	return err
}

// RecordDelivery stores the post-provider outcome. Only the caller holding the
// claimed delivery may record it, and an uncertain outcome is never retried.
func (r *campaignReviewPreviewAttemptRepository) RecordDelivery(
	ctx context.Context,
	attemptID uint64,
	state models.CampaignReviewPreviewDeliveryState,
	technicalErrorCode string,
) error {
	switch state {
	case models.CampaignReviewPreviewDeliveryAccepted,
		models.CampaignReviewPreviewDeliveryFailed,
		models.CampaignReviewPreviewDeliveryUncertain:
	default:
		return fmt.Errorf("%w: invalid delivery result %q", ErrCampaignReviewPreviewAttemptTransition, state)
	}
	start := time.Now()
	err := r.applyTransition(ctx, attemptID,
		map[string]any{
			"delivery_state": models.CampaignReviewPreviewDeliveryClaimed,
		},
		map[string]any{
			"delivery_state":       state,
			"technical_error_code": previewErrorCode(technicalErrorCode),
		},
	)
	querylog.LogQuery("CampaignReviewPreviewAttempt.RecordDelivery", time.Since(start), err, "", "")
	return err
}

func (r *campaignReviewPreviewAttemptRepository) applyTransition(
	ctx context.Context,
	attemptID uint64,
	required map[string]any,
	updates map[string]any,
) error {
	if attemptID == 0 {
		return fmt.Errorf("%w: attempt id is required", ErrCampaignReviewPreviewAttemptTransition)
	}
	query := r.getDB(ctx).Model(&models.CampaignReviewPreviewAttempt{}).Where("id = ?", attemptID)
	for column, value := range required {
		query = query.Where(column+" = ?", value)
	}
	if updates == nil {
		updates = map[string]any{}
	}
	updates["updated_at"] = time.Now().UTC()
	result := query.Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("apply campaign review preview transition for attempt %d: %w", attemptID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: attempt %d", ErrCampaignReviewPreviewAttemptTransition, attemptID)
	}
	return nil
}

func previewErrorCode(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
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
	start := time.Now()
	err := r.getDB(ctx).Create(notification).Error
	querylog.LogQuery("CampaignReviewNotification.Claim", time.Since(start), err, "", "")
	if err != nil {
		if isCampaignReviewDuplicateError(err) {
			return fmt.Errorf("%w: campaign %d, type %s", ErrCampaignReviewNotificationExists, notification.CampaignID, notification.NotificationType)
		}
		return fmt.Errorf("claim campaign review notification: %w", err)
	}
	return nil
}

func (r *campaignReviewNotificationRepository) ByRecipient(ctx context.Context, campaignID uint, notificationType, normalizedRecipient string) (*models.CampaignReviewNotification, error) {
	start := time.Now()
	var notification models.CampaignReviewNotification
	err := r.getDB(ctx).
		Where("campaign_id = ? AND notification_type = ? AND recipient = ?", campaignID, notificationType, normalizedRecipient).
		First(&notification).Error
	querylog.LogQuery("CampaignReviewNotification.ByRecipient", time.Since(start), err, "", "")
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
	start := time.Now()
	result := r.getDB(ctx).Model(&models.CampaignReviewNotification{}).
		Where("id = ?", notification.ID).
		Updates(map[string]any{
			"delivery_state": notification.DeliveryState,
			"error_code":     notification.ErrorCode,
			"attempted_at":   notification.AttemptedAt,
			"updated_at":     now,
		})
	querylog.LogQuery("CampaignReviewNotification.Update", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return fmt.Errorf("update campaign review notification %d: %w", notification.ID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: notification %d", ErrCampaignReviewNotificationNotFound, notification.ID)
	}
	return nil
}
