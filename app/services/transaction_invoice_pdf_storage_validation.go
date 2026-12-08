package services

import (
	"fmt"
	"os"
	"strings"
)

// ValidateTransactionInvoicePDFStorageRoot creates the configured directory
// and checks that the running process can write to it.
func ValidateTransactionInvoicePDFStorageRoot(root string) error {
	root = strings.TrimSpace(root)
	if root == "" {
		return fmt.Errorf("transaction invoice PDF storage root is required")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("create transaction invoice PDF storage root: %w", err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return fmt.Errorf("set transaction invoice PDF storage root permissions: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("inspect transaction invoice PDF storage root: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("transaction invoice PDF storage root is not a directory")
	}
	probe, err := os.CreateTemp(root, ".startup-write-check-*")
	if err != nil {
		return fmt.Errorf("transaction invoice PDF storage root is not writable: %w", err)
	}
	probePath := probe.Name()
	if err := probe.Chmod(0o600); err != nil {
		_ = probe.Close()
		_ = os.Remove(probePath)
		return fmt.Errorf("set transaction invoice PDF storage check permissions: %w", err)
	}
	if err := probe.Close(); err != nil {
		_ = os.Remove(probePath)
		return fmt.Errorf("close transaction invoice PDF storage check: %w", err)
	}
	if err := os.Remove(probePath); err != nil {
		return fmt.Errorf("remove transaction invoice PDF storage check: %w", err)
	}
	return nil
}
