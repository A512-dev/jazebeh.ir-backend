package scheduler

import (
	"context"
	"log"
	"time"
)

type TransactionInvoicePDFCleaner interface {
	Cleanup(context.Context, time.Time) error
}

// StartTransactionInvoicePDFCleanup runs cleanup immediately and every minute.
// Its stop function cancels the worker and waits for its current pass.
func StartTransactionInvoicePDFCleanup(parent context.Context, cleaner TransactionInvoicePDFCleaner) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := cleaner.Cleanup(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				log.Printf("Transaction invoice PDF cleanup failed: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
