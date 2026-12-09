package scheduler

import (
	"context"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

func TestCandooBalanceSchedulerWarnsWithProviderName(t *testing.T) {
	client := &stubPayamBalanceClient{balance: 999_999_999}
	notifier := &stubBalanceNotifier{}
	s := NewCandooBalanceScheduler(
		client,
		notifier,
		config.AdminConfig{Mobiles: []string{"989121234567"}},
		log.New(io.Discard, "", 0),
		5*time.Minute,
		100_000_000,
		time.Hour,
	)

	s.runOnce(context.Background())
	if notifier.calls != 1 {
		t.Fatalf("warning calls = %d, want 1", notifier.calls)
	}
	message := notifier.messages[0]
	if !strings.Contains(message, "WARNING: Candoo balance is low: 99999999.9 TMN") || strings.Contains(message, "PayamSMS") {
		t.Fatalf("warning message = %q", message)
	}
}
