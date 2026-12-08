package handlers

import (
	"context"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
)

// DirectTransactionInvoicePDFRenderer adapts the renderer until saved revisions are wired.
type DirectTransactionInvoicePDFRenderer struct {
	renderer services.TransactionInvoicePDFRenderer
}

func NewDirectTransactionInvoicePDFRenderer(renderer services.TransactionInvoicePDFRenderer) *DirectTransactionInvoicePDFRenderer {
	return &DirectTransactionInvoicePDFRenderer{renderer: renderer}
}

func (renderer *DirectTransactionInvoicePDFRenderer) Render(ctx context.Context, invoice *dto.TransactionInvoiceResponse, _ uint) ([]byte, error) {
	return renderer.renderer.Render(ctx, invoice)
}
