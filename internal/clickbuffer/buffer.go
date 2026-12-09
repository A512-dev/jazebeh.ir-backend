// Package clickbuffer holds local redirect clicks until a transactional flush.
package clickbuffer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	MaxBytes        = 256 << 20
	BatchSize       = 1000
	Interval        = 10 * time.Second
	BatchTimeout    = 15 * time.Second
	ShutdownTimeout = 30 * time.Second
)

var (
	bufferItems   = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_buffer_events", Help: "Local clicks awaiting durable flush, including in-flight events."})
	bufferBytes   = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_buffer_reserved_bytes", Help: "Conservative memory reservation for buffered clicks."})
	bufferOldest  = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_buffer_oldest_timestamp_seconds", Help: "Oldest buffered click timestamp, or zero when empty."})
	bufferDropped = prometheus.NewCounter(prometheus.CounterOpts{Name: "yamata_click_buffer_dropped_total", Help: "Local clicks dropped because the buffer is full or unavailable."})
	dropReasons   = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "yamata_click_buffer_dropped_by_reason_total", Help: "Local clicks dropped, grouped by reason."}, []string{"reason"})
	shutdownLost  = prometheus.NewCounter(prometheus.CounterOpts{Name: "yamata_click_buffer_shutdown_unflushed_total", Help: "Buffered clicks remaining after the final shutdown flush."})
	flushErrors   = prometheus.NewCounter(prometheus.CounterOpts{Name: "yamata_click_buffer_flush_errors_total", Help: "Failed local click flush attempts."})
	flushDuration = prometheus.NewHistogram(prometheus.HistogramOpts{Name: "yamata_click_buffer_flush_duration_seconds", Help: "Duration of transactional local click flush attempts.", Buckets: prometheus.DefBuckets})
	flushSuccess  = prometheus.NewGauge(prometheus.GaugeOpts{Name: "yamata_click_buffer_last_flush_timestamp_seconds", Help: "Time of last successful nonempty local flush."})
)

func init() {
	prometheus.MustRegister(bufferItems, bufferBytes, bufferOldest, bufferDropped, dropReasons, shutdownLost, flushErrors, flushDuration, flushSuccess)
}

type Store interface {
	StoreBufferedClicks(context.Context, []*models.ShortLinkClick) error
}
type entry struct {
	data     []byte
	reserved int
	at       time.Time
}
type Buffer struct {
	mu      sync.Mutex
	flushMu sync.Mutex
	items   []entry
	bytes   int
	closed  bool
	wake    chan struct{}
	store   Store
	dropped atomic.Uint64
}

func New(store Store) *Buffer { return &Buffer{store: store, wake: make(chan struct{}, 1)} }

func (b *Buffer) recordDrop(reason string) {
	bufferDropped.Inc()
	dropReasons.WithLabelValues(reason).Inc()
	b.dropped.Add(1)
}

func (b *Buffer) logDrops() {
	if n := b.dropped.Swap(0); n > 0 {
		utils.LogShortLinkEvent("warning", "short_link_click_buffer_drops", map[string]any{
			"dropped_clicks": n,
		})
	}
}

// Enqueue copies the click so the request may safely release its memory.
// The reservation accounts for JSON plus flush-time decoded copies.
func (b *Buffer) Enqueue(click *models.ShortLinkClick) bool {
	if click == nil {
		b.recordDrop("invalid")
		return false
	}
	// Avoid one malformed event permanently blocking every later flush. The
	// limits match the click table; never log identifying click contents.
	if !validClick(click) {
		b.recordDrop("invalid")
		return false
	}
	id, err := uuid.NewRandom()
	if err != nil {
		b.recordDrop("uuid")
		return false
	}
	copy := *click
	copy.EventUUID = &id
	if copy.CreatedAt.IsZero() {
		copy.CreatedAt = time.Now().UTC()
	}
	data, err := json.Marshal(&copy)
	if err != nil {
		b.recordDrop("encoding")
		return false
	}
	reserved := len(data)*3 + 1024
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.store == nil || reserved > MaxBytes-b.bytes {
		reason := "capacity"
		if b.closed || b.store == nil {
			reason = "unavailable"
		}
		b.recordDrop(reason)
		return false
	}
	b.items = append(b.items, entry{data: data, reserved: reserved, at: time.Now()})
	b.bytes += reserved
	b.updateMetricsLocked()
	if len(b.items) >= BatchSize {
		select {
		case b.wake <- struct{}{}:
		default:
		}
	}
	return true
}

