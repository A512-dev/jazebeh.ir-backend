package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

const (
	DefaultTransactionInvoiceUnit      = "unit"
	DefaultTransactionInvoiceUnitPrice = int64(1000000)
)

// TransactionInvoiceFlow exposes repository-backed invoice operations.
type TransactionInvoiceFlow interface {
	Create(ctx context.Context, req *dto.CreateTransactionInvoiceRequest) (*dto.TransactionInvoiceResponse, error)
	GetByTransactionUUID(ctx context.Context, transactionUUID string) (*dto.TransactionInvoiceResponse, error)
	GetForCustomerByTransactionUUID(ctx context.Context, transactionUUID string, customerID uint) (*dto.TransactionInvoiceResponse, error)
	WithCustomerInvoiceSnapshot(ctx context.Context, transactionUUID string, customerID uint, fn func(context.Context, *dto.TransactionInvoiceResponse) error) error
	Update(ctx context.Context, transactionUUID string, req *dto.UpdateTransactionInvoiceRequest) (*dto.TransactionInvoiceResponse, error)
	SoftDelete(ctx context.Context, transactionUUID string) error
}

// GetForCustomerByTransactionUUID returns a saved active invoice only to its active owner.
func (f *TransactionInvoiceFlowImpl) GetForCustomerByTransactionUUID(
	ctx context.Context,
	transactionUUID string,
	customerID uint,
) (*dto.TransactionInvoiceResponse, error) {
	var response *dto.TransactionInvoiceResponse
	err := f.WithCustomerInvoiceSnapshot(ctx, transactionUUID, customerID, func(_ context.Context, snapshot *dto.TransactionInvoiceResponse) error {
		response = snapshot
		return nil
	})
	return response, err
}

// WithCustomerInvoiceSnapshot runs fn while the authorized invoice snapshot is
// protected by the shared transaction lock. Callbacks must be short.
func (f *TransactionInvoiceFlowImpl) WithCustomerInvoiceSnapshot(
	ctx context.Context, transactionUUID string, customerID uint,
	fn func(context.Context, *dto.TransactionInvoiceResponse) error,
) error {
	transactionUUID = strings.TrimSpace(transactionUUID)
	if _, err := uuid.Parse(transactionUUID); err != nil {
		return ErrTransactionUUIDInvalid
	}
	if customerID == 0 {
		return ErrCustomerNotFound
	}
	if _, err := getCustomer(ctx, f.customerRepo, customerID); err != nil {
		return err
	}
	transaction, err := f.transactionRepo.ByUUID(ctx, transactionUUID)
	if err != nil {
		return NewBusinessError("TRANSACTION_INVOICE_TRANSACTION_LOOKUP_FAILED", "Failed to find transaction", err)
	}
	if transaction == nil {
		return ErrTransactionNotFound
	}
	if transaction.CustomerID != customerID {
		return ErrTransactionInvoiceForbidden
	}

	err = repository.WithTransaction(ctx, f.db, func(txCtx context.Context) error {
		if err := repository.LockTransactionForShare(txCtx, transaction.ID); err != nil {
			return err
		}
		// Header and items use separate queries. The parent lock keeps both consistent with admin writes;
		// all participating invoice writers must take the parent update lock. This lock ends with this transaction.
		locked, err := f.transactionRepo.ByID(txCtx, transaction.ID)
		if err != nil {
			return err
		}
		if locked == nil {
			return ErrTransactionNotFound
		}
		if locked.CustomerID != customerID {
			return ErrTransactionInvoiceForbidden
		}
		invoice, err := f.invoiceRepo.ByTransactionID(txCtx, locked.ID)
		if err != nil {
			return err
		}
		if invoice == nil {
			return ErrTransactionInvoiceNotFound
		}
		return fn(txCtx, transactionInvoiceResponse(invoice, locked.UUID.String()))
	})
	if err != nil {
		return NewBusinessError("TRANSACTION_INVOICE_CUSTOMER_READ_FAILED", "Failed to read transaction invoice", err)
	}
	return nil
}

// TransactionInvoiceFlowImpl coordinates transaction/customer reads with the
// transaction-invoice repository. It never writes transaction or customer
// records.
type TransactionInvoiceFlowImpl struct {
	invoiceRepo     repository.TransactionInvoiceRepository
	pdfRepo         repository.TransactionInvoicePDFRepository
	transactionRepo repository.TransactionRepository
	customerRepo    repository.CustomerRepository
	db              *gorm.DB
}

