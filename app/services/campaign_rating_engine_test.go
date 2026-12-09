package services

import (
	"context"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestUnconfiguredCampaignRatingEngineReportsUnconfigured(t *testing.T) {
	result, err := NewUnconfiguredCampaignRatingEngine().Evaluate(context.Background(), models.CampaignReviewInput{CampaignID: 42})
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
	if result.Classification != models.CampaignReviewClassificationUnclassified {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationUnclassified)
	}
	if result.SuspiciousnessScore != nil {
		t.Fatalf("SuspiciousnessScore = %v, want nil (the skeleton must not fabricate a score)", *result.SuspiciousnessScore)
	}
	if len(result.RuleContributions) != 0 {
		t.Fatalf("RuleContributions = %v, want none", result.RuleContributions)
	}
	if result.Error != nil {
		t.Fatalf("Error = %v, want nil (unconfigured is not a runtime failure)", result.Error)
	}
	if result.Explanation == "" {
		t.Fatal("Explanation is empty, want a reason for the manual-review routing")
	}
}

// stubCampaignRatingEngine proves the interface lets test implementations report
// pass, suspicious, and error independently.
type stubCampaignRatingEngine struct {
	result models.CampaignReviewAlgorithmicResult
	err    error
}

func (s stubCampaignRatingEngine) Evaluate(_ context.Context, _ models.CampaignReviewInput) (models.CampaignReviewAlgorithmicResult, error) {
	return s.result, s.err
}

func TestCampaignRatingEngineContractCoversEveryOutcome(t *testing.T) {
	score := 87.5
	cases := []struct {
		name      string
		engine    CampaignRatingEngine
		want      models.ReviewDecision
		wantErr   bool
		wantScore *float64
	}{
		{
			name:      "pass",
			engine:    stubCampaignRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass, Classification: models.ReviewPass.Classification(), SuspiciousnessScore: &score}},
			want:      models.ReviewPass,
			wantScore: &score,
		},
		{
			name:   "suspicious",
			engine: stubCampaignRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewSuspicious, Classification: models.ReviewSuspicious.Classification()}},
			want:   models.ReviewSuspicious,
		},
		{
			name:    "runtime error",
			engine:  stubCampaignRatingEngine{err: errors.New("rule evaluation failed")},
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := tc.engine.Evaluate(context.Background(), models.CampaignReviewInput{CampaignID: 1})
			if tc.wantErr {
				if err == nil {
					t.Fatal("Evaluate() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Evaluate() error = %v", err)
			}
			if result.Decision != tc.want {
				t.Fatalf("Decision = %q, want %q", result.Decision, tc.want)
			}
			if tc.wantScore != nil {
				if result.SuspiciousnessScore == nil || *result.SuspiciousnessScore != *tc.wantScore {
					t.Fatalf("SuspiciousnessScore = %v, want %v", result.SuspiciousnessScore, *tc.wantScore)
				}
			}
		})
	}
}
