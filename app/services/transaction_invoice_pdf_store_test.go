package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTransactionInvoicePDFStoreSharesPublishedBytes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf-store")
	firstStore, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	secondStore, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}

	invoiceID := uint(42)
	pdfID := uuid.New()
	want := []byte("%PDF-1.7\nprivate invoice bytes")
	path, checksum, err := firstStore.Write(invoiceID, pdfID, bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	got, err := secondStore.Read(path, checksum)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("second store returned different PDF bytes")
	}

	fileInfo, err := os.Stat(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("PDF file permissions = %#o, want 0600", got)
	}
	directoryInfo, err := os.Stat(filepath.Dir(filepath.Join(root, filepath.FromSlash(path))))
	if err != nil {
		t.Fatal(err)
	}
	if got := directoryInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("invoice directory permissions = %#o, want 0700", got)
	}
}

func TestTransactionInvoicePDFStoreRejectsCorruptFilesAndPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf-store")
	store, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	path, checksum, err := store.Write(7, uuid.New(), strings.NewReader("%PDF-1.7\nvalid"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(path, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected checksum mismatch to be rejected")
	}
	if _, err := store.Read("../outside.pdf", checksum); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}

	fullPath := filepath.Join(root, filepath.FromSlash(path))
	corrupt := []byte("NOTPDF bytes")
	if err := os.WriteFile(fullPath, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	corruptHash := sha256.Sum256(corrupt)
	if _, err := store.Read(path, hex.EncodeToString(corruptHash[:])); err == nil {
		t.Fatal("expected corrupt PDF signature to be rejected")
	}
}

func TestTransactionInvoicePDFStoreFailedWriteLeavesNoFinalOrTemporaryFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf-store")
	store, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	pdfID := uuid.New()
	reader := &failAfterPrefixReader{prefix: []byte("%PDF-1.7 partial"), err: errors.New("simulated interrupted write")}
	if _, _, err := store.Write(99, pdfID, reader); err == nil {
		t.Fatal("expected interrupted write to fail")
	}
	entries, err := os.ReadDir(filepath.Join(root, "99"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("interrupted write left %d files", len(entries))
	}
	if _, err := os.Stat(filepath.Join(root, "99", pdfID.String()+".pdf")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("final file exists after interrupted write: %v", err)
	}
}

func TestTransactionInvoicePDFStoreRemoveDeletesFinalAndTemporaryFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf-store")
	store, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	pdfID := uuid.New()
	path, _, err := store.Write(11, pdfID, strings.NewReader("%PDF-1.7\ncontent"))
	if err != nil {
		t.Fatal(err)
	}
	temporaryPath := filepath.Join(root, "11", "."+pdfID.String()+".tmp")
	if err := os.WriteFile(temporaryPath, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("final file still exists: %v", err)
	}
	if _, err := os.Stat(temporaryPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary file still exists: %v", err)
	}
}

func TestTransactionInvoicePDFStoreLockWaitObservesCancellation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf-store")
	firstStore, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	secondStore, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := firstStore.AcquireInvoiceLock(context.Background(), 17)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := secondStore.AcquireInvoiceLock(ctx, 17+transactionInvoicePDFLockCount)
		done <- err
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("lock wait error = %v, want context canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("lock wait did not stop after context cancellation")
	}
}

func TestTransactionInvoicePDFStoreLocksArePersistentAndReusable(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pdf-store")
	store, err := NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(root, ".locks", "001.lock")
	info, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("lock file permissions = %#o, want 0600", got)
	}
	lockFiles, err := os.ReadDir(filepath.Join(root, ".locks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(lockFiles) != transactionInvoicePDFLockCount {
		t.Fatalf("persistent lock file count = %d, want %d", len(lockFiles), transactionInvoicePDFLockCount)
	}
	first, err := store.AcquireInvoiceLock(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	second, err := store.AcquireInvoiceLock(context.Background(), 1+transactionInvoicePDFLockCount)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("persistent lock file disappeared: %v", err)
	}
}

type failAfterPrefixReader struct {
	prefix []byte
	err    error
	done   bool
}

func (r *failAfterPrefixReader) Read(buffer []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	count := copy(buffer, r.prefix)
	if count != len(r.prefix) {
		return count, io.ErrShortBuffer
	}
	return count, nil
}
