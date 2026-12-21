package scheduler

import (
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"log"
	"time"
)

type PersiaFavaBalanceScheduler struct{ *providerBalanceScheduler }

func NewPersiaFavaBalanceScheduler(n services.AdminNotifier, c PersiaFavaBalanceClient, l *log.Logger, interval time.Duration, threshold int64, max time.Duration) *PersiaFavaBalanceScheduler {
	return &PersiaFavaBalanceScheduler{newProviderBalanceScheduler(n, c, "PersiaFava", "persiafava", l, interval, threshold, max)}
}
