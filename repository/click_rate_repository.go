package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrClickRateWorkerBusy = errors.New("another click-rate batch is running")
var ErrClickRateCursorChanged = errors.New("click-rate cursor changed")

// Transaction-scoped advisory locks are released by PostgreSQL on rollback,
// crash, or connection loss. They serialize both live and backfill batches.
func lockClickRateBatch(db *gorm.DB) error {
	var acquired bool
	if err := db.Raw("SELECT pg_try_advisory_xact_lock(?, ?)", 1498697044, 1129468756).Scan(&acquired).Error; err != nil {
		return fmt.Errorf("acquire click-rate batch lock: %w", err)
	}
	if !acquired {
		return ErrClickRateWorkerBusy
	}
	return nil
}

// Buffered flushes wait for a running backfill rather than repeatedly losing
// a nonblocking lock race. Their caller supplies a short context deadline.
func waitClickRateBatch(db *gorm.DB) error {
	if err := db.Exec("SELECT pg_advisory_xact_lock(?, ?)", 1498697044, 1129468756).Error; err != nil {
		return fmt.Errorf("wait for click-rate batch lock: %w", err)
	}
	return nil
}

// ClickRateRepository owns the durable cursor and per-campaign click-count
// materialization. It never scans short_link_clicks on request paths.
type ClickRateRepository interface {
	// ProcessClickBatch increments campaigns.click_count for non-test,
	// non-automated clicks in (fromID, toID] and advances the durable cursor in
	// the same transaction. It returns the width of the scanned ID range.
	ProcessClickBatch(ctx context.Context, fromID, toID int64, at time.Time) (int64, error)
	// Cursor returns the durable last-processed click id.
	Cursor(ctx context.Context) (int64, error)
	Health(ctx context.Context) (ClickRateHealth, error)
}

// ClickRateHealth exposes the fixed historical backfill target and cursor.
type ClickRateHealth struct {
	Cursor          int64
	BackfillTarget  int64
	RecipientsBytes int64
}

func (r *ClickRateRepositoryImpl) Health(ctx context.Context) (ClickRateHealth, error) {
	var health ClickRateHealth
	start := time.Now()
	result := r.getDB(ctx).Raw(`SELECT
 pg_total_relation_size('campaign_click_rate_recipients'::regclass) AS recipients_bytes,
 last_click_id AS cursor, backfill_target_id AS backfill_target
 FROM click_rate_scheduler_state WHERE id = 1`).Scan(&health)
	querylog.LogQuery("ClickRate.Health", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return health, result.Error
	}
	if result.RowsAffected != 1 {
		return health, fmt.Errorf("click rate scheduler state missing")
	}
	return health, nil
}

type ClickRateRepositoryImpl struct {
	db *gorm.DB
}

func NewClickRateRepository(db *gorm.DB) ClickRateRepository {
	return &ClickRateRepositoryImpl{db: db}
}

func (r *ClickRateRepositoryImpl) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

// Persist the distinct recipients first; only new pairs increment the count.
// NULL and empty UIDs are excluded, matching campaign click exports.
const clickCountIncrementSQL = `
WITH inserted AS (
    INSERT INTO campaign_click_rate_recipients (campaign_id, uid)
    SELECT DISTINCT clk.campaign_id, clk.uid
    FROM short_link_clicks AS clk
    JOIN campaigns AS campaign ON campaign.id = clk.campaign_id
    WHERE clk.id > ? AND clk.id <= ?
      AND clk.uid IS NOT NULL AND clk.uid != ''
      AND %s
    ON CONFLICT (campaign_id, uid) DO NOTHING
    RETURNING campaign_id
)
UPDATE campaigns AS c
SET click_count = c.click_count + batch.clicks
FROM (
    SELECT campaign_id, COUNT(*) AS clicks FROM inserted GROUP BY campaign_id
) AS batch
WHERE c.id = batch.campaign_id`

func (r *ClickRateRepositoryImpl) ProcessClickBatch(ctx context.Context, fromID, toID int64, at time.Time) (int64, error) {
	if fromID < 0 || toID < 0 {
		return 0, fmt.Errorf("click rate batch bounds cannot be negative")
	}
	if toID <= fromID {
		return 0, nil
	}

	var processed int64
	start := time.Now()
	err := WithTransaction(ctx, r.db, func(txCtx context.Context) error {
		db := r.getDB(txCtx)
		if err := lockClickRateBatch(db); err != nil {
			return err
		}
		var current models.ClickRateSchedulerState
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, int16(1)).Error; err != nil {
			return fmt.Errorf("lock click-rate cursor: %w", err)
		}
		if current.LastClickID != fromID {
			return fmt.Errorf("%w: expected %d, found %d", ErrClickRateCursorChanged, fromID, current.LastClickID)
		}

		result := db.Exec(fmt.Sprintf(clickCountIncrementSQL, nonAutomatedClickTrafficSQL("clk")), fromID, toID)
		if result.Error != nil {
			return fmt.Errorf("increment campaign click counts: %w", result.Error)
		}
		processed = toID - fromID

		if err := db.Model(&models.ClickRateSchedulerState{}).Where("id = ?", 1).
			Updates(map[string]any{"last_click_id": toID, "updated_at": at}).Error; err != nil {
			return fmt.Errorf("advance click rate cursor: %w", err)
		}
		return nil
	})
	querylog.LogQuery("ClickRate.ProcessClickBatch", time.Since(start), err, "", "")
	if err != nil {
		return 0, err
	}
	return processed, nil
}

// Re-read committed-or-just-inserted rows by their stable event identifiers.
// This also repairs a retry after an ambiguous commit without double counting.
const materializeClickSQL = `
WITH inserted AS (
    INSERT INTO campaign_click_rate_recipients (campaign_id, uid)
    SELECT DISTINCT clk.campaign_id, clk.uid
    FROM short_link_clicks AS clk
    JOIN campaigns AS campaign ON campaign.id = clk.campaign_id
    WHERE clk.uid IS NOT NULL AND clk.uid != '' AND %s AND %s
    ON CONFLICT (campaign_id, uid) DO NOTHING RETURNING campaign_id
)
UPDATE campaigns AS c SET click_count = c.click_count + batch.clicks
FROM (SELECT campaign_id, COUNT(*) AS clicks FROM inserted GROUP BY campaign_id) AS batch
WHERE c.id = batch.campaign_id`

func materializeClicks(db *gorm.DB, predicate string, args ...any) error {
	if err := db.Exec(fmt.Sprintf(materializeClickSQL, nonAutomatedClickTrafficSQL("clk"), predicate), args...).Error; err != nil {
		return fmt.Errorf("materialize clicks: %w", err)
	}
	return nil
}

func (r *ClickRateRepositoryImpl) Cursor(ctx context.Context) (int64, error) {
	var state models.ClickRateSchedulerState
	start := time.Now()
	err := r.getDB(ctx).First(&state, int16(1)).Error
	querylog.LogQuery("ClickRate.Cursor", time.Since(start), err, "", "")
	if err == nil {
		return state.LastClickID, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	return 0, err
}
