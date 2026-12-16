package services

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

type adminNotifierFunc func(context.Context, string) error

func (f adminNotifierFunc) NotifyAdmin(ctx context.Context, message string) error {
	return f(ctx, message)
}

func TestNotifyAdminReturnsDeliveryResult(t *testing.T) {
	ctx := context.Background()
	if err := NotifyAdmin(ctx, nil, "hello"); !errors.Is(err, ErrBaleAdminNotifierUnavailable) {
		t.Fatalf("nil notifier error = %v", err)
	}
	if err := NotifyAdmin(ctx, NewMockBaleAdminNotifier(config.BaleAdminConfig{}), "hello"); !errors.Is(err, ErrBaleAdminNotifierUnavailable) {
		t.Fatalf("disabled notifier error = %v", err)
	}
	if err := NotifyAdmin(ctx, NewMockBaleAdminNotifier(config.BaleAdminConfig{Enabled: true}), "hello"); err != nil {
		t.Fatalf("enabled mock error = %v", err)
	}
	want := errors.New("send failed")
	notifier := adminNotifierFunc(func(context.Context, string) error { return want })
	if err := NotifyAdmin(ctx, notifier, "hello"); !errors.Is(err, want) {
		t.Fatalf("send error = %v, want %v", err, want)
	}
}

type adminLogWriter chan string

func (w adminLogWriter) Write(p []byte) (int, error) {
	w <- string(p)
	return len(p), nil
}

func TestNotifyAdminAsyncDoesNotBlockAndSanitizesFailure(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	logs := make(adminLogWriter, 1)
	notifier := adminNotifierFunc(func(ctx context.Context, message string) error {
		if _, ok := ctx.Deadline(); !ok {
			return errors.New("missing deadline")
		}
		close(started)
		<-release
		return errors.New("secret token and message")
	})
	NotifyAdminAsync(log.New(logs, "", 0), notifier, "hello")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("notification did not start")
	}
	close(release)
	select {
	case entry := <-logs:
		if !strings.Contains(entry, "notification failed") || strings.Contains(entry, "secret") {
			t.Fatalf("unsanitized or missing failure log: %q", entry)
		}
	case <-time.After(time.Second):
		t.Fatal("failure was not logged")
	}
}
