package businessflow

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
)

// finalizedReviewCall records one detached review invocation.
type finalizedReviewCall struct {
	ctx       context.Context
	campaign  *models.Campaign
	totalCost uint64
}

// fakeCampaignReviewFlow stands in for the review pipeline. It reports every
// invocation on a buffered channel so the tests can observe the detached call
// without sleeping on it.
type fakeCampaignReviewFlow struct {
	calls chan finalizedReviewCall
	err   error
}

func newFakeCampaignReviewFlow(err error) *fakeCampaignReviewFlow {
	return &fakeCampaignReviewFlow{calls: make(chan finalizedReviewCall, 1), err: err}
}

func (f *fakeCampaignReviewFlow) ReviewFinalizedCampaign(
	ctx context.Context,
	campaign *models.Campaign,
	totalCost uint64,
) (*models.CampaignReview, error) {
	f.calls <- finalizedReviewCall{ctx: ctx, campaign: campaign, totalCost: totalCost}
	if f.err != nil {
		return nil, f.err
	}
	return &models.CampaignReview{}, nil
}

func (f *fakeCampaignReviewFlow) PrepareFinalizedCampaignReview(_ context.Context, campaign *models.Campaign, cost uint64) (PreparedCampaignReview, error) {
	return func(ctx context.Context) (*models.CampaignReview, error) {
		return f.ReviewFinalizedCampaign(ctx, campaign, cost)
	}, nil
}

func (f *fakeCampaignReviewFlow) await(t *testing.T) finalizedReviewCall {
	t.Helper()
	select {
	case call := <-f.calls:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("dispatched review was never invoked")
		return finalizedReviewCall{}
	}
}

func finalizedCampaignFixture() models.Campaign {
	campaign := models.Campaign{
		UUID:   uuid.New(),
		Status: models.CampaignStatusWaitingForApproval,
	}
	campaign.ID = 42
	return campaign
}

func TestDispatchFinalizedCampaignReviewRunsPipeline(t *testing.T) {
	flow := newFakeCampaignReviewFlow(nil)
	subject := &CampaignFlowImpl{}
	subject.SetCampaignReviewFlow(flow, true)

	campaign := finalizedCampaignFixture()
	run, _ := subject.reviewFlow.PrepareFinalizedCampaignReview(context.Background(), &campaign, 1_500_000)
	subject.campaignRepo = &previewTestCampaignRepo{campaign: &campaign}
	go subject.notifyAfterFinalization(campaign, run)

	call := flow.await(t)
	if call.campaign == nil {
		t.Fatal("review received a nil campaign")
	}
	if call.campaign.ID != campaign.ID {
		t.Fatalf("review campaign ID = %d, want %d", call.campaign.ID, campaign.ID)
	}
	if call.campaign.Status != models.CampaignStatusWaitingForApproval {
		t.Fatalf("review campaign status = %q, want %q", call.campaign.Status, models.CampaignStatusWaitingForApproval)
	}
	if call.totalCost != 1_500_000 {
		t.Fatalf("review total cost = %d, want %d", call.totalCost, 1_500_000)
	}
	if _, ok := call.ctx.Deadline(); !ok {
		t.Fatal("detached review context has no deadline")
	}
}

func TestDispatchFinalizedCampaignReviewSwallowsStageFailure(t *testing.T) {
	previousWriter := log.Writer()
	logs := &lockedBuffer{}
	log.SetOutput(logs)
	defer log.SetOutput(previousWriter)

	flow := newFakeCampaignReviewFlow(errors.New("provider exploded"))
	subject := &CampaignFlowImpl{}
	subject.SetCampaignReviewFlow(flow, true)

	// A failed review must stay invisible to finalization: the campaign is
	// already persisted and the administrator still resolves it manually.
	campaign := finalizedCampaignFixture()
	run, _ := subject.reviewFlow.PrepareFinalizedCampaignReview(context.Background(), &campaign, 900_000)
	subject.campaignRepo = &previewTestCampaignRepo{campaign: &campaign}
	go subject.notifyAfterFinalization(campaign, run)

	flow.await(t)
	if !waitForLogContaining(logs, "campaign review failed for campaign 42", 2*time.Second) {
		t.Fatalf("review failure was not logged, logs = %q", logs.String())
	}
}

func TestDispatchFinalizedCampaignReviewWithoutPipelineIsNoop(t *testing.T) {
	subject := CampaignFlowImpl{}
	subject.notifyAfterFinalization(finalizedCampaignFixture(), nil)
}

// lockedBuffer collects log output from a background goroutine. Log writes and
// test reads would otherwise race on the same buffer.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitForLogContaining waits for a background goroutine to append a log line.
func waitForLogContaining(logs *lockedBuffer, substring string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if strings.Contains(logs.String(), substring) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPreviewOnlyConfigurationLeavesFinalizedReviewDisabled(t *testing.T) {
	flow := &previewTestReviewFlow{}
	subject := &CampaignFlowImpl{}
	subject.SetCampaignReviewFlow(flow, false)
	subject.SetCampaignReviewPreviewGate(config.CampaignReviewConfig{TestEnabled: true}, &fakeCampaignTestPreviewRepo{})
	if subject.reviewFlow != nil {
		t.Fatal("preview-only configuration installed a finalized reviewer")
	}
	campaign := finalizedCampaignFixture()
	_, err := subject.reviewCampaignTestPreview(context.Background(), &campaign, campaignTestPreviewPreparation{Body: "test"})
	if err != nil || flow.calls != 1 {
		t.Fatalf("preview calls = %d, err = %v", flow.calls, err)
	}
}

func TestFinalizedReviewSendsPendingAlertOnlyWhileAwaitingApproval(t *testing.T) {
	for _, tc := range []struct {
		name     string
		progress models.CampaignReviewProgress
		status   models.CampaignStatus
		pending  bool
	}{
		{"auto-approved", models.CampaignReviewProgressApproved, models.CampaignStatusApproved, false},
		{"manual handoff", models.CampaignReviewProgressManualReview, models.CampaignStatusWaitingForApproval, true},
		{"resolved during review", models.CampaignReviewProgressManualReview, models.CampaignStatusRejected, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := finalizedCampaignFixture()
			current := c
			current.Status = tc.status
			bale := &businessAdminNotifier{calls: make(chan string, 1)}
			s := &CampaignFlowImpl{campaignRepo: &previewTestCampaignRepo{campaign: &current}, adminNotifier: bale}
			s.notifyAfterFinalization(c, func(context.Context) (*models.CampaignReview, error) {
				return &models.CampaignReview{Progress: tc.progress}, nil
			})
			if tc.pending {
				expectAdminMessage(t, bale.calls, "pending approval")
				return
			}
			select {
			case msg := <-bale.calls:
				t.Fatalf("unexpected notification %q", msg)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}
