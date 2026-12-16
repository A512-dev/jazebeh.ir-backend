package scheduler

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
)

type fakeAdminNotifier struct {
	called chan string
	err    error
	done   chan struct{}
}

func (n *fakeAdminNotifier) NotifyAdmin(ctx context.Context, message string) error {
	if n.called != nil {
		n.called <- message
	}
	if n.done != nil {
		close(n.done)
	}
	return n.err
}

type signalingWriter struct {
	mu   sync.Mutex
	data []byte
	once sync.Once
	done chan struct{}
}

func (w *signalingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.data = append(w.data, p...)
	w.mu.Unlock()
	w.once.Do(func() { close(w.done) })
	return len(p), nil
}

func (w *signalingWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.data)
}

type contextCapturingAdminNotifier struct {
	ctx  context.Context
	done chan struct{}
}

func (n *contextCapturingAdminNotifier) NotifyAdmin(ctx context.Context, message string) error {
	n.ctx = ctx
	close(n.done)
	return nil
}

func TestNotifyAdminAsyncDeliversMessageAsynchronously(t *testing.T) {
	called := make(chan string, 1)
	services.NotifyAdminAsync(log.New(io.Discard, "", 0), &fakeAdminNotifier{called: called}, "hello")

	select {
	case got := <-called:
		if got != "hello" {
			t.Fatalf("message = %q, want hello", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("notifier was not called")
	}
}

func TestNotifyAdminAsyncLogsFailure(t *testing.T) {
	writer := &signalingWriter{done: make(chan struct{})}
	services.NotifyAdminAsync(log.New(writer, "", 0), &fakeAdminNotifier{err: errors.New("boom")}, "hello")

	select {
	case <-writer.done:
	case <-time.After(2 * time.Second):
		t.Fatal("failure was not logged")
	}
	if !strings.Contains(writer.String(), "bale admin notification failed") {
		t.Fatalf("log = %q, want failure log", writer.String())
	}
}

func TestNotifyAdminAsyncNilNotifierDoesNotPanic(t *testing.T) {
	services.NotifyAdminAsync(log.New(io.Discard, "", 0), nil, "hello")
}

func TestNotifyAdminAsyncUnavailableNotifierIsIgnored(t *testing.T) {
	writer := &signalingWriter{done: make(chan struct{})}
	notifier := &fakeAdminNotifier{err: services.ErrBaleAdminNotifierUnavailable, done: make(chan struct{})}
	services.NotifyAdminAsync(log.New(writer, "", 0), notifier, "hello")
	<-notifier.done

	if writer.String() != "" {
		t.Fatalf("log = %q, want empty", writer.String())
	}
}

func TestNotifyAdminAsyncUsesBoundedContext(t *testing.T) {
	notifier := &contextCapturingAdminNotifier{done: make(chan struct{})}
	services.NotifyAdminAsync(log.New(io.Discard, "", 0), notifier, "hello")
	<-notifier.done

	if _, ok := notifier.ctx.Deadline(); !ok {
		t.Fatal("notifier context has no deadline")
	}
}

func TestCampaignSchedulersRouteAdminAlertsToBaleNotifier(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	tests := []struct {
		name string
		send func(chan string)
	}{
		{
			name: "sms",
			send: func(c chan string) {
				s := &SMSCampaignScheduler{adminNotifier: &fakeAdminNotifier{called: c}, logger: logger}
				s.notifyAdmin("alert")
			},
		},
		{
			name: "bale",
			send: func(c chan string) {
				s := &BaleCampaignScheduler{adminNotifier: &fakeAdminNotifier{called: c}, logger: logger}
				s.notifyAdmin("alert")
			},
		},
		{
			name: "rubika",
			send: func(c chan string) {
				s := &RubikaCampaignScheduler{adminNotifier: &fakeAdminNotifier{called: c}, logger: logger}
				s.notifyAdmin("alert")
			},
		},
		{
			name: "splus",
			send: func(c chan string) {
				s := &SplusCampaignScheduler{adminNotifier: &fakeAdminNotifier{called: c}, logger: logger}
				s.notifyAdmin("alert")
			},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			called := make(chan string, 1)
			tc.send(called)
			select {
			case got := <-called:
				if got != "alert" {
					t.Fatalf("message = %q, want alert", got)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("admin notifier was not called")
			}
		})
	}
}
