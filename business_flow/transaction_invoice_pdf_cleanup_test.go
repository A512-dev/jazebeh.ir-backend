package businessflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
)

type pdfCleanupRepositoryStub struct {
	repository.TransactionInvoicePDFRepository
	row *models.TransactionInvoicePDF
}

func (r *pdfCleanupRepositoryStub) ListCleanupCandidates(context.Context, time.Time, int) ([]*models.TransactionInvoicePDF, error) {
	return []*models.TransactionInvoicePDF{r.row}, nil
}
func (r *pdfCleanupRepositoryStub) ByID(context.Context, uuid.UUID) (*models.TransactionInvoicePDF, error) {
	return r.row, nil
}
func (r *pdfCleanupRepositoryStub) DeleteCleanupCandidate(context.Context, uuid.UUID, time.Time) error {
	r.row = nil
	return nil
}

func TestTransactionInvoicePDFCleanupRetriesAfterRemovalError(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf")
	store, err := services.NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	path, _, err := store.Write(7, id, strings.NewReader("%PDF-1.7\nfixture"))
	if err != nil {
		t.Fatal(err)
	}
	repo := &pdfCleanupRepositoryStub{row: &models.TransactionInvoicePDF{ID: id, InvoiceID: 7, RelativePath: "../invalid", Status: models.TransactionInvoicePDFDeletePending}}
	flow := NewTransactionInvoicePDFFlow(repo, store, nil, nil)
	if err := flow.Cleanup(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if repo.row == nil {
		t.Fatal("metadata removed after file removal failed")
	}
	repo.row.RelativePath = path
	lock, err := store.AcquireInvoiceLock(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.Cleanup(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if repo.row == nil {
		t.Fatal("metadata removed while invoice lock was held")
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if err := flow.Cleanup(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if repo.row != nil {
		t.Fatal("metadata retained after successful cleanup")
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); !os.IsNotExist(err) {
		t.Fatalf("PDF remains after cleanup: %v", err)
	}
}
