package clickbuffer

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	dto "github.com/prometheus/client_model/go"
)

type testStore struct {
	mu       sync.Mutex
	failed   bool
	failures int
	ids      []string
	entered  chan struct{}
	release  chan struct{}
}

func (s *testStore) StoreBufferedClicks(ctx context.Context, clicks []*models.ShortLinkClick) error {
	if s.entered != nil {
		close(s.entered)
		select {
		case <-s.release:
		case <-ctx.Done():
			s.entered = nil
			return ctx.Err()
		}
		s.entered = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, click := range clicks {
		s.ids = append(s.ids, click.EventUUID.String())
	}
	if s.failed {
		return errors.New("ambiguous commit")
	}
	if s.failures > 0 {
		s.failures--
		return errors.New("transient error")
	}
	return nil
}

func TestRetryKeepsStableEventID(t *testing.T) {
	store := &testStore{failed: true}
	b := New(store)
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("enqueue failed")
	}
	if err := b.Flush(t.Context()); err == nil {
		t.Fatal("expected flush error")
	}
	store.failed = false
	if err := b.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(store.ids) != 2 || store.ids[0] != store.ids[1] {
		t.Fatalf("event IDs = %v", store.ids)
	}
	if len(b.items) != 0 || b.bytes != 0 {
		t.Fatal("successful flush did not clear buffer")
	}
}

func TestCanceledFlushRetainsBufferedEvents(t *testing.T) {
	store := &testStore{entered: make(chan struct{}), release: make(chan struct{})}
	b := New(store)
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("enqueue failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.Flush(ctx) }()
	<-store.entered
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("flush error = %v", err)
	}
	b.mu.Lock()
	remaining := len(b.items)
	b.mu.Unlock()
	if remaining != 1 {
		t.Fatalf("remaining = %d, want 1", remaining)
	}
	close(store.release)
	if err := b.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestEnqueueDuringFlushAndBoundedOverflow(t *testing.T) {
	store := &testStore{entered: make(chan struct{}), release: make(chan struct{})}
	b := New(store)
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("enqueue failed")
	}
	done := make(chan error, 1)
	go func() { done <- b.Flush(context.Background()) }()
	<-store.entered
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 2}) {
		t.Fatal("enqueue blocked by flush")
	}
	b.mu.Lock()
	saved := b.bytes
	b.bytes = MaxBytes
	b.mu.Unlock()
	if b.Enqueue(&models.ShortLinkClick{ShortLinkID: 3}) {
		t.Fatal("accepted event beyond limit")
	}
	b.mu.Lock()
	b.bytes = saved
	b.mu.Unlock()
	close(store.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("flush blocked")
	}
	if len(store.ids) != 2 {
		t.Fatalf("stored %d events, want 2", len(store.ids))
	}
}

func TestConcurrentEnqueuesAndFinalFlush(t *testing.T) {
	store := &testStore{}
	b := New(store)
	stop := b.start(context.Background(), 20*time.Millisecond, time.Millisecond)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
					t.Error("enqueue dropped")
				}
			}
		}()
	}
	wg.Wait()
	stop()
	if len(store.ids) != 500 {
		t.Fatalf("stored %d, want 500", len(store.ids))
	}
	if b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("accepted click after close")
	}
}

func TestFailedShutdownFlushCountsUnflushed(t *testing.T) {
	metric := &dto.Metric{}
	if err := shutdownLost.Write(metric); err != nil {
		t.Fatal(err)
	}
	before := metric.GetCounter().GetValue()
	store := &testStore{failed: true}
	b := New(store)
	stop := b.start(context.Background(), 20*time.Millisecond, time.Millisecond)
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("enqueue failed")
	}
	stop()
	if err := shutdownLost.Write(metric); err != nil {
		t.Fatal(err)
	}
	if got := metric.GetCounter().GetValue(); got != before+1 {
		t.Fatalf("unflushed counter = %v, want %v", got, before+1)
	}
}

func TestShutdownRetriesAndIsIdempotent(t *testing.T) {
	store := &testStore{failures: 1}
	b := New(store)
	stop := b.start(context.Background(), time.Second, time.Millisecond)
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("enqueue failed")
	}
	stop()
	stop()
	if len(store.ids) != 2 || store.ids[0] != store.ids[1] || len(b.items) != 0 {
		t.Fatalf("shutdown did not retry the same event: ids=%v remaining=%d", store.ids, len(b.items))
	}
}

func TestInvalidClickCannotBlockValidFlush(t *testing.T) {
	store := &testStore{}
	b := New(store)
	ip := strings.Repeat("1", 65)
	badAgent := "browser\x00bad"
	for _, click := range []*models.ShortLinkClick{
		{ShortLinkID: 1, IP: &ip},
		{ShortLinkID: 1, UserAgent: &badAgent},
	} {
		if b.Enqueue(click) {
			t.Fatal("invalid click was accepted")
		}
	}
	if !b.Enqueue(&models.ShortLinkClick{ShortLinkID: 1}) {
		t.Fatal("valid click dropped")
	}
	if err := b.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(store.ids) != 1 {
		t.Fatalf("stored %d events, want 1", len(store.ids))
	}
}
