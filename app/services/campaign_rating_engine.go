package services

import (
	"context"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

// CampaignRatingEngine produces the algorithmic campaign review decision.
// Rules and additive scoring live behind this interface so the review
// orchestrator never depends on a specific scoring policy.
type CampaignRatingEngine interface {
	Evaluate(ctx context.Context, input models.CampaignReviewInput) (models.CampaignReviewAlgorithmicResult, error)
}

const campaignRatingUnconfiguredExplanation = "algorithmic campaign rating rules are not configured"

// UnconfiguredCampaignRatingEngine is the deployed skeleton: no rules exist
// yet, so every campaign is reported as unconfigured and routed to manual
// review. It never fabricates a suspiciousness score.
type UnconfiguredCampaignRatingEngine struct{}

// NewUnconfiguredCampaignRatingEngine returns the placeholder rating engine.
func NewUnconfiguredCampaignRatingEngine() CampaignRatingEngine {
	return UnconfiguredCampaignRatingEngine{}
}

// compile-time guard: the placeholder engine satisfies the rating contract.
var _ CampaignRatingEngine = UnconfiguredCampaignRatingEngine{}

// Evaluate reports the stage as unconfigured. It performs no I/O and cannot
// fail, so a missing ruleset is never reported as a runtime error.
func (UnconfiguredCampaignRatingEngine) Evaluate(_ context.Context, _ models.CampaignReviewInput) (models.CampaignReviewAlgorithmicResult, error) {
	return models.CampaignReviewAlgorithmicResult{
		Decision:       models.ReviewUnconfigured,
		Classification: models.ReviewUnconfigured.Classification(),
		Explanation:    campaignRatingUnconfiguredExplanation,
	}, nil
}
