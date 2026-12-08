package businessflow

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
)

type pdfMissRepository struct {
	repository.TransactionInvoicePDFRepository
}

type pdfPublicationRepository struct {
	repository.TransactionInvoicePDFRepository
	row *models.TransactionInvoicePDF
}

func (r *pdfPublicationRepository) FindReady(_ context.Context, invoiceID uint, revision string) (*models.TransactionInvoicePDF, error) {
	if r.row != nil && r.row.Status == models.TransactionInvoicePDFReady && r.row.InvoiceID == invoiceID && r.row.RevisionDigest == revision {
		return r.row, nil
	}
	return nil, nil
}
func (r *pdfPublicationRepository) CreateStaging(_ context.Context, row *models.TransactionInvoicePDF) error {
	r.row = row
	return nil
}
func (r *pdfPublicationRepository) PromoteStaged(_ context.Context, id uuid.UUID, checksum string) error {
	if r.row.ID != id {
		return errors.New("unexpected metadata ID")
	}
	r.row.FileSHA256 = &checksum
	r.row.Status = models.TransactionInvoicePDFReady
	return nil
}
func (r *pdfPublicationRepository) MarkDeletePending(_ context.Context, id uuid.UUID) error {
	if r.row.ID == id {
		r.row.Status = models.TransactionInvoicePDFDeletePending
	}
	return nil
}

type pdfInvoiceSnapshotStub struct {
	TransactionInvoiceFlow
	snapshot *dto.TransactionInvoiceResponse
}

func (s *pdfInvoiceSnapshotStub) GetForCustomerByTransactionUUID(context.Context, string, uint) (*dto.TransactionInvoiceResponse, error) {
	return s.snapshot, nil
}
func (s *pdfInvoiceSnapshotStub) WithCustomerInvoiceSnapshot(ctx context.Context, _ string, _ uint, fn func(context.Context, *dto.TransactionInvoiceResponse) error) error {
	return fn(ctx, s.snapshot)
}

type pdfRendererStub struct{ calls int }

func (r *pdfRendererStub) Render(context.Context, *dto.TransactionInvoiceResponse) ([]byte, error) {
	r.calls++
	return []byte("%PDF-1.7\nfixture"), nil
}

func TestTransactionInvoicePDFPublishesAndReusesReadyRevision(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf")
	store, err := services.NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	repo := &pdfPublicationRepository{}
	invoice := &dto.TransactionInvoiceResponse{ID: 5, TransactionUUID: "transaction"}
	invoices := &pdfInvoiceSnapshotStub{snapshot: invoice}
	renderer := &pdfRendererStub{}
	flow := NewTransactionInvoicePDFFlow(repo, store, renderer, invoices)
	first, err := flow.Render(context.Background(), invoice, 1)
	if err != nil {
		t.Fatal(err)
	}
	if repo.row == nil || repo.row.Status != models.TransactionInvoicePDFReady {
		t.Fatal("PDF metadata was not promoted")
	}
	reopened, err := services.NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewTransactionInvoicePDFFlow(repo, reopened, renderer, invoices).Render(context.Background(), invoice, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) || renderer.calls != 1 {
		t.Fatalf("PDF reused=%t renderer calls=%d", bytes.Equal(first, second), renderer.calls)
	}
}

func TestTransactionInvoicePDFRetiresStagedRevisionWhenInvoiceChanges(t *testing.T) {
	store, err := services.NewTransactionInvoicePDFStore(filepath.Join(t.TempDir(), "pdf"))
	if err != nil {
		t.Fatal(err)
	}
	repo := &pdfPublicationRepository{}
	old := &dto.TransactionInvoiceResponse{ID: 5, InvoiceNumber: 1, TransactionUUID: "transaction"}
	changed := &dto.TransactionInvoiceResponse{ID: 5, InvoiceNumber: 2, TransactionUUID: "transaction"}
	flow := NewTransactionInvoicePDFFlow(repo, store, &pdfRendererStub{}, &pdfInvoiceSnapshotStub{snapshot: changed})
	if _, err := flow.renderAndPublish(context.Background(), old, 1, "old-revision"); !errors.Is(err, errInvoicePDFRevisionChanged) {
		t.Fatalf("error = %v, want revision changed", err)
	}
	if repo.row == nil || repo.row.Status != models.TransactionInvoicePDFDeletePending {
		t.Fatal("stale staged PDF was not retired")
	}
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
