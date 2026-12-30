package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
)

// SentSMSRepositoryImpl implements SentSMSRepository
type SentSMSRepositoryImpl struct {
	*BaseRepository[models.SentSMS, models.SentSMSFilter]
}

func NewSentSMSRepository(db *gorm.DB) SentSMSRepository {
	return &SentSMSRepositoryImpl{BaseRepository: NewBaseRepository[models.SentSMS, models.SentSMSFilter](db)}
}

func (r *SentSMSRepositoryImpl) ByID(ctx context.Context, id uint) (*models.SentSMS, error) {
	db := r.getDB(ctx)
	var row models.SentSMS
	start := time.Now()
	err := db.Last(&row, id).Error
	querylog.LogQuery("SentSMS.ByID", time.Since(start), err, "", "")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *SentSMSRepositoryImpl) ListByProcessedCampaign(
	ctx context.Context,
	processedCampaignID uint,
	limit, offset int,
) ([]*models.SentSMS, error) {
	filter := models.SentSMSFilter{ProcessedCampaignID: &processedCampaignID}
	return r.ByFilter(ctx, filter, "id ASC", limit, offset)
}

func (r *SentSMSRepositoryImpl) ListByTrackingIDs(
	ctx context.Context,
	processedCampaignID uint,
	trackingIDs []string,
) ([]*models.SentSMS, error) {
	if len(trackingIDs) == 0 {
		return []*models.SentSMS{}, nil
	}
	rows := make([]*models.SentSMS, 0, len(trackingIDs))
	start := time.Now()
	err := r.getDB(ctx).
		Where("processed_campaign_id = ? AND tracking_id IN ?", processedCampaignID, trackingIDs).
		Order("id ASC").
		Find(&rows).Error
	querylog.LogQuery("SentSMS.ListByTrackingIDs", time.Since(start), err, "", "")
	return rows, err
}

func (r *SentSMSRepositoryImpl) applyFilter(db *gorm.DB, f models.SentSMSFilter) *gorm.DB {
	if f.ID != nil {
		db = db.Where("id = ?", *f.ID)
	}
	if f.ProcessedCampaignID != nil {
		db = db.Where("processed_campaign_id = ?", *f.ProcessedCampaignID)
	}
	if f.PhoneNumber != nil {
		db = db.Where("phone_number = ?", *f.PhoneNumber)
	}
	if f.Status != nil {
		db = db.Where("status = ?", *f.Status)
	}
	if f.CreatedAfter != nil {
		db = db.Where("created_at >= ?", *f.CreatedAfter)
	}
	if f.CreatedBefore != nil {
		db = db.Where("created_at < ?", *f.CreatedBefore)
	}
	return db
}

