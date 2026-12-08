package services

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
