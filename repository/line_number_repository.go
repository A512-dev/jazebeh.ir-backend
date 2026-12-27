// Package repository provides data access layer implementations and interfaces for database operations
package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrLineNumberAlreadyExists signals a concurrent creation of the same value.
	ErrLineNumberAlreadyExists = errors.New("line number already exists")
	// ErrLineNumberUnavailable indicates the requested line number does not
	// exist or is inactive.
	ErrLineNumberUnavailable = errors.New("line number is unavailable")
	// ErrLineNumberNotAssigned indicates an active line number is not assigned
	// to the requesting customer.
	ErrLineNumberNotAssigned = errors.New("line number is not assigned to customer")
)

// LineNumberRepositoryImpl implements LineNumberRepository interface
type LineNumberRepositoryImpl struct {
	*BaseRepository[models.LineNumber, models.LineNumberFilter]
}

// ListRevisions returns nil for an unknown line and revisions for a known line.
func (r *LineNumberRepositoryImpl) ListRevisions(ctx context.Context, id string) ([]*models.LineNumberRevision, error) {
	line, err := r.ByUUID(ctx, id)
	if err != nil || line == nil {
		return nil, err
	}
	rows := make([]*models.LineNumberRevision, 0)
	err = r.getDB(ctx).Where("line_number_id = ?", line.ID).Order("revision DESC").Find(&rows).Error
	return rows, err
}

// Save creates the line and its initial snapshot in the same transaction.
func (r *LineNumberRepositoryImpl) Save(ctx context.Context, line *models.LineNumber) (err error) {
	if line == nil {
		return errors.New("line number payload is nil")
	}
	db, own, err := r.getDBForWrite(ctx)
	if err != nil {
		return err
	}
	if own {
		defer func() {
			if err != nil {
				db.Rollback()
			} else {
				err = db.Commit().Error
			}
		}()
	}
	result := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "line_number"}}, DoNothing: true}).Create(line)
	if err = result.Error; err != nil {
		return err
	}
	if result.RowsAffected == 0 {
		return ErrLineNumberAlreadyExists
	}
	if err = db.First(line, line.ID).Error; err != nil {
		return err
	}
	return insertLineSnapshot(db, line.ID, 1)
}

// SaveBatch keeps the same snapshot invariant for callers of the generic interface.
func (r *LineNumberRepositoryImpl) SaveBatch(ctx context.Context, lines []*models.LineNumber) (err error) {
	db, own, err := r.getDBForWrite(ctx)
	if err != nil {
		return err
	}
	if own {
		defer func() {
			if err != nil {
				db.Rollback()
			} else {
				err = db.Commit().Error
			}
		}()
	}
	txCtx := context.WithValue(ctx, TxContextKey, db)
	for _, line := range lines {
		if err = r.Save(txCtx, line); err != nil {
			return err
		}
	}
	return nil
}

func insertLineSnapshot(db *gorm.DB, id uint, revision int) error {
	return db.Exec(`INSERT INTO line_number_revisions (line_number_id, revision, name, line_number, provider, usage_type, smart_targeting_color_selection, price_factor, priority, is_active, created_at, updated_at)
		SELECT id, ?, name, line_number, provider, usage_type, smart_targeting_color_selection, price_factor, priority, is_active, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP FROM line_numbers WHERE id = ?`, revision, id).Error
}