func validClick(click *models.ShortLinkClick) bool {
	if click.ShortLinkID == 0 {
		return false
	}
	if click.UID != nil && utf8.RuneCountInString(*click.UID) > 64 {
		return false
	}
	if click.IP != nil && utf8.RuneCountInString(*click.IP) > 64 {
		return false
	}
	if click.PhoneNumber != nil && utf8.RuneCountInString(*click.PhoneNumber) > 20 {
		return false
	}
	fields := []*string{click.UID, click.ScenarioName, click.PhoneNumber, click.LongLink, click.ShortLink, click.UserAgent, click.IP, click.Referer}
	for _, value := range fields {
		if value != nil && (len(*value) > MaxBytes/3 || strings.IndexByte(*value, 0) >= 0) {
			return false
		}
	}
	return strings.IndexByte(click.Source, 0) < 0 && utf8.RuneCountInString(click.Source) <= 64
}

func (b *Buffer) updateMetricsLocked() {
	bufferItems.Set(float64(len(b.items)))
	bufferBytes.Set(float64(b.bytes))
	if len(b.items) == 0 {
		bufferOldest.Set(0)
	} else {
		bufferOldest.Set(float64(b.items[0].at.Unix()))
	}
}

// Flush holds no buffer mutex during database work. A failed batch stays at
// the head with unchanged IDs, including on an ambiguous commit error.
func (b *Buffer) Flush(ctx context.Context) error {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()
	for ctx.Err() == nil {
		b.mu.Lock()
		n := min(len(b.items), BatchSize)
		batch := append([]entry(nil), b.items[:n]...)
		b.mu.Unlock()
		if n == 0 {
			return nil
		}
		clicks := make([]*models.ShortLinkClick, n)
		for i := range batch {
			clicks[i] = &models.ShortLinkClick{}
			if err := json.Unmarshal(batch[i].data, clicks[i]); err != nil {
				return err
			}
		}
		batchCtx, cancel := context.WithTimeout(ctx, BatchTimeout)
		started := time.Now()
		err := b.store.StoreBufferedClicks(batchCtx, clicks)
		flushDuration.Observe(time.Since(started).Seconds())
		cancel()
		if err != nil {
			flushErrors.Inc()
			return err
		}
		b.mu.Lock()
		for _, item := range batch {
			b.bytes -= item.reserved
		}
		clear(b.items[:n])
		b.items = b.items[n:]
		if len(b.items) == 0 {
			b.items = nil
		}
		b.updateMetricsLocked()
		b.mu.Unlock()
		flushSuccess.SetToCurrentTime()
	}
	return ctx.Err()
}

func (b *Buffer) Start(ctx context.Context) func() {
	return b.start(ctx, ShutdownTimeout, time.Second)
}

func (b *Buffer) start(ctx context.Context, shutdownTimeout, retryInterval time.Duration) func() {
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var stopOnce sync.Once
	go func() {
		defer close(done)
		ticker := time.NewTicker(Interval)
		defer ticker.Stop()
		lastDropReport := time.Now()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
			case <-b.wake:
			}
			if time.Since(lastDropReport) >= time.Minute {
				b.logDrops()
				lastDropReport = time.Now()
			}
			if err := b.Flush(runCtx); err != nil && !errors.Is(err, context.Canceled) {
				utils.LogShortLinkEvent("error", "short_link_click_flush_failed", map[string]any{
					"error": err.Error(),
				})
				// A full buffer can receive wakeups on every new request. Avoid a
				// tight retry loop and excessive database load during an outage.
				timer := time.NewTimer(Interval)
				select {
				case <-runCtx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}
	}()
	return func() {
		stopOnce.Do(func() {
			b.mu.Lock()
			b.closed = true
			b.mu.Unlock()
			cancel()
			<-done
			flushCtx, flushCancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer flushCancel()
			for {
				err := b.Flush(flushCtx)
				if err == nil {
					break
				}
				utils.LogShortLinkEvent("error", "short_link_click_final_flush_failed", map[string]any{
					"error": err.Error(),
				})
				if flushCtx.Err() != nil {
					break
				}
				timer := time.NewTimer(retryInterval)
				select {
				case <-flushCtx.Done():
					timer.Stop()
				case <-timer.C:
				}
				if flushCtx.Err() != nil {
					break
				}
			}
			b.mu.Lock()
			remaining := len(b.items)
			b.mu.Unlock()
			if remaining > 0 {
				shutdownLost.Add(float64(remaining))
				utils.LogShortLinkEvent("error", "short_link_click_shutdown_unflushed", map[string]any{
					"unflushed_clicks": remaining,
				})
			}
			b.logDrops()
		})
	}
}
