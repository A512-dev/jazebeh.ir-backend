package scheduler

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type rubikaStatusClientStub struct {
	RubikaClient
	fetchStatusFn func(context.Context, []string) ([]RubikaStatusResponse, error)
}

func (s *rubikaStatusClientStub) FetchStatus(ctx context.Context, ids []string) ([]RubikaStatusResponse, error) {
	return s.fetchStatusFn(ctx, ids)
}

type rubikaStatusSentRepoStub struct {
	repository.SentRubikaMessageRepository
}

func (rubikaStatusSentRepoStub) ListByTrackingIDs(context.Context, uint, []string) ([]*models.SentRubikaMessage, error) {
	serverID := "message-1"
	return []*models.SentRubikaMessage{{TrackingID: "tracking-1", ServerID: &serverID}}, nil
}

func TestRubikaStatusFailurePersistsAfterProviderDeadline(t *testing.T) {
	providerErr := errors.New("provider deadline")
	updates := 0
	jobs := &statusJobRepositoryProbe{updateFn: func(ctx context.Context, _ *models.CampaignStatusJob) error {
		updates++
		return ctx.Err()
	}}
	s := &RubikaCampaignScheduler{
		sentRepo: rubikaStatusSentRepoStub{},
		jobRepo:  jobs,
		rubikaClient: &rubikaStatusClientStub{fetchStatusFn: func(context.Context, []string) ([]RubikaStatusResponse, error) {
			return nil, providerErr
		}},
	}
	job := &models.CampaignStatusJob{ID: 10, ProcessedCampaignID: 77, TrackingIDs: []string{"tracking-1"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := s.handleStatusJob(ctx, job)
	if !errors.Is(err, providerErr) || updates != 1 || job.RetryCount != 1 || job.ExecutedAt != nil {
		t.Fatalf("error=%v updates=%d retry=%d executed=%v", err, updates, job.RetryCount, job.ExecutedAt)
	}
}

func TestBuildRubikaSendResultUpdatePreservesKnownResponseDuringBatchError(t *testing.T) {
	response := &RubikaMessageStatus{MessageID: "message-1", Status: "delivered"}
	update := buildRubikaSendResultUpdate("tracking-1", "989120000001", response, errors.New("batch failed after response"))
	if update.Status != models.RubikaSendStatusSuccessful || update.ServerID == nil || *update.ServerID != "message-1" {
		t.Fatalf("known response was discarded: %+v", update)
	}

	missing := buildRubikaSendResultUpdate("tracking-2", "989120000001", nil, errors.New("transport failed"))
	if missing.Status != models.RubikaSendStatusPending {
		t.Fatalf("missing response status=%s, want pending", missing.Status)
	}
}

func TestDispatchPendingRubikaCampaignsSerializesSameBundle(t *testing.T) {
	t.Parallel()

	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	bundleID := uint(42)
	otherBundleID := uint(77)
	started := make(chan uint, 3)
	releaseFirst := make(chan struct{})

	s := &RubikaCampaignScheduler{
		logger: log.New(io.Discard, "", 0),
	}

	pending := []dto.BotGetCampaignResponse{
		{ID: 1, CustomerID: 10, BundleID: &bundleID},
		{ID: 2, CustomerID: 10, BundleID: &bundleID},
		{ID: 3, CustomerID: 10, BundleID: &otherBundleID},
	}

	s.dispatchPendingRubikaCampaigns(
		parent,
		"token-1",
		pending,
		func(ctx context.Context, token string, c dto.BotGetCampaignResponse) error {
			if token != "token-1" {
				t.Errorf("unexpected token: %q", token)
			}
			started <- c.ID
			if c.ID == 1 {
				select {
				case <-releaseFirst:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		},
	)

	seen := map[uint]bool{}
	deadline := time.After(time.Second)
	for !(seen[1] && seen[3]) {
		select {
		case id := <-started:
			if id == 2 {
				t.Fatalf("campaign 2 started before prior campaign in the same bundle completed")
			}
			seen[id] = true
		case <-deadline:
			t.Fatalf("timed out waiting for first campaign in each bundle to start; seen=%v", seen)
		}
	}

	close(releaseFirst)

	select {
	case id := <-started:
		if id != 2 {
			t.Fatalf("expected campaign 2 to start after releasing campaign 1, got campaign %d", id)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for second campaign in same bundle to start")
	}
}
