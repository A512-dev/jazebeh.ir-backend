package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
)

var (
	// ErrCustomerLineNumberAlreadyExists reports that the customer already has
	// access to this line number. The existing assignment row is left untouched.
	ErrCustomerLineNumberAlreadyExists = errors.New("customer line number assignment already exists")
)

// CustomerLineNumberRepository owns direct customer-to-line assignments. It
// never modifies customers or line numbers themselves; callers verify those
// records exist before invoking write methods.
type CustomerLineNumberRepository interface {
	// List returns one page of assignments joined with line-number details.
	// offset skips earlier rows and limit <= 0 means no limit. hasMore reports
	// whether another assignment exists after the returned page.
	List(ctx context.Context, filter models.CustomerLineNumberFilter, offset, limit int) ([]*models.CustomerLineNumberAssignment, bool, error)
	// CustomerExists reports whether the customer record exists.
	CustomerExists(ctx context.Context, customerID uint) (bool, error)
	// LineNumberExists reports whether the line-number record exists. Inactive
	// line numbers still exist and can be assigned or removed explicitly.
	LineNumberExists(ctx context.Context, lineNumberID uint) (bool, error)
	// Create inserts one assignment. A duplicate pair returns
	// ErrCustomerLineNumberAlreadyExists and leaves the existing row untouched.
	Create(ctx context.Context, customerID, lineNumberID uint) error
	// Delete removes one assignment and reports whether a row was removed.
	Delete(ctx context.Context, customerID, lineNumberID uint) (bool, error)
	// DeleteAllForCustomer removes every assignment for one customer inside a
	// transaction and returns the number of removed rows.
	DeleteAllForCustomer(ctx context.Context, customerID uint) (int64, error)
}

type customerLineNumberRepository struct {
	db *gorm.DB
}

// NewCustomerLineNumberRepository creates a customer line-number repository.
func NewCustomerLineNumberRepository(db *gorm.DB) CustomerLineNumberRepository {
	return &customerLineNumberRepository{db: db}
}

func (r *customerLineNumberRepository) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *customerLineNumberRepository) List(
	ctx context.Context,
	filter models.CustomerLineNumberFilter,
	offset, limit int,
) ([]*models.CustomerLineNumberAssignment, bool, error) {
	rows := make([]*models.CustomerLineNumberAssignment, 0)
	query := r.getDB(ctx).
		Table("customer_line_numbers AS cln").
		Select(`cln.id, cln.customer_id, cln.line_number_id, cln.created_at,
			ln.line_number, ln.name, ln.provider, ln.usage_type, ln.is_active`).
		Joins("JOIN line_numbers AS ln ON ln.id = cln.line_number_id")
	if filter.CustomerID != nil {
		query = query.Where("cln.customer_id = ?", *filter.CustomerID)
	}
	if filter.LineNumberID != nil {
		query = query.Where("cln.line_number_id = ?", *filter.LineNumberID)
	}
	if filter.IsActive != nil {
		query = query.Where("ln.is_active = ?", *filter.IsActive)
	}
	query = query.Order("cln.id ASC")
	if offset > 0 {
		query = query.Offset(offset)
	}
	if limit > 0 {
		query = query.Limit(limit + 1)
	}
	err := query.Scan(&rows).Error
	if err != nil {
		return nil, false, fmt.Errorf("list customer line number assignments: %w", err)
	}
	if limit > 0 && len(rows) > limit {
		return rows[:limit], true, nil
	}
	return rows, false, nil
}

func (r *customerLineNumberRepository) CustomerExists(ctx context.Context, customerID uint) (bool, error) {
	var count int64
	err := r.getDB(ctx).Table("customers").Where("id = ?", customerID).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("check customer %d existence: %w", customerID, err)
	}
	return count > 0, nil
}

func (r *customerLineNumberRepository) LineNumberExists(ctx context.Context, lineNumberID uint) (bool, error) {
	var count int64
	err := r.getDB(ctx).Table("line_numbers").Where("id = ?", lineNumberID).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("check line number %d existence: %w", lineNumberID, err)
	}
	return count > 0, nil
}

func (r *customerLineNumberRepository) Create(ctx context.Context, customerID, lineNumberID uint) error {
	result := r.getDB(ctx).Exec(
		"INSERT INTO customer_line_numbers (customer_id, line_number_id) VALUES (?, ?) ON CONFLICT (customer_id, line_number_id) DO NOTHING",
		customerID,
		lineNumberID,
	)
	if result.Error != nil {
		return fmt.Errorf("create customer line number assignment for customer %d line %d: %w", customerID, lineNumberID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: customer %d line %d", ErrCustomerLineNumberAlreadyExists, customerID, lineNumberID)
	}
	return nil
}

func (r *customerLineNumberRepository) Delete(ctx context.Context, customerID, lineNumberID uint) (bool, error) {
	result := r.getDB(ctx).Exec(
		"DELETE FROM customer_line_numbers WHERE customer_id = ? AND line_number_id = ?",
		customerID,
		lineNumberID,
	)
	if result.Error != nil {
		return false, fmt.Errorf("delete customer line number assignment for customer %d line %d: %w", customerID, lineNumberID, result.Error)
	}
	return result.RowsAffected > 0, nil
}

func (r *customerLineNumberRepository) DeleteAllForCustomer(ctx context.Context, customerID uint) (int64, error) {
	var removed int64
	err := WithTransaction(ctx, r.db, func(txCtx context.Context) error {
		result := r.getDB(txCtx).Exec(
			"DELETE FROM customer_line_numbers WHERE customer_id = ?",
			customerID,
		)
		if result.Error != nil {
			return result.Error
		}
		removed = result.RowsAffected
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("delete customer line number assignments for customer %d: %w", customerID, err)
	}
	return removed, nil
}
