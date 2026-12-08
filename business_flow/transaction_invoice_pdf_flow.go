package businessflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/google/uuid"
)

var errInvoicePDFRevisionChanged = errors.New("invoice PDF revision changed during rendering")

// TransactionInvoicePDFFlow coordinates PDF metadata, file storage and rendering.
type TransactionInvoicePDFFlow struct {
	repository repository.TransactionInvoicePDFRepository
	store      *services.TransactionInvoicePDFStore
	renderer   services.TransactionInvoicePDFRenderer
	invoices   TransactionInvoiceFlow
	waiting    chan struct{}
}

func NewTransactionInvoicePDFFlow(repository repository.TransactionInvoicePDFRepository, store *services.TransactionInvoicePDFStore, renderer services.TransactionInvoicePDFRenderer, invoices TransactionInvoiceFlow) *TransactionInvoicePDFFlow {
	return &TransactionInvoicePDFFlow{repository: repository, store: store, renderer: renderer, invoices: invoices, waiting: make(chan struct{}, 9)}
}

// Render returns a ready PDF for the authorized snapshot, or renders on a miss.
func (flow *TransactionInvoicePDFFlow) Render(ctx context.Context, invoice *dto.TransactionInvoiceResponse, customerID uint) ([]byte, error) {
	revision, err := invoiceresources.RevisionDigest(invoice)
	if err != nil {
		return nil, err
	}
	metadata, err := flow.repository.FindReady(ctx, invoice.ID, revision)
	if err != nil {
		return nil, err
	}
	if metadata != nil && metadata.FileSHA256 != nil {
		pdf, readErr := flow.store.Read(metadata.RelativePath, *metadata.FileSHA256)
		if readErr == nil {
			return pdf, nil
		}
		if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, services.ErrTransactionInvoicePDFCorrupt) {
			return nil, readErr
		}
	}
	select {
	case flow.waiting <- struct{}{}:
		defer func() { <-flow.waiting }()
	default:
		return nil, errors.New("transaction invoice PDF render queue is full")
	}
	changedRetries := 0
	for {
		lock, err := flow.store.AcquireInvoiceLock(ctx, invoice.ID)
		if err != nil {
			return nil, err
		}
		latest, err := flow.invoices.GetForCustomerByTransactionUUID(ctx, invoice.TransactionUUID, customerID)
		if err != nil {
			_ = lock.Release()
			return nil, err
		}
		if latest.ID != invoice.ID {
			if err := lock.Release(); err != nil {
				return nil, err
			}
			invoice = latest
			continue
		}
		invoice = latest
		revision, err = invoiceresources.RevisionDigest(invoice)
		if err != nil {
			_ = lock.Release()
			return nil, err
		}
		metadata, err = flow.repository.FindReady(ctx, invoice.ID, revision)
		if err != nil {
			_ = lock.Release()
			return nil, err
		}
		if metadata != nil {
			if metadata.FileSHA256 != nil {
				pdf, readErr := flow.store.Read(metadata.RelativePath, *metadata.FileSHA256)
				if readErr == nil {
					if err := lock.Release(); err != nil {
						return nil, err
					}
					return pdf, nil
				}
				if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, services.ErrTransactionInvoicePDFCorrupt) {
					_ = lock.Release()
					return nil, readErr
				}
			}
			if err := flow.repository.MarkDeletePending(ctx, metadata.ID); err != nil {
				_ = lock.Release()
				return nil, err
			}
		}
		pdf, renderErr := flow.renderAndPublish(ctx, invoice, customerID, revision)
		unlockErr := lock.Release()
		if errors.Is(renderErr, errInvoicePDFRevisionChanged) && changedRetries == 0 {
			if unlockErr != nil {
				return nil, unlockErr
			}
			changedRetries++
			invoice, err = flow.invoices.GetForCustomerByTransactionUUID(ctx, invoice.TransactionUUID, customerID)
			if err != nil {
				return nil, err
			}
			continue
		}
		if renderErr == nil && unlockErr != nil {
			return nil, unlockErr
		}
		return pdf, renderErr
	}
}

func (flow *TransactionInvoicePDFFlow) renderAndPublish(ctx context.Context, invoice *dto.TransactionInvoiceResponse, customerID uint, revision string) ([]byte, error) {
	pdf, err := flow.renderer.Render(ctx, invoice)
	if err != nil {
		return nil, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	path := flow.store.RelativePath(invoice.ID, id)
	staged := &models.TransactionInvoicePDF{ID: id, InvoiceID: invoice.ID, RevisionDigest: revision, RelativePath: path, Status: models.TransactionInvoicePDFStaging}
	if err := flow.repository.CreateStaging(ctx, staged); err != nil {
		return nil, err
	}
	promoted := false
	defer func() {
		if !promoted {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = flow.repository.MarkDeletePending(cleanupCtx, id)
		}
	}()
	writtenPath, checksum, err := flow.store.Write(invoice.ID, id, bytes.NewReader(pdf))
	if err != nil {
		return nil, err
	}
	if writtenPath != path {
		return nil, fmt.Errorf("published invoice PDF path does not match staged metadata")
	}
	err = flow.invoices.WithCustomerInvoiceSnapshot(ctx, invoice.TransactionUUID, customerID, func(txCtx context.Context, latest *dto.TransactionInvoiceResponse) error {
		latestRevision, err := invoiceresources.RevisionDigest(latest)
		if err != nil {
			return err
		}
		if latest.ID != invoice.ID || latestRevision != revision {
			return errInvoicePDFRevisionChanged
		}
		return flow.repository.PromoteStaged(txCtx, id, checksum)
	})
	if err != nil {
		return nil, err
	}
	promoted = true
	return pdf, nil
}
