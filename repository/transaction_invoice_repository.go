package repository

import (
	"context"
	"errors"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
)

// TransactionInvoiceRepositoryImpl persists editable transaction invoices.
type TransactionInvoiceRepositoryImpl struct {
	db *gorm.DB
}

// NewTransactionInvoiceRepository creates a transaction-invoice repository.
func NewTransactionInvoiceRepository(db *gorm.DB) TransactionInvoiceRepository {
	return &TransactionInvoiceRepositoryImpl{db: db}
}

// Create inserts an invoice and its ordered line items in one database
// transaction. The database sequence supplies InvoiceNumber.
func (r *TransactionInvoiceRepositoryImpl) Create(
	ctx context.Context,
	invoice *models.TransactionInvoice,
	items []*models.TransactionInvoiceItem,
) (err error) {
	if invoice == nil {
		return errors.New("transaction invoice is required")
	}

	return runTransaction(ctx, r.db, func(txCtx context.Context) error {
		db := r.getDB(txCtx)
		if err := lockAndSyncTransactionInvoiceNumbers(db); err != nil {
			return err
		}
		if invoice.InvoiceNumber == 0 {
			if err := db.Raw(allocateTransactionInvoiceNumberSQL).Scan(&invoice.InvoiceNumber).Error; err != nil {
				return err
			}
		}
		if err := db.Omit("Items").Create(invoice).Error; err != nil {
			return err
		}
		return createTransactionInvoiceItems(db, invoice.ID, items)
	})
}

// ByTransactionID returns the active invoice for a transaction. Deleted
// invoices are hidden by the normal read path.
func (r *TransactionInvoiceRepositoryImpl) ByTransactionID(
	ctx context.Context,
	transactionID uint,
) (*models.TransactionInvoice, error) {
	var invoice models.TransactionInvoice
	err := r.getDB(ctx).
		Where("transaction_id = ?", transactionID).
		Preload("Items", func(db *gorm.DB) *gorm.DB {
			return db.Order("position ASC")
		}).
		First(&invoice).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &invoice, nil
}

// UpdateWithItems updates invoice content and optionally replaces the ordered
// line items atomically. The internal ID and TransactionID remain immutable;
// changing InvoiceNumber updates the existing row in place.
func (r *TransactionInvoiceRepositoryImpl) UpdateWithItems(
	ctx context.Context,
	invoice *models.TransactionInvoice,
	items []*models.TransactionInvoiceItem,
	replaceItems, changeNumber bool,
) error {
	if invoice == nil {
		return errors.New("transaction invoice is required")
	}

	return runTransaction(ctx, r.db, func(txCtx context.Context) error {
		db := r.getDB(txCtx)
		if changeNumber {
			if err := lockAndSyncTransactionInvoiceNumbers(db); err != nil {
				return err
			}
		}
		var existing models.TransactionInvoice
		if err := db.Where("id = ? AND deleted_at IS NULL", invoice.ID).
			Select("id").First(&existing).Error; err != nil {
			return err
		}
		updatedAt := invoice.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = time.Now().UTC()
		}

		updates := map[string]any{
			"invoice_date":               invoice.InvoiceDate,
			"seller_name":                invoice.SellerName,
			"seller_national_id":         invoice.SellerNationalID,
			"seller_registration_number": invoice.SellerRegistrationNumber,
			//"seller_economic_number":     invoice.SellerEconomicNumber,
			"seller_postal_code": invoice.SellerPostalCode,
			"seller_website":     invoice.SellerWebsite,
			"seller_address":     invoice.SellerAddress,
			"buyer_name":         invoice.BuyerName,
			"buyer_national_id":  invoice.BuyerNationalID,
			//"buyer_economic_number":      invoice.BuyerEconomicNumber,
			"buyer_phone":       invoice.BuyerPhone,
			"buyer_postal_code": invoice.BuyerPostalCode,
			"buyer_address":     invoice.BuyerAddress,
			"bank_name":         invoice.BankName,
			"iban":              invoice.IBAN,
			"account_number":    invoice.AccountNumber,
			"account_holder":    invoice.AccountHolder,
			"service_subtotal":  invoice.ServiceSubtotal,
			"tax":               invoice.Tax,
			"charges":           invoice.Charges,
			"payable_total":     invoice.PayableTotal,
			"updated_at":        updatedAt,
		}
		if changeNumber {
			updates["invoice_number"] = invoice.InvoiceNumber
		}
		result := db.Model(&models.TransactionInvoice{}).Where("id = ? AND deleted_at IS NULL", invoice.ID).Updates(updates).Error
		if result != nil {
			return result
		}
		if !replaceItems {
			return nil
		}

		if err := db.Where("invoice_id = ?", invoice.ID).
			Delete(&models.TransactionInvoiceItem{}).Error; err != nil {
			return err
		}
		return createTransactionInvoiceItems(db, invoice.ID, items)
	})
}

// Prefer the next sequence value. If manual numbering has consumed the top
// of BIGINT, select the first unused display number under the same advisory
// lock. Soft-deleted invoices still reserve their numbers.
const allocateTransactionInvoiceNumberSQL = `SELECT CASE
 WHEN last_value < 9223372036854775807 THEN nextval('transaction_invoice_number_seq')
 ELSE (
   SELECT MIN(candidate) FROM (
     SELECT 1000::bigint AS candidate
     UNION ALL
     SELECT invoice_number + 1 FROM transaction_invoices
     WHERE invoice_number BETWEEN 1000 AND 9223372036854775806
   ) candidates
   WHERE NOT EXISTS (SELECT 1 FROM transaction_invoices i WHERE i.invoice_number = candidate)
 )
 END FROM transaction_invoice_number_seq`

// lockAndSyncTransactionInvoiceNumbers serializes allocation and supplied
// number changes across transactions, then moves the sequence above every
// number already stored. The unique constraint remains the final safeguard.
func lockAndSyncTransactionInvoiceNumbers(db *gorm.DB) error {
	if err := db.Exec("SELECT pg_advisory_xact_lock(741852963)").Error; err != nil {
		return err
	}
	return db.Exec(`SELECT setval(
		'transaction_invoice_number_seq',
		GREATEST(999, COALESCE((SELECT MAX(invoice_number) FROM transaction_invoices), 0),
			(SELECT last_value FROM transaction_invoice_number_seq)),
		true
	)`).Error
}

// SoftDelete hides an invoice from normal reads while retaining its number and
// line items for audit/history. The database sequence is never decremented.
func (r *TransactionInvoiceRepositoryImpl) SoftDelete(
	ctx context.Context,
	invoiceID uint,
	deletedAt time.Time,
) error {
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	}

	db := r.getDB(ctx)
	result := db.Model(&models.TransactionInvoice{}).
		Where("id = ? AND deleted_at IS NULL", invoiceID).
		Updates(map[string]any{
			"deleted_at": deletedAt,
			"updated_at": deletedAt,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *TransactionInvoiceRepositoryImpl) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func createTransactionInvoiceItems(
	db *gorm.DB,
	invoiceID uint,
	items []*models.TransactionInvoiceItem,
) error {
	for position, item := range items {
		if item == nil {
			return errors.New("transaction invoice item is required")
		}
		item.InvoiceID = invoiceID
		item.Position = position + 1
		if err := db.Omit("ID").Create(item).Error; err != nil {
			return err
		}
	}
	return nil
}

func runTransaction(ctx context.Context, db *gorm.DB, fn func(context.Context) error) error {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return fn(ctx)
	}
	return WithTransaction(ctx, db, fn)
}
