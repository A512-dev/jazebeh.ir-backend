package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

type campaignMonitorRepoStub struct {
	candidates    []*models.CampaignMonitorCandidate
	discrepancies map[uint][]*models.CampaignClickIntegrityDiscrepancy
	pending       []*models.CampaignMonitorEvaluation
	claimed       []*models.CampaignMonitorEvaluation
	completed     map[uint]int
	failed        map[uint]int
	ambiguous     []uint
	duplicate     bool
	from          time.Time
	to            time.Time
}

func (r *campaignMonitorRepoStub) ListNewCandidates(_ context.Context, _ string, from, to time.Time, _ time.Time) ([]*models.CampaignMonitorCandidate, error) {
	r.from, r.to = from, to
	return r.candidates, nil
}

func (r *campaignMonitorRepoStub) ClickDiscrepancies(_ context.Context, id uint) ([]*models.CampaignClickIntegrityDiscrepancy, error) {
	return r.discrepancies[id], nil
}

func (r *campaignMonitorRepoStub) ClaimEvaluation(_ context.Context, evaluation *models.CampaignMonitorEvaluation, discrepancies []*models.CampaignClickIntegrityDiscrepancy, _ time.Time) (bool, error) {
	if r.duplicate {
		return false, nil
	}
	evaluation.ID = uint(len(r.claimed) + 1)
	r.claimed = append(r.claimed, evaluation)
	return true, nil
}

func (r *campaignMonitorRepoStub) PendingNotifications(context.Context, string, int, time.Time) ([]*models.CampaignMonitorEvaluation, error) {
	return r.pending, nil
}

func (r *campaignMonitorRepoStub) ListAmbiguousNotifications(context.Context, string, time.Time) ([]*models.CampaignMonitorEvaluation, error) {
	return nil, nil
}
func (r *campaignMonitorRepoStub) MarkAmbiguousNotification(_ context.Context, id uint, _ string) error {
	r.ambiguous = append(r.ambiguous, id)
	return nil
}

func (r *campaignMonitorRepoStub) BeginNotification(_ context.Context, _ uint) (bool, error) {
	return true, nil
}

func (r *campaignMonitorRepoStub) CompleteEvaluation(_ context.Context, id uint, attempts int, _ *time.Time) error {
	if r.completed == nil {
		r.completed = make(map[uint]int)
	}
	r.completed[id] = attempts
	return nil
}

func (r *campaignMonitorRepoStub) FailNotification(_ context.Context, id uint, attempts int, _ string) error {
	if r.failed == nil {
		r.failed = make(map[uint]int)
	}
	r.failed[id] = attempts
	return nil
}

type campaignMonitorNotifierStub struct {
	calls    int
	messages []string
	err      error
}

func (n *campaignMonitorNotifierStub) NotifyAdmin(_ context.Context, message string) error {
	n.calls++
	n.messages = append(n.messages, message)
	return n.err
}

func campaignMonitorTestCandidate(id uint, sent, parts, delivered, unknown int64) *models.CampaignMonitorCandidate {
	stats, _ := json.Marshal(map[string]any{
		"aggregatedTotalSent": sent, "aggregatedTotalParts": parts,
		"aggregatedTotalDeliveredParts": delivered, "aggregatedTotalUnKnownParts": unknown,
	})
	return &models.CampaignMonitorCandidate{ProcessedCampaignID: id + 100, CampaignID: id, Platform: "sms", Statistics: stats, AudienceCount: 100}
}

func campaignMonitorTestConfig() CampaignMonitorConfig {
	return CampaignMonitorConfig{Schedule: "02:00", LookbackDays: 5, DeliveryThreshold: 0.8, NotificationRetries: 3, RetryDelay: time.Nanosecond, JobTimeout: time.Minute}
}

