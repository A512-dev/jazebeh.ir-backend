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

// ShortLinkClickRepositoryImpl implements ShortLinkClickRepository
type ShortLinkClickRepositoryImpl struct {
	*BaseRepository[models.ShortLinkClick, any]
}

// StoreBufferedClicks atomically stores idempotent local events and updates
// campaign counters. Inputs are copied because GORM populates inserted IDs.
func (r *ShortLinkClickRepositoryImpl) StoreBufferedClicks(ctx context.Context, clicks []*models.ShortLinkClick) (err error) {
	if len(clicks) == 0 {
		return nil
	}
	rows := make([]*models.ShortLinkClick, 0, len(clicks))
	ids := make([]string, 0, len(clicks))
	for _, click := range clicks {
		if click == nil || click.EventUUID == nil {
			return errors.New("buffered click missing event UUID")
		}
		copy := *click
		copy.ID = 0
		rows = append(rows, &copy)
		ids = append(ids, click.EventUUID.String())
	}
	start := time.Now()
	defer func() { querylog.LogQuery("ShortLinkClick.StoreBufferedClicks", time.Since(start), err, "", "") }()
	return WithTransaction(ctx, r.DB, func(txCtx context.Context) error {
		db := r.getDB(txCtx).WithContext(txCtx)
		lockStart := time.Now()
		lockErr := waitClickRateBatch(db)
		querylog.LogQuery("ShortLinkClick.WaitClickRateBatch", time.Since(lockStart), lockErr, "", "")
		if lockErr != nil {
			return lockErr
		}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 500).Error; err != nil {
			return err
		}
		return materializeClicks(db, "clk.event_uuid IN ?", ids)
	})
}

func NewShortLinkClickRepository(db *gorm.DB) ShortLinkClickRepository {
	return &ShortLinkClickRepositoryImpl{BaseRepository: NewBaseRepository[models.ShortLinkClick, any](db)}
}

func (r *ShortLinkClickRepositoryImpl) ByID(ctx context.Context, id uint) (*models.ShortLinkClick, error) {
	db := r.getDB(ctx)
	var row models.ShortLinkClick
	if err := db.Last(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// ByFilter: since no filter is defined, return with order/limit/offset only
func (r *ShortLinkClickRepositoryImpl) ByFilter(
	ctx context.Context,
	_ any,
	orderBy string,
	limit, offset int,
) ([]*models.ShortLinkClick, error) {
	db := r.getDB(ctx)
	query := db.Model(&models.ShortLinkClick{})
	if orderBy != "" {
		query = query.Order(orderBy)
	}
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}
	var rows []*models.ShortLinkClick
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *ShortLinkClickRepositoryImpl) Count(ctx context.Context, _ any) (int64, error) {
	db := r.getDB(ctx)
	var count int64
	if err := db.Model(&models.ShortLinkClick{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *ShortLinkClickRepositoryImpl) Exists(ctx context.Context, filter any) (bool, error) {
	c, err := r.Count(ctx, filter)
	if err != nil {
		return false, err
	}
	return c > 0, nil
}

func (r *ShortLinkClickRepositoryImpl) DistinctShortLinkUIDsByCampaignID(ctx context.Context, campaignID uint) ([]string, error) {
	db := excludeAutomatedClickTraffic(r.getDB(ctx))
	var uids []string
	start := time.Now()
	err := db.Model(&models.ShortLinkClick{}).
		Where("campaign_id = ? AND uid IS NOT NULL AND uid != ''", campaignID).
		Distinct("uid").
		Pluck("uid", &uids).Error
	querylog.LogQuery("ShortLinkClick.DistinctShortLinkUIDsByCampaignID", time.Since(start), err, "", "")
	return uids, err
}

func (r *ShortLinkClickRepositoryImpl) DistinctShortLinkUIDsByCampaignIDs(
	ctx context.Context,
	campaignIDs []uint,
) (map[uint][]string, error) {
	result := make(map[uint][]string)
	if len(campaignIDs) == 0 {
		return result, nil
	}

	type row struct {
		CampaignID uint   `gorm:"column:campaign_id"`
		UID        string `gorm:"column:uid"`
	}
	var rows []row
	db := excludeAutomatedClickTraffic(r.getDB(ctx))
	start := time.Now()
	err := db.Model(&models.ShortLinkClick{}).
		Select("campaign_id, uid").
		Where("campaign_id IN ? AND uid IS NOT NULL AND uid != ''", campaignIDs).
		Distinct().
		Scan(&rows).Error
	querylog.LogQuery("ShortLinkClick.DistinctShortLinkUIDsByCampaignIDs", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}

	for _, row := range rows {
		result[row.CampaignID] = append(result[row.CampaignID], row.UID)
	}
	return result, nil
}
