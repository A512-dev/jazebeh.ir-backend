// Package repository provides data access layer implementations and interfaces for database operations
package repository

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"gorm.io/gorm"
)

var (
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

// Update updates mutable fields for a line number by ID
func (r *LineNumberRepositoryImpl) Update(ctx context.Context, line *models.LineNumber) (err error) {
	start := time.Now()
	defer func() {
		querylog.LogQuery("LineNumber.Update", time.Since(start), err, "", "")
	}()
	if line == nil {
		return errors.New("line number payload is nil")
	}
	if line.ID == 0 {
		return errors.New("line number ID is required for update")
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
				err = db.Commit().Error
			}
		}()
	}

	updates := map[string]any{
		"updated_at": utils.UTCNow(),
	}
	if line.Name != nil {
		updates["name"] = *line.Name
	}
	if line.LineNumber != "" {
		updates["line_number"] = line.LineNumber
	}
	if line.Provider != "" {
		updates["provider"] = line.Provider
	}
	if line.UsageType != "" {
		updates["usage_type"] = line.UsageType
	}
	if line.SmartTargetingColorSelection != "" {
		updates["smart_targeting_color_selection"] = line.SmartTargetingColorSelection
	}
	if line.PriceFactor != 0 {
		updates["price_factor"] = line.PriceFactor
	}
	if line.Priority != nil {
		updates["priority"] = *line.Priority
	}
	if line.IsActive != nil {
		updates["is_active"] = *line.IsActive
	}

	result := db.Model(&models.LineNumber{}).
		Where("id = ?", line.ID).
		Updates(updates)

	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("line number not found with ID: " + strconv.Itoa(int(line.ID)))
	}
	return nil
}

// UpdateBatch updates multiple line numbers in a single transaction
func (r *LineNumberRepositoryImpl) UpdateBatch(ctx context.Context, lines []*models.LineNumber) (err error) {
	start := time.Now()
	defer func() {
		querylog.LogQuery("LineNumber.UpdateBatch", time.Since(start), err, "", "")
	}()
	if len(lines) == 0 {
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
				err = db.Commit().Error
			}
		}()
	}
	for _, line := range lines {
		if line == nil || line.ID == 0 {
			return errors.New("invalid line payload in batch (nil or missing ID)")
		}
		updates := map[string]any{
			"updated_at": utils.UTCNow(),
		}
		if line.Name != nil {
			updates["name"] = *line.Name
		}
		if line.LineNumber != "" {
			updates["line_number"] = line.LineNumber
		}
		if line.Provider != "" {
			updates["provider"] = line.Provider
		}
		if line.UsageType != "" {
			updates["usage_type"] = line.UsageType
		}
		if line.SmartTargetingColorSelection != "" {
			updates["smart_targeting_color_selection"] = line.SmartTargetingColorSelection
		}
		if line.PriceFactor != 0 {
			updates["price_factor"] = line.PriceFactor
		}
		if line.Priority != nil {
			updates["priority"] = *line.Priority
		}
		if line.IsActive != nil {
			updates["is_active"] = *line.IsActive
		}
		result := db.Model(&models.LineNumber{}).
			Where("id = ?", line.ID).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errors.New("line number not found with ID: " + strconv.Itoa(int(line.ID)))
		}
	}
	return nil
}
