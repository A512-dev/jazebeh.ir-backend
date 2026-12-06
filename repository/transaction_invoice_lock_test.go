package repository

import (
	"context"
	"testing"
)

func TestLockTransactionForUpdateRequiresTransaction(t *testing.T) {
	if err := LockTransactionForUpdate(context.Background(), 1); err == nil {
		t.Fatal("expected an error when locking without a database transaction")
	}
}
