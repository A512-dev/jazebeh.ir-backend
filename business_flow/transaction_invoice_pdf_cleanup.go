package businessflow

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

// Cleanup removes expired staging files and PDFs marked for deletion. Each
// candidate is rechecked under the same invoice lock used by publication.
func (flow *TransactionInvoicePDFFlow) Cleanup(ctx context.Context, now time.Time) error {
	cutoff := now.Add(-2 * time.Minute)
	candidates, err := flow.repository.ListCleanupCandidates(ctx, cutoff, 100)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if candidate == nil {
			continue
		}
		if err := flow.cleanupPDF(ctx, candidate, cutoff); err != nil {
			log.Printf("Transaction invoice PDF cleanup failed for %s: %v", candidate.ID, err)
		}
	}
	return nil
}

func (flow *TransactionInvoicePDFFlow) cleanupPDF(ctx context.Context, candidate *models.TransactionInvoicePDF, cutoff time.Time) error {
	lock, err := flow.store.TryInvoiceLock(candidate.InvoiceID)
	if err != nil || lock == nil {
		return err
	}
	defer lock.Release()
	current, err := flow.repository.ByID(ctx, candidate.ID)
	if err != nil || current == nil {
		return err
	}
	if current.InvoiceID != candidate.InvoiceID {
		return fmt.Errorf("invoice PDF metadata invoice ID changed")
	}
	if current.Status != models.TransactionInvoicePDFDeletePending && !(current.Status == models.TransactionInvoicePDFStaging && current.UpdatedAt.Before(cutoff)) {
		return nil
	}
	if current.RelativePath != flow.store.RelativePath(current.InvoiceID, current.ID) {
		return fmt.Errorf("invoice PDF metadata path is invalid")
	}
	if err := flow.store.Remove(current.RelativePath); err != nil {
		return err
	}
	return flow.repository.DeleteCleanupCandidate(ctx, current.ID, cutoff)
}
