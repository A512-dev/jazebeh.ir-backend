package businessflow

import (
	"context"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type pdfMissRepository struct {
	repository.TransactionInvoicePDFRepository
}

func (pdfMissRepository) FindReady(context.Context, uint, string) (*models.TransactionInvoicePDF, error) {
	return nil, nil
}

func TestTransactionInvoicePDFQueueSaturation(t *testing.T) {
	flow := NewTransactionInvoicePDFFlow(pdfMissRepository{}, nil, nil, nil)
	for i := 0; i < cap(flow.waiting); i++ {
		flow.waiting <- struct{}{}
	}
	if _, err := flow.Render(context.Background(), &dto.TransactionInvoiceResponse{ID: 1}, 1); err == nil {
		t.Fatal("expected a full render queue to reject the request")
	}
}
