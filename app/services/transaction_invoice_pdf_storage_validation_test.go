package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateTransactionInvoicePDFStorageRootCreatesPrivateWritableDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "transaction-invoice-pdfs")
	if err := ValidateTransactionInvoicePDFStorageRoot(root); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("storage root permissions = %#o, want 0700", got)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("startup validation left %d temporary entries in storage root", len(entries))
	}
}

func TestValidateTransactionInvoicePDFStorageRootRejectsFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(root, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTransactionInvoicePDFStorageRoot(root); err == nil {
		t.Fatal("expected file path to be rejected as a storage root")
	}
}
