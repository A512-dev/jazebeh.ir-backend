package scheduler

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
)

const (
	defaultPayamBalanceMonitorInterval = 5 * time.Minute
	defaultPayamBalanceAlertMaxDelay   = time.Hour
	defaultPayamBalanceThresholdTomans = int64(100_000_000)
	maxPayamBalanceThresholdTomans     = int64(922_337_203_685_477_580)
)

type balanceClient interface {
	FetchBalance(context.Context) (int64, error)
}

type providerBalanceScheduler struct {
	adminNotifier services.AdminNotifier
	client        balanceClient
	providerName  string
	logPrefix     string

	logger *log.Logger

	interval      time.Duration
	thresholdRial int64
	maxAlertDelay time.Duration
	now           func() time.Time

	nextAlertAt time.Time
	alertLevel  int
}

// PayamBalanceScheduler monitors the provider account independently from
// campaign dispatch. Alert state is deliberately process-local: a scheduler
// restart sends a fresh immediate warning if the account remains low.
type PayamBalanceScheduler struct {
	*providerBalanceScheduler
}

func NewPayamBalanceScheduler(
	adminNotifier services.AdminNotifier,
	client PayamBalanceClient,
	logger *log.Logger,
	interval time.Duration,
	thresholdTomans int64,
	maxAlertDelay time.Duration,
) *PayamBalanceScheduler {
	return &PayamBalanceScheduler{providerBalanceScheduler: newProviderBalanceScheduler(
		adminNotifier,
		client,
		"PayamSMS",
		"payamsms",
		logger,
		interval,
		thresholdTomans,
		maxAlertDelay,
	)}
}

func newProviderBalanceScheduler(
	adminNotifier services.AdminNotifier,
	client balanceClient,
	providerName string,
	logPrefix string,
	logger *log.Logger,
	interval time.Duration,
	thresholdTomans int64,
	maxAlertDelay time.Duration,
) *providerBalanceScheduler {
	if logger == nil {
		logger = log.Default()
	}
	if interval <= 0 {
		interval = defaultPayamBalanceMonitorInterval
	}
	if thresholdTomans <= 0 || thresholdTomans > maxPayamBalanceThresholdTomans {
		thresholdTomans = defaultPayamBalanceThresholdTomans
	}
	if maxAlertDelay <= 0 {
		maxAlertDelay = defaultPayamBalanceAlertMaxDelay
	}
	if maxAlertDelay < interval {
		maxAlertDelay = interval
	}
	return &providerBalanceScheduler{
		adminNotifier: adminNotifier,
		client:        client,
		providerName:  providerName,
		logPrefix:     logPrefix,

		logger:        logger,
		interval:      interval,
		thresholdRial: thresholdTomans * 10,
		maxAlertDelay: maxAlertDelay,
		now:           time.Now,
	}
}

func (s *providerBalanceScheduler) Start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	s.logger.Printf(
		"%s balance monitor: started interval=%s threshold_tomans=%s max_alert_interval=%s",
		s.logPrefix,
		s.interval,
		formatPayamTomans(s.thresholdRial),
		s.maxAlertDelay,
	)
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		s.runOnce(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runOnce(ctx)
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (s *providerBalanceScheduler) runOnce(ctx context.Context) {
	if s.client == nil {
		s.logger.Printf("%s balance monitor: client is not configured", s.logPrefix)
		return
	}
	balanceRial, err := s.client.FetchBalance(ctx)
	if err != nil {
		s.logger.Printf("%s balance monitor: fetch failed: %v", s.logPrefix, err)
		return
	}
	if balanceRial >= s.thresholdRial {
		if s.alertLevel > 0 {
			s.logger.Printf("%s balance monitor: balance recovered balance_tomans=%s", s.logPrefix, formatPayamTomans(balanceRial))
		}
		s.alertLevel = 0
		s.nextAlertAt = time.Time{}
		return
	}

	now := s.now().UTC()
	if !s.nextAlertAt.IsZero() && now.Before(s.nextAlertAt) {
		return
	}

	message := fmt.Sprintf(
		"WARNING: %s balance is low: %s TMN (threshold: %s TMN).",
		s.providerName,
		formatPayamTomans(balanceRial),
		formatPayamTomans(s.thresholdRial),
	)
	if err := s.sendWarning(ctx, message); err != nil {
		s.logger.Printf("%s balance monitor: warning notification failed: %v", s.logPrefix, err)
		return
	}

	delay := retryBackoffDelay(s.alertLevel, s.interval, s.maxAlertDelay)
	s.alertLevel++
	s.nextAlertAt = now.Add(delay)
	s.logger.Printf(
		"%s balance monitor: low balance warning sent balance_tomans=%s next_alert_at=%s",
		s.logPrefix,
		formatPayamTomans(balanceRial),
		s.nextAlertAt.Format(time.RFC3339),
	)
}

func (s *providerBalanceScheduler) sendWarning(ctx context.Context, message string) error {
	return services.NotifyAdmin(ctx, s.adminNotifier, message)
}

func formatPayamTomans(rials int64) string {
	tomans, remainder := rials/10, rials%10
	if remainder == 0 {
		return fmt.Sprintf("%d", tomans)
	}
	return fmt.Sprintf("%d.%d", tomans, remainder)
}
