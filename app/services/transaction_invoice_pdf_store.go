package services

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const transactionInvoicePDFSignature = "%PDF-"
const transactionInvoicePDFLockCount = 256

// ErrTransactionInvoicePDFCorrupt identifies invalid saved PDF data.
var ErrTransactionInvoicePDFCorrupt = errors.New("transaction invoice PDF is corrupt")

// TransactionInvoicePDFStore reads and atomically publishes private invoice
// PDFs below one configured storage root.
type TransactionInvoicePDFStore struct{ root string }

func NewTransactionInvoicePDFStore(root string) (*TransactionInvoicePDFStore, error) {
	if err := ValidateTransactionInvoicePDFStorageRoot(root); err != nil {
		return nil, err
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve transaction invoice PDF storage root: %w", err)
	}
	absoluteRoot, err = filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve transaction invoice PDF storage root: %w", err)
	}
	store := &TransactionInvoicePDFStore{root: absoluteRoot}
	if err := store.initializeLockFiles(); err != nil {
		return nil, err
	}
	return store, nil
}

// RelativePath returns the canonical relative path for a PDF metadata ID.
func (s *TransactionInvoicePDFStore) RelativePath(invoiceID uint, pdfID uuid.UUID) string {
	return filepath.ToSlash(filepath.Join(strconv.FormatUint(uint64(invoiceID), 10), pdfID.String()+".pdf"))
}

// Write publishes one PDF through a synced temporary file and atomic rename.
// The caller must hold the shared lock for invoiceID while publishing.
func (s *TransactionInvoicePDFStore) Write(
	invoiceID uint,
	pdfID uuid.UUID,
	content io.Reader,
) (relativePath, checksum string, err error) {
	if content == nil {
		return "", "", errors.New("transaction invoice PDF content is required")
	}
	if invoiceID == 0 || pdfID == uuid.Nil {
		return "", "", errors.New("transaction invoice PDF identifiers are required")
	}
	dir := filepath.Join(s.root, strconv.FormatUint(uint64(invoiceID), 10))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("create transaction invoice PDF directory: %w", err)
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return "", "", fmt.Errorf("inspect transaction invoice PDF directory: %w", err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New("transaction invoice PDF path is not a private directory")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("set transaction invoice PDF directory permissions: %w", err)
	}

	relativePath = s.RelativePath(invoiceID, pdfID)
	finalPath := filepath.Join(dir, pdfID.String()+".pdf")
	temporaryPath := filepath.Join(dir, "."+pdfID.String()+".tmp")
	file, err := os.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", "", fmt.Errorf("create temporary transaction invoice PDF: %w", err)
	}
	temporaryExists := true
	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); err == nil && closeErr != nil {
				err = fmt.Errorf("close temporary transaction invoice PDF: %w", closeErr)
			}
		}
		if temporaryExists {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return "", "", fmt.Errorf("set temporary transaction invoice PDF permissions: %w", err)
	}

	checksumHash := sha256.New()
	prefix := make([]byte, len(transactionInvoicePDFSignature))
	prefixLength := 0
	writer := io.MultiWriter(file, checksumHash, prefixWriter{buffer: prefix, written: &prefixLength})
	if _, err := io.Copy(writer, content); err != nil {
		return "", "", fmt.Errorf("write temporary transaction invoice PDF: %w", err)
	}
	if prefixLength != len(prefix) || string(prefix) != transactionInvoicePDFSignature {
		return "", "", errors.New("transaction invoice PDF has an invalid signature")
	}
	if err := file.Sync(); err != nil {
		return "", "", fmt.Errorf("sync temporary transaction invoice PDF: %w", err)
	}
	if err := file.Close(); err != nil {
		closed = true
		return "", "", fmt.Errorf("close temporary transaction invoice PDF: %w", err)
	}
	closed = true
	if err := os.Rename(temporaryPath, finalPath); err != nil {
		return "", "", fmt.Errorf("publish transaction invoice PDF: %w", err)
	}
	temporaryExists = false
	if err := syncDirectory(dir); err != nil {
		return "", "", fmt.Errorf("sync transaction invoice PDF directory: %w", err)
	}
	return relativePath, hex.EncodeToString(checksumHash.Sum(nil)), nil
}