// NewTransactionInvoiceFlow creates a transaction-invoice persistence flow.
func NewTransactionInvoiceFlow(
	invoiceRepo repository.TransactionInvoiceRepository,
	transactionRepo repository.TransactionRepository,
	customerRepo repository.CustomerRepository,
	db *gorm.DB,
) TransactionInvoiceFlow {
	return &TransactionInvoiceFlowImpl{
		invoiceRepo:     invoiceRepo,
		pdfRepo:         repository.NewTransactionInvoicePDFRepository(db),
		transactionRepo: transactionRepo,
		customerRepo:    customerRepo,
		db:              db,
	}
}

// Create builds an invoice from the transaction/customer snapshot and persists
// the invoice and its line items through the repository in one transaction.
func (f *TransactionInvoiceFlowImpl) Create(
	ctx context.Context,
	req *dto.CreateTransactionInvoiceRequest,
) (*dto.TransactionInvoiceResponse, error) {
	if req == nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_INVALID", "Transaction invoice request is required", ErrInvalidState)
	}
	transactionUUID := strings.TrimSpace(req.TransactionUUID)
	if transactionUUID == "" {
		return nil, ErrTransactionUUIDInvalid
	}

	transaction, err := f.transactionRepo.ByUUID(ctx, transactionUUID)
	if err != nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_TRANSACTION_LOOKUP_FAILED", "Failed to find transaction", err)
	}
	if transaction == nil {
		return nil, ErrTransactionNotFound
	}

	var created *models.TransactionInvoice
	err = repository.WithTransaction(ctx, f.db, func(txCtx context.Context) error {
		if err := repository.LockTransactionForUpdate(txCtx, transaction.ID); err != nil {
			return err
		}
		lockedTransaction, err := f.transactionRepo.ByID(txCtx, transaction.ID)
		if err != nil {
			return err
		}
		if lockedTransaction == nil {
			return ErrTransactionNotFound
		}
		if err := f.validateInvoiceCreation(txCtx, lockedTransaction); err != nil {
			return err
		}
		invoice, err := f.invoiceForTransaction(txCtx, req, lockedTransaction)
		if err != nil {
			return err
		}
		if err := f.invoiceRepo.Create(txCtx, invoice, transactionInvoiceItemsForRepository(invoice)); err != nil {
			if isTransactionInvoiceNumberConflict(err) {
				return ErrTransactionInvoiceNumberConflict
			}
			return err
		}
		created = invoice
		return nil
	})
	if err != nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_CREATE_FAILED", "Failed to create transaction invoice", err)
	}
	return transactionInvoiceResponse(created, transaction.UUID.String()), nil
}

// validateInvoiceCreation checks the locked transaction before inserting an invoice.
func (f *TransactionInvoiceFlowImpl) validateInvoiceCreation(ctx context.Context, transaction *models.Transaction) error {
	var metadata map[string]any
	if len(transaction.Metadata) > 0 {
		if err := json.Unmarshal(transaction.Metadata, &metadata); err != nil {
			return err
		}
	}
	if customerInvoiceUUIDFromMetadata(metadata) != nil {
		return ErrTransactionExternalInvoiceExists
	}
	invoice, err := f.invoiceRepo.ByTransactionID(ctx, transaction.ID)
	if err != nil {
		return err
	}
	if invoice != nil {
		return ErrTransactionInvoiceAlreadyExists
	}
	return nil
}

// GetByTransactionUUID returns only the active invoice. The repository/model
// soft-delete scope hides deleted invoices.
func (f *TransactionInvoiceFlowImpl) GetByTransactionUUID(
	ctx context.Context,
	transactionUUID string,
) (*dto.TransactionInvoiceResponse, error) {
	transaction, err := f.transactionRepo.ByUUID(ctx, strings.TrimSpace(transactionUUID))
	if err != nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_TRANSACTION_LOOKUP_FAILED", "Failed to find transaction", err)
	}
	if transaction == nil {
		return nil, ErrTransactionNotFound
	}
	invoice, err := f.invoiceRepo.ByTransactionID(ctx, transaction.ID)
	if err != nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_LOOKUP_FAILED", "Failed to find transaction invoice", err)
	}
	if invoice == nil {
		return nil, ErrTransactionInvoiceNotFound
	}
	return transactionInvoiceResponse(invoice, transaction.UUID.String()), nil
}

