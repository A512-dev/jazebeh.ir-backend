package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const transactionInvoicePDFLockRetryInterval = 10 * time.Millisecond

// initializeLockFiles creates the persistent shared lock set. Files are never
// removed or replaced because flock coordination depends on stable inodes.
func (s *TransactionInvoicePDFStore) initializeLockFiles() error {
	locksDir := filepath.Join(s.root, ".locks")
	if err := os.MkdirAll(locksDir, 0o700); err != nil {
		return fmt.Errorf("create transaction invoice PDF lock directory: %w", err)
	}
	info, err := os.Lstat(locksDir)
	if err != nil {
		return fmt.Errorf("inspect transaction invoice PDF lock directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("transaction invoice PDF lock path is not a private directory")
	}
	if err := os.Chmod(locksDir, 0o700); err != nil {
		return fmt.Errorf("set transaction invoice PDF lock directory permissions: %w", err)
	}
	for index := 0; index < transactionInvoicePDFLockCount; index++ {
		path := lockFilePath(locksDir, index)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return fmt.Errorf("create transaction invoice PDF lock file: %w", err)
		}
		if err := file.Chmod(0o600); err != nil {
			_ = file.Close()
			return fmt.Errorf("set transaction invoice PDF lock file permissions: %w", err)
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("close transaction invoice PDF lock file: %w", err)
		}
	}
	if err := syncDirectory(locksDir); err != nil {
		return fmt.Errorf("sync transaction invoice PDF lock directory: %w", err)
	}
	return nil
}

// AcquireInvoiceLock obtains the persistent lock selected by invoice ID modulo
// 256. Waiting observes ctx cancellation and never blocks in flock itself.
func (s *TransactionInvoicePDFStore) AcquireInvoiceLock(
	ctx context.Context,
	invoiceID uint,
) (*TransactionInvoicePDFLock, error) {
	if ctx == nil {
		return nil, errors.New("transaction invoice PDF lock context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := lockFilePath(filepath.Join(s.root, ".locks"), int(invoiceID%transactionInvoicePDFLockCount))
	file, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open transaction invoice PDF lock file: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("set transaction invoice PDF lock file permissions: %w", err)
	}
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return nil, err
		}
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &TransactionInvoicePDFLock{file: file}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			_ = file.Close()
			return nil, fmt.Errorf("acquire transaction invoice PDF lock: %w", err)
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		timer := time.NewTimer(transactionInvoicePDFLockRetryInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			_ = file.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func lockFilePath(directory string, index int) string {
	return filepath.Join(directory, fmt.Sprintf("%03d.lock", index))
}

// TryInvoiceLock attempts the shared lock once without waiting.
func (s *TransactionInvoicePDFStore) TryInvoiceLock(invoiceID uint) (*TransactionInvoicePDFLock, error) {
	path := lockFilePath(filepath.Join(s.root, ".locks"), int(invoiceID%transactionInvoicePDFLockCount))
	file, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open transaction invoice PDF lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, nil
		}
		return nil, fmt.Errorf("acquire transaction invoice PDF lock: %w", err)
	}
	return &TransactionInvoicePDFLock{file: file}, nil
}

// TransactionInvoicePDFLock represents a held cross-process invoice lock.
type TransactionInvoicePDFLock struct {
	file *os.File
	once sync.Once
	err  error
}

// Release unlocks and closes the persistent lock file. It is safe to call more
// than once.
func (lock *TransactionInvoicePDFLock) Release() error {
	if lock == nil {
		return nil
	}
	lock.once.Do(func() {
		unlockErr := syscall.Flock(int(lock.file.Fd()), syscall.LOCK_UN)
		closeErr := lock.file.Close()
		lock.err = errors.Join(unlockErr, closeErr)
	})
	return lock.err
}
