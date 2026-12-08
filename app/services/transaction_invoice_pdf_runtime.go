package services

import (
	"context"
	"fmt"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
)

// TransactionInvoicePDFRuntime owns the storage and renderer components for
// the API server. Start it once during server initialization and close it
// after the HTTP server stops accepting requests.
type TransactionInvoicePDFRuntime struct {
	store    *TransactionInvoicePDFStore
	renderer *TransactionInvoicePDFService
}

func StartTransactionInvoicePDFRuntime(storageRoot, executablePath string) (*TransactionInvoicePDFRuntime, error) {
	store, err := NewTransactionInvoicePDFStore(storageRoot)
	if err != nil {
		return nil, fmt.Errorf("initialize transaction invoice PDF store: %w", err)
	}
	renderer, err := NewTransactionInvoicePDFService(executablePath)
	if err != nil {
		return nil, fmt.Errorf("initialize transaction invoice PDF renderer: %w", err)
	}
	return &TransactionInvoicePDFRuntime{store: store, renderer: renderer}, nil
}

func (runtime *TransactionInvoicePDFRuntime) Render(ctx context.Context, invoice *dto.TransactionInvoiceResponse) ([]byte, error) {
	return runtime.renderer.Render(ctx, invoice)
}

func (runtime *TransactionInvoicePDFRuntime) Store() *TransactionInvoicePDFStore {
	return runtime.store
}

func (runtime *TransactionInvoicePDFRuntime) Close() error {
	if runtime == nil || runtime.renderer == nil {
		return nil
	}
	return runtime.renderer.Close()
}
