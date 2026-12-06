package scheduler

import (
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

// CandooBalanceScheduler monitors the Candoo account independently from campaign dispatch.
type CandooBalanceScheduler struct {
	*providerBalanceScheduler
}

func NewCandooBalanceScheduler(
	client CandooBalanceClient,
	notifier NotificationSender,
	adminCfg config.AdminConfig,
	logger *log.Logger,
	interval time.Duration,
	thresholdTomans int64,
	maxAlertDelay time.Duration,
) *CandooBalanceScheduler {
	return &CandooBalanceScheduler{providerBalanceScheduler: newProviderBalanceScheduler(
		client,
		"Candoo",
		"candoo",
		notifier,
		adminCfg,
		logger,
		interval,
		thresholdTomans,
		maxAlertDelay,
	)}
}