// Read returns a stored PDF only when its signature and SHA-256 match metadata.
func (s *TransactionInvoicePDFStore) Read(relativePath, expectedSHA256 string) ([]byte, error) {
	fullPath, err := s.resolveExistingPath(relativePath)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("read transaction invoice PDF: %w", err)
	}
	if len(content) < len(transactionInvoicePDFSignature) || string(content[:len(transactionInvoicePDFSignature)]) != transactionInvoicePDFSignature {
		return nil, fmt.Errorf("%w: invalid signature", ErrTransactionInvoicePDFCorrupt)
	}
	expected, err := hex.DecodeString(expectedSHA256)
	if err != nil || len(expected) != sha256.Size {
		return nil, fmt.Errorf("%w: invalid checksum", ErrTransactionInvoicePDFCorrupt)
	}
	actual := sha256.Sum256(content)
	if !equalBytes(actual[:], expected) {
		return nil, fmt.Errorf("%w: checksum mismatch", ErrTransactionInvoicePDFCorrupt)
	}
	return content, nil
}

// Remove removes the final file and its matching temporary file. Missing files
// are accepted so cleanup can safely retry after an interrupted removal.
func (s *TransactionInvoicePDFStore) Remove(relativePath string) error {
	fullPath, err := s.resolvePathForRemoval(relativePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	dir := filepath.Dir(fullPath)
	base := filepath.Base(fullPath)
	temporaryPath := filepath.Join(dir, "."+strings.TrimSuffix(base, ".pdf")+".tmp")
	for _, path := range []string{temporaryPath, fullPath} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove transaction invoice PDF file: %w", err)
		}
	}
	if err := syncDirectory(dir); err != nil {
		return fmt.Errorf("sync transaction invoice PDF directory after removal: %w", err)
	}
	return nil
}

func (s *TransactionInvoicePDFStore) resolveExistingPath(relativePath string) (string, error) {
	path, err := s.cleanStoredPath(relativePath)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve stored transaction invoice PDF path: %w", err)
	}
	if !isWithinDirectory(s.root, resolved) {
		return "", errors.New("stored transaction invoice PDF path escapes storage root")
	}
	return resolved, nil
}

func (s *TransactionInvoicePDFStore) resolvePathForRemoval(relativePath string) (string, error) {
	path, err := s.cleanStoredPath(relativePath)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("resolve stored transaction invoice PDF directory: %w", err)
	}
	if !isWithinDirectory(s.root, parent) {
		return "", errors.New("stored transaction invoice PDF path escapes storage root")
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func (s *TransactionInvoicePDFStore) cleanStoredPath(relativePath string) (string, error) {
	if relativePath == "" || filepath.IsAbs(relativePath) {
		return "", errors.New("stored transaction invoice PDF path must be relative")
	}
	clean := filepath.Clean(filepath.FromSlash(relativePath))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("stored transaction invoice PDF path escapes storage root")
	}
	path := filepath.Join(s.root, clean)
	if !isWithinDirectory(s.root, path) {
		return "", errors.New("stored transaction invoice PDF path escapes storage root")
	}
	return path, nil
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func isWithinDirectory(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}

type prefixWriter struct {
	buffer  []byte
	written *int
}

func (w prefixWriter) Write(value []byte) (int, error) {
	remaining := len(w.buffer) - *w.written
	if remaining > 0 {
		count := len(value)
		if count > remaining {
			count = remaining
		}
		copy(w.buffer[*w.written:], value[:count])
		*w.written += count
	}
	return len(value), nil
}