func TestCampaignDeliveryMonitorBatchesWarningsAndCompletesHealthyCampaign(t *testing.T) {
	repo := &campaignMonitorRepoStub{candidates: []*models.CampaignMonitorCandidate{
		campaignMonitorTestCandidate(11, 79, 100, 79, 0),
		campaignMonitorTestCandidate(12, 80, 100, 80, 0),
	}}
	notifier := &campaignMonitorNotifierStub{}
	s := NewCampaignDeliveryRateScheduler(notifier, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
	now := time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	s.runOnce(context.Background())

	if notifier.calls != 1 || len(repo.claimed) != 2 {
		t.Fatalf("notification calls=%d claims=%d, want one batched call and two claims", notifier.calls, len(repo.claimed))
	}
	if !strings.Contains(notifier.messages[0], "1 campaigns") || !strings.Contains(notifier.messages[0], "11") {
		t.Fatalf("unexpected batched warning: message=%q", notifier.messages)
	}
	if repo.completed[1] != 1 || repo.completed[2] != 0 {
		t.Fatalf("completion attempts=%v, want warning=1 healthy=0", repo.completed)
	}
	wantFrom := time.Date(2026, 12, 5, 20, 30, 0, 0, time.UTC) // Sunday 00:00 Tehran
	wantTo := wantFrom.AddDate(0, 0, 1)
	if !repo.from.Equal(wantFrom) || !repo.to.Equal(wantTo) {
		t.Fatalf("window=[%s,%s), want exactly the fifth previous Tehran day [%s,%s)", repo.from, repo.to, wantFrom, wantTo)
	}
}

func TestCampaignDeliveryMonitorDefersUnknownProviderStatus(t *testing.T) {
	repo := &campaignMonitorRepoStub{candidates: []*models.CampaignMonitorCandidate{campaignMonitorTestCandidate(11, 100, 100, 0, 1)}}
	s := NewCampaignDeliveryRateScheduler(nil, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
	s.runOnce(context.Background())
	if len(repo.claimed) != 0 {
		t.Fatal("campaign with unknown provider status must not be permanently evaluated")
	}
}

func TestCampaignDeliveryMonitorSkipsDuplicateClaim(t *testing.T) {
	repo := &campaignMonitorRepoStub{candidates: []*models.CampaignMonitorCandidate{campaignMonitorTestCandidate(11, 1, 100, 1, 0)}, duplicate: true}
	notifier := &campaignMonitorNotifierStub{}
	s := NewCampaignDeliveryRateScheduler(notifier, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
	s.runOnce(context.Background())
	if notifier.calls != 0 || len(repo.completed) != 0 {
		t.Fatal("duplicate claim must not notify or complete another worker's evaluation")
	}
}

func TestCampaignDeliveryMonitorDoesNotRetryAmbiguousNotification(t *testing.T) {
	repo := &campaignMonitorRepoStub{candidates: []*models.CampaignMonitorCandidate{campaignMonitorTestCandidate(11, 1, 100, 1, 0)}}
	notifier := &campaignMonitorNotifierStub{err: errors.New("provider unavailable")}
	s := NewCampaignDeliveryRateScheduler(notifier, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
	s.retryDelay = func(int) time.Duration { return 0 }
	s.runOnce(context.Background())
	if notifier.calls != 1 || len(repo.failed) != 0 || len(repo.ambiguous) != 1 {
		t.Fatalf("ambiguous notification must remain in flight: calls=%d failures=%v ambiguous=%v", notifier.calls, repo.failed, repo.ambiguous)
	}
	if len(repo.completed) != 0 {
		t.Fatal("failed notification must not complete evaluation")
	}
}

func TestCampaignClickMonitorPersistsEveryDiscrepancyAndBatchesWarning(t *testing.T) {
	repo := &campaignMonitorRepoStub{
		candidates: []*models.CampaignMonitorCandidate{campaignMonitorTestCandidate(21, 2, 2, 1, 0)},
		discrepancies: map[uint][]*models.CampaignClickIntegrityDiscrepancy{121: {
			{ClickID: 1, CampaignID: 21, Reason: "missing_sent_message"},
			{ClickID: 2, CampaignID: 21, Reason: "delivered_parts_mismatch"},
		}},
	}
	notifier := &campaignMonitorNotifierStub{}
	s := NewCampaignClickIntegrityScheduler(notifier, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
	s.runOnce(context.Background())
	if len(repo.claimed) != 1 || repo.claimed[0].DiscrepancyCount != 2 || !repo.claimed[0].NotificationRequired {
		t.Fatalf("unexpected click evaluation: %#v", repo.claimed)
	}
	if notifier.calls != 1 || !strings.Contains(notifier.messages[0], "untraceable clicks") {
		t.Fatalf("unexpected click warning: %#v", notifier.messages)
	}
}

func TestCampaignMonitorScheduleUsesTehranNextDailyRun(t *testing.T) {
	location, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) // 13:30 Tehran
	next := nextCampaignMonitorRun(now, location, "14:00")
	if got := next.In(location).Format("2006-01-02 15:04"); got != "2026-12-11 14:00" {
		t.Fatalf("next run=%s", got)
	}
	next = nextCampaignMonitorRun(now, location, "13:00")
	if got := next.In(location).Format("2006-01-02 15:04"); got != "2026-12-12 13:00" {
		t.Fatalf("next run after schedule=%s", got)
	}
}

func TestCampaignDeliveryRateUsesAudienceCount(t *testing.T) {
	repo := &campaignMonitorRepoStub{}
	s := NewCampaignDeliveryRateScheduler(nil, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
	for _, tc := range []struct {
		sent, audience int64
		wantWarning    bool
	}{{79, 100, true}, {80, 100, false}, {0, 100, true}} {
		c := campaignMonitorTestCandidate(1, tc.sent, 200, 150, 0)
		c.AudienceCount = tc.audience
		got, _, _, err := s.evaluate(context.Background(), c, time.Now())
		if err != nil || got.NotificationRequired != tc.wantWarning {
			t.Fatalf("sent=%d audience=%d got=%+v err=%v", tc.sent, tc.audience, got, err)
		}
	}
}

func TestCampaignMonitorUnavailableNotifierDoesNotComplete(t *testing.T) {
	for _, notifier := range []services.AdminNotifier{nil, &campaignMonitorNotifierStub{err: services.ErrBaleAdminNotifierUnavailable}} {
		repo := &campaignMonitorRepoStub{}
		s := NewCampaignDeliveryRateScheduler(notifier, repo, log.New(io.Discard, "", 0), campaignMonitorTestConfig()).campaignMonitorScheduler
		s.sendNotificationBatch(context.Background(), []*models.CampaignMonitorEvaluation{{ID: 1, NotificationAttempts: 1}})
		if len(repo.completed) != 0 || repo.failed[1] != 1 {
			t.Fatalf("completed=%v failed=%v", repo.completed, repo.failed)
		}
	}
}
