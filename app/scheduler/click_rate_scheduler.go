package scheduler

import (
	"context"
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	clickRateCursor           = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_rate_backfill_cursor", Help: "Last historical click ID processed."})
	clickRateTarget           = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_rate_backfill_target", Help: "Historical click ID cutoff captured at migration."})
	clickRateBackfillComplete = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_rate_backfill_complete", Help: "One when the historical cursor has reached its fixed cutoff."})
	clickRateHealthSuccess    = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_rate_last_health_success_timestamp_seconds", Help: "Last successful scheduler health snapshot timestamp."})
	clickRateBatchSuccess     = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_rate_last_batch_success_timestamp_seconds", Help: "Last successful click-processing batch timestamp."})
	clickRateHeartbeat        = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_rate_scheduler_last_run_timestamp_seconds", Help: "Last scheduler run start timestamp."})
	clickRateErrors           = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "yamata_click_rate_scheduler_errors_total", Help: "Failed scheduler operations."}, []string{"operation"})
	clickRateStorage          = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "yamata_click_rate_storage_bytes", Help: "Total table and index size in bytes."}, []string{"table"})
	clickRateBatchDuration    = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "yamata_click_rate_batch_duration_seconds", Help: "Duration of click rate batch attempts.", Buckets: prometheus.DefBuckets}, []string{"operation"})
)

func init() {
	prometheus.MustRegister(clickRateCursor, clickRateTarget, clickRateBackfillComplete, clickRateHealthSuccess, clickRateBatchSuccess, clickRateHeartbeat, clickRateErrors, clickRateStorage, clickRateBatchDuration)
}

const (
	defaultClickRatePollInterval     = 2 * time.Minute
	defaultClickRateBatchSize        = 5_000
	defaultClickRateMaxBatchesPerRun = 100
	defaultClickRateJobTimeout       = 30 * time.Second
)

// ClickRateScheduler folds newly inserted short_link_clicks rows into
// campaigns.click_count in bounded batches and advances a durable cursor, so
// no request path ever scans the click table.
type ClickRateScheduler struct {
	repo             repository.ClickRateRepository
	logger           *log.Logger
	pollInterval     time.Duration
	batchSize        int
	maxBatchesPerRun int
	jobTimeout       time.Duration
	lastHealthUpdate time.Time
}

func NewClickRateScheduler(
	repo repository.ClickRateRepository,
	logger *log.Logger,
	pollInterval time.Duration,
	batchSize, maxBatchesPerRun int,
	jobTimeout time.Duration,
) *ClickRateScheduler {
	if pollInterval <= 0 {
		pollInterval = defaultClickRatePollInterval
	}
	if batchSize <= 0 {
		batchSize = defaultClickRateBatchSize
	}
	if maxBatchesPerRun <= 0 {
		maxBatchesPerRun = defaultClickRateMaxBatchesPerRun
	}
	if jobTimeout <= 0 {
		jobTimeout = defaultClickRateJobTimeout
	}
	if logger == nil {
		logger = log.Default()
	}
	return &ClickRateScheduler{
		repo:             repo,
		logger:           logger,
		pollInterval:     pollInterval,
		batchSize:        batchSize,
		maxBatchesPerRun: maxBatchesPerRun,
		jobTimeout:       jobTimeout,
	}
}

func (s *ClickRateScheduler) Start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.pollInterval)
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
	return func() {
		cancel()
		<-done
	}
}

func (s *ClickRateScheduler) runOnce(ctx context.Context) {
	if s.repo == nil || ctx.Err() != nil {
		return
	}
	clickRateHeartbeat.SetToCurrentTime()
	s.updateHealth(ctx)
	s.processClickBatches(ctx)
	s.updateHealth(ctx)
}

func (s *ClickRateScheduler) updateHealth(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, s.jobTimeout)
	health, err := s.repo.Health(readCtx)
	cancel()
	if err != nil {
		clickRateErrors.WithLabelValues("health").Inc()
		s.logger.Printf("click rate scheduler: health snapshot failed: %v", err)
		return
	}
	clickRateStorage.WithLabelValues("recipients").Set(float64(health.RecipientsBytes))
	clickRateCursor.Set(float64(health.Cursor))
	clickRateTarget.Set(float64(health.BackfillTarget))
	if health.Cursor >= health.BackfillTarget {
		clickRateBackfillComplete.Set(1)
	} else {
		clickRateBackfillComplete.Set(0)
	}
	clickRateHealthSuccess.SetToCurrentTime()
	s.lastHealthUpdate = time.Now()
}

func (s *ClickRateScheduler) reportProgress(ctx context.Context) {
	clickRateHeartbeat.SetToCurrentTime()
	if time.Since(s.lastHealthUpdate) >= time.Minute {
		s.updateHealth(ctx)
	}
}

// processClickBatches advances the durable click cursor in bounded batches.
// Every batch has its own deadline so a slow database call cannot stall the
// scheduler forever; a failed batch is retried on the next tick because the
// cursor and click counts advance atomically.
func (s *ClickRateScheduler) processClickBatches(ctx context.Context) {
	readCtx, cancel := context.WithTimeout(ctx, s.jobTimeout)
	health, err := s.repo.Health(readCtx)
	cancel()
	if err != nil {
		clickRateErrors.WithLabelValues("latest").Inc()
		s.logger.Printf("click rate scheduler: read backfill target failed: %v", err)
		return
	}
	latest := health.BackfillTarget
	readCtx, cancel = context.WithTimeout(ctx, s.jobTimeout)
	cursor, err := s.repo.Cursor(readCtx)
	cancel()
	if err != nil {
		clickRateErrors.WithLabelValues("cursor").Inc()
		s.logger.Printf("click rate scheduler: read cursor failed: %v", err)
		return
	}
	if cursor >= latest {
		return
	}

	for batch := 0; batch < s.maxBatchesPerRun && ctx.Err() == nil; batch++ {
		s.reportProgress(ctx)
		if cursor >= latest {
			return
		}
		toID := cursor + int64(s.batchSize)
		if toID > latest {
			toID = latest
		}

		batchCtx, cancel := context.WithTimeout(ctx, s.jobTimeout)
		started := time.Now()
		processed, err := s.repo.ProcessClickBatch(batchCtx, cursor, toID, time.Now().UTC())
		clickRateBatchDuration.WithLabelValues("backfill").Observe(time.Since(started).Seconds())
		cancel()
		if err != nil {
			clickRateErrors.WithLabelValues("backfill").Inc()
			if ctx.Err() != nil {
				return
			}
			s.logger.Printf("click rate scheduler: batch (%d, %d] failed: %v", cursor, toID, err)
			return
		}
		clickRateBatchSuccess.SetToCurrentTime()
		s.logger.Printf("click rate scheduler: scanned %d id positions through id=%d", processed, toID)
		cursor = toID
	}
}
