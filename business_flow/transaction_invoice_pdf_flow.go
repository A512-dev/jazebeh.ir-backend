package businessflow

import (
	"context"
	"errors"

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
}

func NewTransactionInvoicePDFFlow(repository repository.TransactionInvoicePDFRepository, store *services.TransactionInvoicePDFStore, renderer services.TransactionInvoicePDFRenderer) *TransactionInvoicePDFFlow {
	return &TransactionInvoicePDFFlow{repository: repository, store: store, renderer: renderer}
}

// Render returns a ready PDF for the authorized snapshot, or renders on a miss.
func (flow *TransactionInvoicePDFFlow) Render(ctx context.Context, invoice *dto.TransactionInvoiceResponse) ([]byte, error) {
	revision, err := invoiceresources.RevisionDigest(invoice)
	if err != nil {
		return nil, err
	}
	metadata, err := flow.repository.FindReady(ctx, invoice.ID, revision)
	if err != nil {
		return nil, err
	}
	if metadata != nil {
		if metadata.FileSHA256 == nil {
			return nil, errors.New("ready transaction invoice PDF has no checksum")
		}
		return flow.store.Read(metadata.RelativePath, *metadata.FileSHA256)
	}
	return flow.renderer.Render(ctx, invoice)
}