// Update preserves omitted fields, replaces explicitly supplied items, and
// persists the resulting invoice and line items atomically through the repo.
func (f *TransactionInvoiceFlowImpl) Update(
	ctx context.Context,
	transactionUUID string,
	req *dto.UpdateTransactionInvoiceRequest,
) (*dto.TransactionInvoiceResponse, error) {
	if req == nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_INVALID", "Transaction invoice request is required", ErrInvalidState)
	}
	transaction, err := f.transactionRepo.ByUUID(ctx, strings.TrimSpace(transactionUUID))
	if err != nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_TRANSACTION_LOOKUP_FAILED", "Failed to find transaction", err)
	}
	if transaction == nil {
		return nil, ErrTransactionNotFound
	}

	var updated *models.TransactionInvoice
	err = repository.WithTransaction(ctx, f.db, func(txCtx context.Context) error {
		if err := repository.LockTransactionForUpdate(txCtx, transaction.ID); err != nil {
			return err
		}
		existing, err := f.invoiceRepo.ByTransactionID(txCtx, transaction.ID)
		if err != nil {
			return err
		}
		if existing == nil {
			return ErrTransactionInvoiceNotFound
		}
		updated, err = applyTransactionInvoiceUpdate(existing, req)
		if err != nil {
			return err
		}
		if req.InvoiceNumber.Set && (req.InvoiceNumber.Value == nil || *req.InvoiceNumber.Value == 0 || *req.InvoiceNumber.Value > math.MaxInt64) {
			return ErrTransactionInvoiceNumberInvalid
		}
		if err := f.invoiceRepo.UpdateWithItems(txCtx, updated, transactionInvoiceItemsForRepository(updated), req.Items.Set, updated.InvoiceNumber != existing.InvoiceNumber); err != nil {
			if isTransactionInvoiceNumberConflict(err) {
				return ErrTransactionInvoiceNumberConflict
			}
			return err
		}
		persisted, err := f.invoiceRepo.ByTransactionID(txCtx, transaction.ID)
		if err != nil {
			return err
		}
		if persisted == nil {
			return ErrTransactionInvoiceNotFound
		}
		updated = persisted
		revision, err := invoiceresources.RevisionDigest(transactionInvoiceResponse(persisted, transaction.UUID.String()))
		if err != nil {
			return err
		}
		return f.pdfRepo.MarkObsoleteRevisions(txCtx, persisted.ID, revision)
	})
	if err != nil {
		return nil, NewBusinessError("TRANSACTION_INVOICE_UPDATE_FAILED", "Failed to update transaction invoice", err)
	}
	return transactionInvoiceResponse(updated, transaction.UUID.String()), nil
}

func isTransactionInvoiceNumberConflict(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "uk_transaction_invoices_invoice_number" {
		return true
	}
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == "23505" && pqErr.Constraint == "uk_transaction_invoices_invoice_number"
}

// SoftDelete hides the active invoice without changing the transaction or
// customer. The transaction lock keeps deletion serialized with future
// invoice writes and external-invoice linking.
func (f *TransactionInvoiceFlowImpl) SoftDelete(ctx context.Context, transactionUUID string) error {
	transaction, err := f.transactionRepo.ByUUID(ctx, strings.TrimSpace(transactionUUID))
	if err != nil {
		return NewBusinessError("TRANSACTION_INVOICE_TRANSACTION_LOOKUP_FAILED", "Failed to find transaction", err)
	}
	if transaction == nil {
		return ErrTransactionNotFound
	}

	err = repository.WithTransaction(ctx, f.db, func(txCtx context.Context) error {
		if err := repository.LockTransactionForUpdate(txCtx, transaction.ID); err != nil {
			return err
		}
		invoice, err := f.invoiceRepo.ByTransactionID(txCtx, transaction.ID)
		if err != nil {
			return err
		}
		if invoice == nil {
			return ErrTransactionInvoiceNotFound
		}
		if err := f.invoiceRepo.SoftDelete(txCtx, invoice.ID, invoice.DeletedAt.Time); err != nil {
			return err
		}
		return f.pdfRepo.MarkAllDeletePending(txCtx, invoice.ID)
	})
	if err != nil {
		return NewBusinessError("TRANSACTION_INVOICE_DELETE_FAILED", "Failed to delete transaction invoice", err)
	}
	return nil
}

// invoiceForTransaction loads the customer snapshot used for invoice defaults.
func (f *TransactionInvoiceFlowImpl) invoiceForTransaction(
	ctx context.Context,
	req *dto.CreateTransactionInvoiceRequest,
	transaction *models.Transaction,
) (*models.TransactionInvoice, error) {
	customer, err := f.customerRepo.ByID(ctx, transaction.CustomerID)
	if err != nil {
		return nil, err
	}
	if customer == nil {
		return nil, ErrCustomerNotFound
	}
	return buildTransactionInvoice(req, transaction, customer)
}
