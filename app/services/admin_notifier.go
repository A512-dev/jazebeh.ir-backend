package services

import (
	"context"
	"errors"
	"log"
	"time"
)

// AdminNotifier delivers an administrative message to the configured destination.
type AdminNotifier interface {
	NotifyAdmin(ctx context.Context, message string) error
}

// NotifyAdmin sends synchronously and reports unavailable delivery.
func NotifyAdmin(ctx context.Context, notifier AdminNotifier, message string) error {
	if notifier == nil {
		return ErrBaleAdminNotifierUnavailable
	}
	return notifier.NotifyAdmin(ctx, message)
}

// NotifyAdminAsync sends a best-effort message with a bounded background context.
// It does not log errors returned by the notifier, which may contain sensitive data.
func NotifyAdminAsync(logger *log.Logger, notifier AdminNotifier, message string) {
	if notifier == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := notifier.NotifyAdmin(ctx, message); err != nil && !errors.Is(err, ErrBaleAdminNotifierUnavailable) && logger != nil {
			logger.Print("bale admin notification failed")
		}
	}()
}
