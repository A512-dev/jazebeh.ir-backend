package scheduler

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
)

// adminNotifyTimeout bounds a single best-effort admin notification so a slow
// or stuck notifier cannot leak goroutines indefinitely.
const adminNotifyTimeout = 30 * time.Second

// AdminNotifier delivers best-effort admin alerts to a Bale group. It is
// implemented by services.BaleAdminNotifier.
type AdminNotifier interface {
	NotifyAdmin(ctx context.Context, message string) error
}

// notifyAdminAsync starts a best-effort admin notification without blocking the
// caller. A nil or disabled notifier is ignored, and a failed send is logged
// without exposing credentials.
func notifyAdminAsync(logger *log.Logger, notifier AdminNotifier, message string) {
	if notifier == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), adminNotifyTimeout)
		defer cancel()
		if err := notifier.NotifyAdmin(ctx, message); err != nil {
			if errors.Is(err, services.ErrBaleAdminNotifierUnavailable) {
				return
			}
			if logger != nil {
				logger.Printf("bale admin notification failed: err=%v", err)
			}
		}
	}()
}
