package businessflow

import (
	"context"
	"errors"
	"os"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
)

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
		pdf, renderErr := flow.renderer.Render(ctx, invoice)
		if err := lock.Release(); renderErr == nil && err != nil {
			return nil, err
		}
		return pdf, renderErr
	}
}
