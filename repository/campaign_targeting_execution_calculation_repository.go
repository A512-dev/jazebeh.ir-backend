package repository

import (
	"context"
	"errors"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrCampaignTargetingExecutionCalculationStateConflict = errors.New("execution audience calculation state changed")

type CampaignTargetingExecutionCalculationRepository interface {
	Save(context.Context, *models.CampaignTargetingExecutionCalculation) error
	ByID(context.Context, int64) (*models.CampaignTargetingExecutionCalculation, error)
	LatestByCampaignID(context.Context, uint) (*models.CampaignTargetingExecutionCalculation, error)
	LatestByInput(context.Context, uint, string, int64) (*models.CampaignTargetingExecutionCalculation, error)
	ActiveByCampaignID(context.Context, uint) (*models.CampaignTargetingExecutionCalculation, error)
	ReadyByInput(context.Context, uint, string, int64) (*models.CampaignTargetingExecutionCalculation, error)
	Members(context.Context, int64) ([]models.CampaignTargetingExecutionCalculationMember, error)
	ClaimPending(context.Context, int, time.Time, time.Time) ([]*models.CampaignTargetingExecutionCalculation, error)
	Complete(context.Context, int64, time.Time, string, []models.CampaignTargetingExecutionCalculationMember, time.Time) error
	Finish(context.Context, int64, time.Time, models.CampaignTargetingExecutionCalculationStatus, string, string, time.Time) error
	Supersede(context.Context, int64, time.Time) error
	ReadyForUpdate(context.Context, int64) (*models.CampaignTargetingExecutionCalculation, error)
	MarkCommitted(context.Context, int64, uint, time.Time) error
}

type CampaignTargetingExecutionCalculationRepositoryImpl struct{ db *gorm.DB }

func NewCampaignTargetingExecutionCalculationRepository(db *gorm.DB) CampaignTargetingExecutionCalculationRepository {
	return &CampaignTargetingExecutionCalculationRepositoryImpl{db: db}
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) Save(
	ctx context.Context,
	row *models.CampaignTargetingExecutionCalculation,
) error {
	start := time.Now()
	err := r.getDB(ctx).Create(row).Error
	querylog.LogQuery("CampaignTargetingExecutionCalculation.Save", time.Since(start), err, "", "")
	return err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) ByID(
	ctx context.Context,
	id int64,
) (*models.CampaignTargetingExecutionCalculation, error) {
	start := time.Now()
	var row models.CampaignTargetingExecutionCalculation
	err := r.getDB(ctx).First(&row, id).Error
	querylog.LogQuery("CampaignTargetingExecutionCalculation.ByID", time.Since(start), err, "", "")
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) LatestByCampaignID(
	ctx context.Context,
	campaignID uint,
) (*models.CampaignTargetingExecutionCalculation, error) {
	start := time.Now()
	row, err := r.latest(ctx, "campaign_id = ?", campaignID)
	querylog.LogQuery("CampaignTargetingExecutionCalculation.LatestByCampaignID", time.Since(start), err, "", "")
	return row, err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) LatestByInput(
	ctx context.Context,
	campaignID uint,
	hash string,
	requested int64,
) (*models.CampaignTargetingExecutionCalculation, error) {
	start := time.Now()
	row, err := r.latest(ctx, "campaign_id = ? AND selection_input_hash = ? AND requested_audience_count = ?", campaignID, hash, requested)
	querylog.LogQuery("CampaignTargetingExecutionCalculation.LatestByInput", time.Since(start), err, "", "")
	return row, err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) ActiveByCampaignID(
	ctx context.Context,
	campaignID uint,
) (*models.CampaignTargetingExecutionCalculation, error) {
	start := time.Now()
	row, err := r.latest(ctx, "campaign_id = ? AND status = ?", campaignID, models.CampaignTargetingExecutionCalculationPending)
	querylog.LogQuery("CampaignTargetingExecutionCalculation.ActiveByCampaignID", time.Since(start), err, "", "")
	return row, err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) latest(
	ctx context.Context,
	query string,
	args ...any,
) (*models.CampaignTargetingExecutionCalculation, error) {
	var row models.CampaignTargetingExecutionCalculation
	err := r.getDB(ctx).Where(query, args...).Order("created_at DESC, id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) ReadyByInput(
	ctx context.Context,
	campaignID uint,
	hash string,
	requested int64,
) (*models.CampaignTargetingExecutionCalculation, error) {
	start := time.Now()
	row, err := r.latest(
		ctx,
		"campaign_id = ? AND selection_input_hash = ? AND requested_audience_count = ? AND status = ?",
		campaignID,
		hash,
		requested,
		models.CampaignTargetingExecutionCalculationReady,
	)
	querylog.LogQuery("CampaignTargetingExecutionCalculation.ReadyByInput", time.Since(start), err, "", "")
	return row, err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) Members(
	ctx context.Context,
	id int64,
) ([]models.CampaignTargetingExecutionCalculationMember, error) {
	if _, err := transactionForLock(ctx); err != nil {
		return nil, err
	}
	start := time.Now()
	var rows []models.CampaignTargetingExecutionCalculationMember
	err := r.getDB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("calculation_id = ?", id).
		Order("selection_order ASC").
		Find(&rows).
		Error
	querylog.LogQuery("CampaignTargetingExecutionCalculation.Members", time.Since(start), err, "", "")
	return rows, err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) ClaimPending(
	ctx context.Context,
	limit int,
	staleBefore, at time.Time,
) ([]*models.CampaignTargetingExecutionCalculation, error) {
	if limit <= 0 {
		limit = 1
	}
	var rows []*models.CampaignTargetingExecutionCalculation
	q := `WITH claimable AS (SELECT id FROM campaign_targeting_execution_calculations WHERE status = ? AND (started_at IS NULL OR started_at < ?) ORDER BY created_at ASC, id ASC FOR UPDATE SKIP LOCKED LIMIT ?) UPDATE campaign_targeting_execution_calculations AS c SET started_at = ? FROM claimable WHERE c.id = claimable.id RETURNING c.*`
	start := time.Now()
	err := r.getDB(ctx).Raw(q, models.CampaignTargetingExecutionCalculationPending, staleBefore, limit, at).Scan(&rows).Error
	querylog.LogQuery("CampaignTargetingExecutionCalculation.ClaimPending", time.Since(start), err, "", q)
	return rows, err
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) Complete(
	ctx context.Context,
	id int64,
	lease time.Time,
	fingerprint string,
	members []models.CampaignTargetingExecutionCalculationMember,
	at time.Time,
) error {
	if _, err := transactionForLock(ctx); err != nil {
		return err
	}
	if len(fingerprint) != 64 || len(members) == 0 {
		return ErrCampaignTargetingExecutionCalculationStateConflict
	}
	db := r.getDB(ctx)
	seen := make(map[int64]struct{}, len(members))
	for i := range members {
		if members[i].SelectionOrder != int64(i) || members[i].AudienceID <= 0 || members[i].AssignedTagID == 0 {
			return ErrCampaignTargetingExecutionCalculationStateConflict
		}
		if _, duplicate := seen[members[i].AudienceID]; duplicate {
			return ErrCampaignTargetingExecutionCalculationStateConflict
		}
		seen[members[i].AudienceID] = struct{}{}
		members[i].CalculationID = id
	}
	start := time.Now()
	result := db.Model(&models.CampaignTargetingExecutionCalculation{}).
		Where("id = ? AND status = ? AND started_at = ? AND requested_audience_count = ?", id, models.CampaignTargetingExecutionCalculationPending, lease, int64(len(members))).
		Updates(map[string]any{"status": models.CampaignTargetingExecutionCalculationReady, "allocation_fingerprint": fingerprint, "finished_at": at, "error_code": nil, "error_message": nil})
	querylog.LogQuery("CampaignTargetingExecutionCalculation.Complete", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrCampaignTargetingExecutionCalculationStateConflict
	}
	return db.CreateInBatches(&members, 1000).Error
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) Finish(
	ctx context.Context,
	id int64,
	lease time.Time,
	status models.CampaignTargetingExecutionCalculationStatus,
	code, message string,
	at time.Time,
) error {
	if status != models.CampaignTargetingExecutionCalculationFailed && status != models.CampaignTargetingExecutionCalculationStale {
		return ErrCampaignTargetingExecutionCalculationStateConflict
	}
	start := time.Now()
	result := r.getDB(ctx).
		Model(&models.CampaignTargetingExecutionCalculation{}).
		Where("id = ? AND status = ? AND started_at = ?", id, models.CampaignTargetingExecutionCalculationPending, lease).
		Updates(map[string]any{"status": status, "finished_at": at, "error_code": code, "error_message": message})
	querylog.LogQuery("CampaignTargetingExecutionCalculation.Finish", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrCampaignTargetingExecutionCalculationStateConflict
	}
	return nil
}
func (r *CampaignTargetingExecutionCalculationRepositoryImpl) Supersede(ctx context.Context, id int64, at time.Time) error {
	start := time.Now()
	result := r.getDB(ctx).
		Model(&models.CampaignTargetingExecutionCalculation{}).
		Where("id = ? AND status = ?", id, models.CampaignTargetingExecutionCalculationPending).
		Updates(map[string]any{"status": models.CampaignTargetingExecutionCalculationStale, "finished_at": at, "error_code": "SUPERSEDED", "error_message": "Campaign inputs changed"})
	querylog.LogQuery("CampaignTargetingExecutionCalculation.Supersede", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrCampaignTargetingExecutionCalculationStateConflict
	}
	return nil
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) ReadyForUpdate(
	ctx context.Context,
	id int64,
) (*models.CampaignTargetingExecutionCalculation, error) {
	if _, err := transactionForLock(ctx); err != nil {
		return nil, err
	}
	start := time.Now()
	var row models.CampaignTargetingExecutionCalculation
	err := r.getDB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND status = ?", id, models.CampaignTargetingExecutionCalculationReady).
		First(&row).
		Error
	querylog.LogQuery("CampaignTargetingExecutionCalculation.ReadyForUpdate", time.Since(start), err, "", "")
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *CampaignTargetingExecutionCalculationRepositoryImpl) MarkCommitted(
	ctx context.Context,
	id int64,
	campaignID uint,
	at time.Time,
) error {
	if _, err := transactionForLock(ctx); err != nil {
		return err
	}
	start := time.Now()
	result := r.getDB(ctx).
		Model(&models.CampaignTargetingExecutionCalculation{}).
		Where("id = ? AND campaign_id = ? AND status = ?", id, campaignID, models.CampaignTargetingExecutionCalculationReady).
		Updates(map[string]any{"status": models.CampaignTargetingExecutionCalculationCommitted, "committed_at": at})
	querylog.LogQuery("CampaignTargetingExecutionCalculation.MarkCommitted", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrCampaignTargetingExecutionCalculationStateConflict
	}
	return nil
}