func applyLineUpdate(db *gorm.DB, patch *models.LineNumber) error {
	if patch == nil || patch.ID == 0 {
		return errors.New("line number ID is required")
	}
	var before models.LineNumber
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&before, patch.ID).Error; err != nil {
		return err
	}
	updates := map[string]any{"updated_at": utils.UTCNow()}
	if patch.Name != nil {
		updates["name"] = *patch.Name
	}
	if patch.LineNumber != "" {
		updates["line_number"] = patch.LineNumber
	}
	if patch.Provider != "" {
		updates["provider"] = patch.Provider
	}
	if patch.UsageType != "" {
		updates["usage_type"] = patch.UsageType
	}
	if patch.SmartTargetingColorSelection != "" {
		updates["smart_targeting_color_selection"] = patch.SmartTargetingColorSelection
	}
	if patch.PriceFactor != 0 {
		updates["price_factor"] = patch.PriceFactor
	}
	if patch.Priority != nil {
		updates["priority"] = *patch.Priority
	}
	if patch.IsActive != nil {
		updates["is_active"] = *patch.IsActive
	}
	if err := db.Model(&models.LineNumber{}).Where("id = ?", patch.ID).Updates(updates).Error; err != nil {
		return err
	}
	var after models.LineNumber
	if err := db.First(&after, patch.ID).Error; err != nil {
		return err
	}
	var current models.LineNumberRevision
	if err := db.Where("line_number_id = ?", patch.ID).Order("revision DESC").First(&current).Error; err != nil {
		return fmt.Errorf("load current line revision: %w", err)
	}
	if before.Provider != after.Provider || before.UsageType != after.UsageType || before.SmartTargetingColorSelection != after.SmartTargetingColorSelection || before.PriceFactor != after.PriceFactor {
		if err := insertLineSnapshot(db, patch.ID, current.Revision+1); err != nil {
			return err
		}
	} else {
		result := db.Exec(`UPDATE line_number_revisions r SET name=l.name, line_number=l.line_number, provider=l.provider, usage_type=l.usage_type, smart_targeting_color_selection=l.smart_targeting_color_selection, price_factor=l.price_factor, priority=l.priority, is_active=l.is_active, updated_at=CURRENT_TIMESTAMP FROM line_numbers l WHERE l.id=? AND r.line_number_id=l.id AND r.revision=?`, patch.ID, current.Revision)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("current line revision not found")
		}
	}
	*patch = after
	return nil
}