func (r *SentSMSRepositoryImpl) ByFilter(
	ctx context.Context,
	filter models.SentSMSFilter,
	orderBy string,
	limit, offset int,
) ([]*models.SentSMS, error) {
	db := r.getDB(ctx)
	query := r.applyFilter(db.Model(&models.SentSMS{}), filter)
	if orderBy != "" {
		query = query.Order(orderBy)
	}
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}
	var rows []*models.SentSMS
	start := time.Now()
	err := query.Find(&rows).Error
	querylog.LogQuery("SentSMS.ByFilter", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *SentSMSRepositoryImpl) Count(ctx context.Context, filter models.SentSMSFilter) (int64, error) {
	db := r.getDB(ctx)
	query := r.applyFilter(db.Model(&models.SentSMS{}), filter)
	var count int64
	start := time.Now()
	err := query.Count(&count).Error
	querylog.LogQuery("SentSMS.Count", time.Since(start), err, "", "")
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (r *SentSMSRepositoryImpl) Exists(ctx context.Context, filter models.SentSMSFilter) (bool, error) {
	c, err := r.Count(ctx, filter)
	if err != nil {
		return false, err
	}
	return c > 0, nil
}

func (r *SentSMSRepositoryImpl) UpdateProviderFieldsByTrackingIDs(ctx context.Context, updates []SentSMSProviderUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	db, shouldCommit, err := r.getDBForWrite(ctx)
	if err != nil {
		return err
	}
	if shouldCommit {
		defer func() {
			if err != nil {
				db.Rollback()
			} else {
				db.Commit()
			}
		}()
	}
	// Repeated tracking IDs can represent successive partial updates, including
	// overlapping scoped and unscoped writes. Keep the original ordered path.
	seen := make(map[string]struct{}, len(updates))
	for _, update := range updates {
		if _, exists := seen[update.TrackingID]; exists {
			return updateSMSProviderFieldsInOrder(db, updates)
		}
		seen[update.TrackingID] = struct{}{}
	}
	const batchSize = 1000
	for start := 0; start < len(updates); start += batchSize {
		batch := updates[start:min(start+batchSize, len(updates))]
		payload, marshalErr := json.Marshal(batch)
		if marshalErr != nil {
			return marshalErr
		}
		queryStart := time.Now()
		batchErr := db.Exec(updateSMSProviderFieldsBatchSQL, db.NowFunc(), string(payload)).Error
		querylog.LogQuery("SentSMS.UpdateProviderFieldsBatch", time.Since(queryStart), batchErr, "", updateSMSProviderFieldsBatchSQL)
		if batchErr != nil {
			return batchErr
		}
	}
	return nil
}

// Nil response fields clear their columns. Nil optional fields retain the
// existing value. Scope is optional, as in the original per-record update.
const updateSMSProviderFieldsBatchSQL = `
UPDATE sent_sms AS s
SET server_id = v."ServerID",
    error_code = v."ErrorCode",
    description = v."Description",
    provider = COALESCE(v."Provider", s.provider),
    provider_customer_id = COALESCE(v."ProviderCustomerID", s.provider_customer_id),
    status = COALESCE(v."Status"::sent_sms_status, s.status),
    parts_delivered = COALESCE(v."PartsDelivered", s.parts_delivered),
    updated_at = ?
FROM jsonb_to_recordset(?::jsonb) AS v(
    "ProcessedCampaignID" bigint, "TrackingID" text, "Provider" text,
    "ProviderCustomerID" bigint, "ServerID" text, "ErrorCode" text,
    "Description" text, "Status" text, "PartsDelivered" integer
)
WHERE s.tracking_id = v."TrackingID"
  AND (v."ProcessedCampaignID" IS NULL OR s.processed_campaign_id = v."ProcessedCampaignID")
`

func updateSMSProviderFieldsInOrder(db *gorm.DB, updates []SentSMSProviderUpdate) error {
	for _, u := range updates {
		m := map[string]any{
			"server_id":   u.ServerID,
			"error_code":  u.ErrorCode,
			"description": u.Description,
		}
		if u.Provider != nil {
			m["provider"] = *u.Provider
		}
		if u.ProviderCustomerID != nil {
			m["provider_customer_id"] = *u.ProviderCustomerID
		}
		if u.Status != nil {
			m["status"] = *u.Status
		}
		if u.PartsDelivered != nil {
			m["parts_delivered"] = *u.PartsDelivered
		}
		query := db.Model(&models.SentSMS{}).Where("tracking_id = ?", u.TrackingID)
		if u.ProcessedCampaignID != nil {
			query = query.Where("processed_campaign_id = ?", *u.ProcessedCampaignID)
		}
		start := time.Now()
		e := query.Updates(m).Error
		querylog.LogQuery("SentSMS.UpdateProviderFieldsInOrder", time.Since(start), e, "", "")
		if e != nil {
			return e
		}
	}
	return nil
}

// SavePersiaFavaSendIntent allocates a non-reusable request ID and records its
// ordered recipients before any provider request. Sequence values never roll back.
func SavePersiaFavaSendIntent(ctx context.Context, db *gorm.DB, processedCampaignID *uint, trackingIDs []string) (string, error) {
	if db == nil || len(trackingIDs) == 0 {
		return "", fmt.Errorf("PersiaFava intent requires a database and tracking IDs")
	}
	tx := db.WithContext(ctx)
	if existing, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && existing != nil {
		tx = existing
	}
	var value int64
	if err := tx.Raw("SELECT nextval('persiafava_request_id_seq')").Scan(&value).Error; err != nil {
		return "", fmt.Errorf("allocate PersiaFava request ID: %w", err)
	}
	if value <= 0 || value >= 2176782336 {
		return "", fmt.Errorf("PersiaFava request ID space exhausted")
	}
	id := strings.ToUpper(strconv.FormatInt(value, 36))
	id = strings.Repeat("0", 6-len(id)) + id
	if err := tx.Exec("INSERT INTO persiafava_send_intents (request_uniqueid, processed_campaign_id, tracking_ids) VALUES (?, ?, ?)", id, processedCampaignID, pq.Array(trackingIDs)).Error; err != nil {
		return "", fmt.Errorf("persist PersiaFava send intent: %w", err)
	}
	return id, nil
}
