package scheduler

import (
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
)

// CandooBalanceScheduler monitors the Candoo account independently from campaign dispatch.
type CandooBalanceScheduler struct {
	*providerBalanceScheduler
}

func NewCandooBalanceScheduler(
	adminNotifier services.AdminNotifier,
	client CandooBalanceClient,
	logger *log.Logger,
	interval time.Duration,
	thresholdTomans int64,
	maxAlertDelay time.Duration,
) *CandooBalanceScheduler {
	return &CandooBalanceScheduler{providerBalanceScheduler: newProviderBalanceScheduler(
		adminNotifier,
		client,
		"Candoo",
		"candoo",
		logger,
		interval,
		thresholdTomans,
		maxAlertDelay,
	)}
}
