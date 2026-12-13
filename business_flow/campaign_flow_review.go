package businessflow

import (
	"context"
	"log"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

// campaignReviewFinalizationTimeout bounds the detached review that follows a
// finalized campaign. It is deliberately longer than a single AI provider call
// (CAMPAIGN_REVIEW_OPENAI_TIMEOUT) because the AI stage may only start after the
// algorithmic stage passes, and it still guarantees that a stuck provider
// cannot keep the review goroutine alive forever.
const campaignReviewFinalizationTimeout = 2 * time.Minute

// SetCampaignReviewFlow wires the review pipeline that runs after a campaign is
// finalized. It must be called before the flow is used. Without it,
// finalization keeps its previous behaviour: the customer sees the campaign
// waiting for approval and no review row is created.
func (s *CampaignFlowImpl) SetCampaignReviewFlow(flow CampaignReviewFlow) {
	s.reviewFlow = flow
}

// SetCampaignReviewPreviewGate enables automatic review of campaign test
// sends. When enabled, every test send must present an Idempotency-Key and may
// reach a provider only after the exact rendered preview body is approved. The
// preview attempt repository is separate from the regular campaign review row,
// so a test send never changes campaign status, approval progress, or the
// notification outbox.
func (s *CampaignFlowImpl) SetCampaignReviewPreviewGate(
	enabled bool,
	repo repository.CampaignReviewPreviewAttemptRepository,
) {
	s.previewReviewEnabled = enabled
	s.previewAttemptRepo = repo
}

// dispatchFinalizedCampaignReview records the review of the campaign that this
// request just finalized. It returns immediately: the campaign is already
// persisted as waiting for approval with its budget reserved, so finalization
// never waits for a stage and never fails because of one. The review row is
// unique per campaign, so a concurrent or repeated dispatch reuses the existing
// review instead of scoring the campaign twice.
func (s *CampaignFlowImpl) dispatchFinalizedCampaignReview(campaign models.Campaign, totalCost uint64) {
	if s == nil || s.reviewFlow == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), campaignReviewFinalizationTimeout)
		defer cancel()
		if _, err := s.reviewFlow.ReviewFinalizedCampaign(ctx, &campaign, totalCost); err != nil {
			log.Printf("campaign review failed for campaign %d: %v", campaign.ID, err)
		}
	}()
}

// ReviewBilledFactors reads the actual finalization reservation, never a later
// price configuration. Missing or invalid factors remain unavailable.
func (s *CampaignFlowImpl) ReviewBilledFactors(ctx context.Context, campaignID uint) (*float64, *float64) {
	if s == nil || s.transactionRepo == nil {
		return nil, nil
	}
	reader, ok := s.transactionRepo.(repository.CampaignBilledPriceFactorReader)
	if !ok {
		return nil, nil
	}
	line, segment, err := reader.CampaignBilledPriceFactors(ctx, campaignID)
	if err != nil {
		return nil, nil
	}
	return line, segment
}
