package repository

import (
	"context"
	"errors"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TransactionInvoicePDFRepositoryImpl struct {
	db *gorm.DB
}

func NewTransactionInvoicePDFRepository(db *gorm.DB) TransactionInvoicePDFRepository {
	return &TransactionInvoicePDFRepositoryImpl{db: db}
}

func (r *TransactionInvoicePDFRepositoryImpl) FindReady(
	ctx context.Context,
	invoiceID uint,
	revisionDigest string,
) (*models.TransactionInvoicePDF, error) {
	var pdf models.TransactionInvoicePDF
	err := r.getDB(ctx).
		Where("invoice_id = ? AND revision_digest = ? AND status = ?", invoiceID, revisionDigest, models.TransactionInvoicePDFReady).
		First(&pdf).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pdf, nil
}

func (r *TransactionInvoicePDFRepositoryImpl) CreateStaging(
	ctx context.Context,
	pdf *models.TransactionInvoicePDF,
) error {
	if pdf == nil {
		return errors.New("transaction invoice PDF is required")
	}
	if pdf.Status != models.TransactionInvoicePDFStaging {
		return errors.New("transaction invoice PDF must be staging")
	}
	return runTransaction(ctx, r.db, func(txCtx context.Context) error {
		return r.getDB(txCtx).Create(pdf).Error
	})
}

func (r *TransactionInvoicePDFRepositoryImpl) PromoteStaged(
	ctx context.Context,
	id uuid.UUID,
	fileSHA256 string,
) error {
	return runTransaction(ctx, r.db, func(txCtx context.Context) error {
		result := r.getDB(txCtx).Model(&models.TransactionInvoicePDF{}).
			Where("id = ? AND status = ?", id, models.TransactionInvoicePDFStaging).
			Updates(map[string]any{
				"file_sha256": fileSHA256,
				"status":      models.TransactionInvoicePDFReady,
				"updated_at":  time.Now().UTC(),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (r *TransactionInvoicePDFRepositoryImpl) MarkObsoleteRevisions(
	ctx context.Context,
	invoiceID uint,
	currentRevisionDigest string,
) error {
	return r.updateStatus(ctx, invoiceID, "revision_digest <> ? AND status IN ?", currentRevisionDigest,
		[]models.TransactionInvoicePDFStatus{models.TransactionInvoicePDFStaging, models.TransactionInvoicePDFReady})
}

// MarkDeletePending retires a particular live PDF row.
func (r *TransactionInvoicePDFRepositoryImpl) MarkDeletePending(ctx context.Context, id uuid.UUID) error {
	return r.getDB(ctx).Model(&models.TransactionInvoicePDF{}).
		Where("id = ? AND status IN ?", id, []models.TransactionInvoicePDFStatus{models.TransactionInvoicePDFReady, models.TransactionInvoicePDFStaging}).
		Updates(map[string]any{"status": models.TransactionInvoicePDFDeletePending, "updated_at": time.Now().UTC()}).Error
}

func (r *TransactionInvoicePDFRepositoryImpl) MarkAllDeletePending(
	ctx context.Context,
	invoiceID uint,
) error {
	return r.updateStatus(ctx, invoiceID, "status IN ?",
		[]models.TransactionInvoicePDFStatus{models.TransactionInvoicePDFStaging, models.TransactionInvoicePDFReady})
}

func (r *TransactionInvoicePDFRepositoryImpl) updateStatus(
	ctx context.Context,
	invoiceID uint,
	condition string,
	args ...any,
) error {
	return r.getDB(ctx).Model(&models.TransactionInvoicePDF{}).
		Where("invoice_id = ? AND "+condition, append([]any{invoiceID}, args...)...).
		Updates(map[string]any{
			"status":     models.TransactionInvoicePDFDeletePending,
			"updated_at": time.Now().UTC(),
		}).Error
}

func (r *TransactionInvoicePDFRepositoryImpl) ListCleanupCandidates(
	ctx context.Context,
	stagingBefore time.Time,
	limit int,
) ([]*models.TransactionInvoicePDF, error) {
	if limit <= 0 {
		return []*models.TransactionInvoicePDF{}, nil
	}
	if limit > 100 {
		limit = 100
	}
	var candidates []*models.TransactionInvoicePDF
	err := r.getDB(ctx).
		Where("status = ? OR (status = ? AND updated_at < ?)", models.TransactionInvoicePDFDeletePending, models.TransactionInvoicePDFStaging, stagingBefore).
		Order("updated_at ASC, id ASC").
		Limit(limit).
		Find(&candidates).Error
	return candidates, err
}

func (r *TransactionInvoicePDFRepositoryImpl) ByID(ctx context.Context, id uuid.UUID) (*models.TransactionInvoicePDF, error) {
	var pdf models.TransactionInvoicePDF
	err := r.getDB(ctx).Where("id = ?", id).First(&pdf).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pdf, nil
}

func (r *TransactionInvoicePDFRepositoryImpl) DeleteCleanupCandidate(ctx context.Context, id uuid.UUID, stagingBefore time.Time) error {
	return r.getDB(ctx).Where("id = ? AND (status = ? OR (status = ? AND updated_at < ?))", id, models.TransactionInvoicePDFDeletePending, models.TransactionInvoicePDFStaging, stagingBefore).Delete(&models.TransactionInvoicePDF{}).Error
}

func (r *TransactionInvoicePDFRepositoryImpl) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}
