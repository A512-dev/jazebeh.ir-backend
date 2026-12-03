package scheduler

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

type fakeClickRateRepository struct {
	latest     int64
	cursor     int64
	batchSize  int
	processErr error
	healthFn   func(context.Context) (repository.ClickRateHealth, error)
	cursorFn   func(context.Context) (int64, error)

	processedBatches [][2]int64
}

func TestClickRateHealthMetrics(t *testing.T) {
	value := func(g prometheus.Gauge) float64 {
		m := &dto.Metric{}
		if err := g.Write(m); err != nil {
			t.Fatal(err)
		}
		return m.GetGauge().GetValue()
	}
	repo := &fakeClickRateRepository{latest: 10, cursor: 3}
	sched := NewClickRateScheduler(repo, log.New(io.Discard, "", 0), time.Hour, 5, 1, time.Second)
	sched.updateHealth(t.Context())
	if got := value(clickRateCursor); got != 3 {
		t.Fatalf("cursor metric = %v", got)
	}
	if got := value(clickRateTarget); got != 10 {
		t.Fatalf("target metric = %v", got)
	}
	if got := value(clickRateBackfillComplete); got != 0 {
		t.Fatalf("completion = %v", got)
	}
	repo.cursor = 10
	sched.updateHealth(t.Context())
	if got := value(clickRateBackfillComplete); got != 1 {
		t.Fatalf("completion = %v", got)
	}
}

func (r *fakeClickRateRepository) Health(ctx context.Context) (repository.ClickRateHealth, error) {
	if r.healthFn != nil {
		return r.healthFn(ctx)
	}
	return repository.ClickRateHealth{Cursor: r.cursor, BackfillTarget: r.latest}, nil
}

func (r *fakeClickRateRepository) ProcessClickBatch(_ context.Context, from, to int64, _ time.Time) (int64, error) {
	r.processedBatches = append(r.processedBatches, [2]int64{from, to})
	if r.processErr != nil {
		return 0, r.processErr
	}
	r.cursor = to
	return to - from, nil
}

func (r *fakeClickRateRepository) Cursor(ctx context.Context) (int64, error) {
	if r.cursorFn != nil {
		return r.cursorFn(ctx)
	}
	return r.cursor, nil
}

func TestClickRateSchedulerReadDeadlines(t *testing.T) {
	for _, operation := range []string{"health", "cursor"} {
		t.Run(operation, func(t *testing.T) {
			blocking := func(ctx context.Context) (int64, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("read has no deadline")
				}
				<-ctx.Done()
				return 0, ctx.Err()
			}
			repo := &fakeClickRateRepository{latest: 10}
			if operation == "health" {
				repo.healthFn = func(ctx context.Context) (repository.ClickRateHealth, error) {
					_, err := blocking(ctx)
					return repository.ClickRateHealth{}, err
				}
			} else {
				repo.cursorFn = blocking
			}
			sched := NewClickRateScheduler(repo, log.New(io.Discard, "", 0), time.Hour, 5, 1, 10*time.Millisecond)
			sched.runOnce(t.Context())
			if len(repo.processedBatches) != 0 {
				t.Fatal("processed batch after read timed out")
			}
		})
	}
}

func TestClickRateSchedulerProcessesClicksInBoundedBatches(t *testing.T) {
	repo := &fakeClickRateRepository{latest: 12_345, batchSize: 5_000}
	sched := NewClickRateScheduler(repo, log.New(io.Discard, "", 0), time.Hour, 5_000, 100, 30*time.Second)

	sched.runOnce(t.Context())

	want := [][2]int64{{0, 5000}, {5000, 10000}, {10000, 12345}}
	if len(repo.processedBatches) != len(want) {
		t.Fatalf("processed batches = %v, want %v", repo.processedBatches, want)
	}
	for i, batch := range want {
		if repo.processedBatches[i] != batch {
			t.Fatalf("batch %d = %v, want %v", i, repo.processedBatches[i], batch)
		}
	}
	if repo.cursor != 12_345 {
		t.Fatalf("cursor = %d, want 12345", repo.cursor)
	}
}

func TestClickRateSchedulerStopsWhenCaughtUp(t *testing.T) {
	repo := &fakeClickRateRepository{latest: 42, cursor: 42}
	sched := NewClickRateScheduler(repo, log.New(io.Discard, "", 0), time.Hour, 5_000, 100, 30*time.Second)

	sched.runOnce(t.Context())

	if len(repo.processedBatches) != 0 {
		t.Fatalf("processed batches = %v, want none", repo.processedBatches)
	}
}

func TestClickRateSchedulerStopsAfterBatchError(t *testing.T) {
	repo := &fakeClickRateRepository{latest: 50_000, processErr: errors.New("boom")}
	sched := NewClickRateScheduler(repo, log.New(io.Discard, "", 0), time.Hour, 5_000, 100, 30*time.Second)

	sched.runOnce(t.Context())

	if len(repo.processedBatches) != 1 {
		t.Fatalf("processed batches = %v, want exactly one attempt", repo.processedBatches)
	}
	repo.processErr = nil
	sched.runOnce(t.Context())
	if repo.processedBatches[1] != [2]int64{0, 5000} || repo.cursor != 50_000 {
		t.Fatalf("retry batches = %v, cursor = %d", repo.processedBatches, repo.cursor)
	}
}

var _ repository.ClickRateRepository = (*fakeClickRateRepository)(nil)