func (r *LineNumberRepositoryImpl) updateRevisions(ctx context.Context, lines []*models.LineNumber) (err error) {
	ordered := append([]*models.LineNumber(nil), lines...)
	seen := make(map[uint]bool, len(ordered))
	for _, line := range ordered {
		if line == nil || line.ID == 0 {
			return errors.New("line number ID is required")
		}
		if seen[line.ID] {
			return errors.New("duplicate line number ID")
		}
		seen[line.ID] = true
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	db, own, err := r.getDBForWrite(ctx)
	if err != nil {
		return err
	}
	if own {
		defer func() {
			if err != nil {
				db.Rollback()
			} else {
				err = db.Commit().Error
			}
		}()
	}
	for _, line := range ordered {
		if err = applyLineUpdate(db, line); err != nil {
			return err
		}
	}
	return nil
}

// NewLineNumberRepository creates a new line number repository
func NewLineNumberRepository(db *gorm.DB) LineNumberRepository {
	return &LineNumberRepositoryImpl{
		BaseRepository: NewBaseRepository[models.LineNumber, models.LineNumberFilter](db),
	}
}

// ByID retrieves a line number by its ID
func (r *LineNumberRepositoryImpl) ByID(ctx context.Context, id uint) (*models.LineNumber, error) {
	db := r.getDB(ctx)

	var line models.LineNumber
	start := time.Now()
	err := db.Last(&line, id).Error
	querylog.LogQuery("LineNumber.ByID", time.Since(start), err, "", "")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return &line, nil
}

// ByUUID retrieves a line number by UUID (string)
func (r *LineNumberRepositoryImpl) ByUUID(ctx context.Context, uuid string) (*models.LineNumber, error) {
	parsed, err := utils.ParseUUID(uuid)
	if err != nil {
		return nil, err
	}

	filter := models.LineNumberFilter{UUID: &parsed}
	items, err := r.ByFilter(ctx, filter, "", 0, 0)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return items[0], nil
}

// ByValue retrieves a line number by its value (line_number)
func (r *LineNumberRepositoryImpl) ByValue(ctx context.Context, value string) (*models.LineNumber, error) {
	filter := models.LineNumberFilter{LineNumber: &value}
	items, err := r.ByFilter(ctx, filter, "", 0, 0)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return items[0], nil
}

// ListActiveByCustomerID retrieves active line numbers assigned to a customer.
func (r *LineNumberRepositoryImpl) ListActiveByCustomerID(ctx context.Context, customerID uint) ([]*models.LineNumber, error) {
	db := r.getDB(ctx)

	var lines []*models.LineNumber
	start := time.Now()
	err := db.Model(&models.LineNumber{}).
		Select("line_numbers.*").
		Joins("JOIN customer_line_numbers ON customer_line_numbers.line_number_id = line_numbers.id").
		Where("customer_line_numbers.customer_id = ? AND line_numbers.is_active = ?", customerID, true).
		Order("line_numbers.id DESC").
		Find(&lines).Error
	querylog.LogQuery("LineNumber.ListActiveByCustomerID", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return lines, nil
}

// ByValueForCustomer retrieves an active line number by value only when it is
// assigned to the customer. Missing or inactive lines return
// ErrLineNumberUnavailable; active but unassigned lines return
// ErrLineNumberNotAssigned.
func (r *LineNumberRepositoryImpl) ByValueForCustomer(ctx context.Context, customerID uint, value string) (*models.LineNumber, error) {
	normalized := strings.TrimSpace(value)
	if normalized == "" {
		return nil, ErrLineNumberUnavailable
	}
	line, err := r.ByValue(ctx, normalized)
	if err != nil {
		return nil, err
	}
	if line == nil || !utils.IsTrue(line.IsActive) {
		return nil, ErrLineNumberUnavailable
	}

	db := r.getDB(ctx)
	var count int64
	start := time.Now()
	err = db.Table("customer_line_numbers").
		Where("customer_id = ? AND line_number_id = ?", customerID, line.ID).
		Count(&count).Error
	querylog.LogQuery("LineNumber.ByValueForCustomer", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, ErrLineNumberNotAssigned
	}
	return line, nil
}

// applyFilter applies filter criteria to a GORM query
func (r *LineNumberRepositoryImpl) applyFilter(query *gorm.DB, filter models.LineNumberFilter) *gorm.DB {
	if filter.ID != nil {
		query = query.Where("id = ?", *filter.ID)
	}
	if filter.UUID != nil {
		query = query.Where("uuid = ?", *filter.UUID)
	}
	if filter.Name != nil {
		query = query.Where("name = ?", *filter.Name)
	}
	if filter.LineNumber != nil {
		query = query.Where("line_number = ?", *filter.LineNumber)
	}
	if filter.Provider != nil {
		query = query.Where("provider = ?", *filter.Provider)
	}
	if filter.IsActive != nil {
		query = query.Where("is_active = ?", *filter.IsActive)
	}
	if filter.Priority != nil {
		query = query.Where("priority = ?", *filter.Priority)
	}
	if filter.CreatedAfter != nil {
		query = query.Where("created_at > ?", *filter.CreatedAfter)
	}
	if filter.CreatedBefore != nil {
		query = query.Where("created_at < ?", *filter.CreatedBefore)
	}
	return query
}

// ByFilter retrieves line numbers based on filter criteria
func (r *LineNumberRepositoryImpl) ByFilter(
	ctx context.Context,
	filter models.LineNumberFilter,
	orderBy string,
	limit, offset int,
) ([]*models.LineNumber, error) {
	db := r.getDB(ctx)
	query := db.Model(&models.LineNumber{})

	query = r.applyFilter(query, filter)

	if orderBy == "" {
		orderBy = "id DESC"
	}
	query = query.Order(orderBy)

	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	var lines []*models.LineNumber
	start := time.Now()
	err := query.Find(&lines).Error
	querylog.LogQuery("LineNumber.ByFilter", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return lines, nil
}

// Count returns the number of line numbers matching the filter
func (r *LineNumberRepositoryImpl) Count(ctx context.Context, filter models.LineNumberFilter) (int64, error) {
	db := r.getDB(ctx)
	query := db.Model(&models.LineNumber{})
	query = r.applyFilter(query, filter)

	var count int64
	start := time.Now()
	err := query.Count(&count).Error
	querylog.LogQuery("LineNumber.Count", time.Since(start), err, "", "")
	if err != nil {
		return 0, err
	}
	return count, nil
}

// Exists checks if any line number matching the filter exists
func (r *LineNumberRepositoryImpl) Exists(ctx context.Context, filter models.LineNumberFilter) (bool, error) {
	count, err := r.Count(ctx, filter)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// Update applies one partial update and maintains its revision.
func (r *LineNumberRepositoryImpl) Update(ctx context.Context, line *models.LineNumber) error {
	return r.updateRevisions(ctx, []*models.LineNumber{line})
}

// UpdateBatch applies all updates atomically.
func (r *LineNumberRepositoryImpl) UpdateBatch(ctx context.Context, lines []*models.LineNumber) error {
	return r.updateRevisions(ctx, lines)
}
