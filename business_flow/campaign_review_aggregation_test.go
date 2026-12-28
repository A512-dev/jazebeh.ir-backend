package businessflow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func campaignReviewAggregationInput() models.CampaignReviewInput {
	destination := "https://shop.example/customer/{uid}"
	return models.CampaignReviewInput{
		DestinationPolicyBrands: []string{"acme"}, CampaignID: 41,
		ReviewType:          "regular",
		DestinationTemplate: &destination,
	}
}

func campaignReviewTestCriterion(code, status string, points int) models.CampaignReviewCriterion {
	return models.CampaignReviewCriterion{
		Code:        code,
		Source:      services.CampaignReviewCriterionSourceCode,
		Status:      status,
		Description: code + " description",
		Points:      points,
	}
}

func TestCampaignReviewAIRequired(t *testing.T) {
	input := campaignReviewAggregationInput()
	cases := []struct {
		name string
		code models.CampaignReviewAlgorithmicResult
		in   models.CampaignReviewInput
		want bool
	}{
		{"clean pass", campaignReviewTestCodePass(), input, true},
		{"scoring below three", campaignReviewTestCodePass(campaignReviewTestCriterion("S01", "matched", 1)), input, true},
		{"scoring at three", campaignReviewTestCodePass(campaignReviewTestCriterion("S02", "matched", 3)), input, false},
		{"immediate code match", campaignReviewTestCodePass(campaignReviewTestCriterion("R05", "matched", 0)), input, false},
		{"suspicious decision", models.CampaignReviewAlgorithmicResult{Decision: models.ReviewSuspicious, DeterministicComplete: true}, input, false},
		{"incomplete facts", models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}, input, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := campaignReviewAIRequired(tc.in, tc.code); got != tc.want {
				t.Fatalf("campaignReviewAIRequired() = %v, want %v", got, tc.want)
			}
		})
	}

	withDiagnostics := input
	withDiagnostics.PreparationDiagnostics = []models.CampaignReviewStageError{{Code: "ACCOUNT_UNAVAILABLE"}}
	if campaignReviewAIRequired(withDiagnostics, campaignReviewTestCodePass()) {
		t.Fatal("diagnostics must block the AI stage")
	}
}

func TestAggregateCampaignReviewApprovesBelowThreshold(t *testing.T) {
	code := campaignReviewTestCodePass(campaignReviewTestCriterion("S01", "matched", 1))
	ai := models.CampaignReviewAIResult{
		Findings: campaignReviewTestFindings("", ""),
		Decision: models.ReviewPass,
	}
	outcome := aggregateCampaignReview(campaignReviewAggregationInput(), code, ai, true)

	if outcome.Result != models.CampaignReviewFinalResultApproved || !outcome.Complete {
		t.Fatalf("result/completeness = %q/%v, want approved/true", outcome.Result, outcome.Complete)
	}
	if outcome.TotalPoints != 1 {
		t.Fatalf("total points = %d, want 1", outcome.TotalPoints)
	}
	assertCampaignReviewCriterion(t, outcome.Criteria, "S01", "matched", 1)
	assertCampaignReviewCriterion(t, outcome.Criteria, "S03", "clear", 0)
	assertCampaignReviewCriterion(t, outcome.Criteria, "S04", "clear", 0)
}

func TestAggregateCampaignReviewScoresS03AndS04(t *testing.T) {
	ai := models.CampaignReviewAIResult{
		Findings: campaignReviewTestFindingsForBrands(nil, nil, true, "", ""),
		Decision: models.ReviewPass,
	}
	outcome := aggregateCampaignReview(campaignReviewAggregationInput(), campaignReviewTestCodePass(), ai, true)

	if outcome.Result != models.CampaignReviewFinalResultSuspicious || !outcome.Complete {
		t.Fatalf("result/completeness = %q/%v, want suspicious/true", outcome.Result, outcome.Complete)
	}
	if outcome.TotalPoints != 3 {
		t.Fatalf("total points = %d, want 3", outcome.TotalPoints)
	}
	assertCampaignReviewCriterion(t, outcome.Criteria, "S03", "matched", 1)
	assertCampaignReviewCriterion(t, outcome.Criteria, "S04", "matched", 2)
	if !strings.Contains(outcome.Explanation, "S03") || !strings.Contains(outcome.Explanation, "S04") {
		t.Fatalf("explanation = %q, want both scoring criteria", outcome.Explanation)
	}
}

func TestAggregateCampaignReviewImmediateAIMatch(t *testing.T) {
	ai := models.CampaignReviewAIResult{
		Findings: campaignReviewTestFindings("A01", "Ali"),
		Decision: models.ReviewSuspicious,
	}
	outcome := aggregateCampaignReview(campaignReviewAggregationInput(), campaignReviewTestCodePass(), ai, true)

	if outcome.Result != models.CampaignReviewFinalResultSuspicious || !outcome.Complete {
		t.Fatalf("result/completeness = %q/%v, want suspicious/true", outcome.Result, outcome.Complete)
	}
	if outcome.TotalPoints != 0 {
		t.Fatalf("total points = %d, want 0: immediate matches carry no points", outcome.TotalPoints)
	}
	assertCampaignReviewCriterion(t, outcome.Criteria, "A01", "matched", 0)
}

func TestAggregateCampaignReviewTechnicalFailurePreservesCodeFindings(t *testing.T) {
	code := campaignReviewTestCodePass(campaignReviewTestCriterion("S01", "matched", 1))
	ai := models.CampaignReviewAIResult{
		Decision: models.ReviewUnconfigured,
		Error:    &models.CampaignReviewStageError{Code: "AI_ERROR", Message: "provider unavailable"},
	}
	outcome := aggregateCampaignReview(campaignReviewAggregationInput(), code, ai, true)

	if outcome.Result != models.CampaignReviewFinalResultSuspicious || outcome.Complete {
		t.Fatalf("result/completeness = %q/%v, want suspicious/false", outcome.Result, outcome.Complete)
	}
	if outcome.TotalPoints != 1 {
		t.Fatalf("total points = %d, want only the code point", outcome.TotalPoints)
	}
	assertCampaignReviewCriterion(t, outcome.Criteria, "S01", "matched", 1)
	for _, code := range []string{"A01", "A02", "A03", "S03", "S04"} {
		assertCampaignReviewCriterion(t, outcome.Criteria, code, "unavailable", 0)
	}
	if !strings.Contains(outcome.Explanation, "AI stage failed") || !strings.Contains(outcome.Explanation, "technical") {
		t.Fatalf("explanation = %q, want a technical reason", outcome.Explanation)
	}
}

func TestAggregateCampaignReviewLeavesAIUnevaluatedWhenCodeBlocks(t *testing.T) {
	code := models.CampaignReviewAlgorithmicResult{
		Criteria:              []models.CampaignReviewCriterion{campaignReviewTestCriterion("R05", "matched", 0)},
		Decision:              models.ReviewSuspicious,
		DeterministicComplete: true,
	}
	outcome := aggregateCampaignReview(campaignReviewAggregationInput(), code, models.CampaignReviewAIResult{}, false)

	if outcome.Result != models.CampaignReviewFinalResultSuspicious || !outcome.Complete {
		t.Fatalf("result/completeness = %q/%v, want suspicious/true", outcome.Result, outcome.Complete)
	}
	for _, code := range []string{"A01", "A02", "A03", "S03", "S04"} {
		assertCampaignReviewCriterion(t, outcome.Criteria, code, "not_evaluated", 0)
	}
}

func TestAggregateCampaignReviewIncompleteCodeIsTechnical(t *testing.T) {
	code := models.CampaignReviewAlgorithmicResult{
		Decision:              models.ReviewUnconfigured,
		DeterministicComplete: false,
	}
	outcome := aggregateCampaignReview(campaignReviewAggregationInput(), code, models.CampaignReviewAIResult{}, false)

	if outcome.Result != models.CampaignReviewFinalResultSuspicious || outcome.Complete {
		t.Fatalf("result/completeness = %q/%v, want suspicious/false", outcome.Result, outcome.Complete)
	}
	if outcome.TotalPoints != 0 {
		t.Fatalf("total points = %d, want 0", outcome.TotalPoints)
	}
	if !strings.Contains(outcome.Explanation, "algorithmic") {
		t.Fatalf("explanation = %q, want the algorithmic technical reason", outcome.Explanation)
	}
}

func TestAggregateCampaignReviewS04NotApplicableWithoutDestination(t *testing.T) {
	input := campaignReviewAggregationInput()
	input.DestinationTemplate = nil
	ai := models.CampaignReviewAIResult{
		Findings: campaignReviewTestFindingsForBrands([]string{"Acme"}, nil, false, "", ""),
		Decision: models.ReviewPass,
	}
	outcome := aggregateCampaignReview(input, campaignReviewTestCodePass(), ai, true)

	assertCampaignReviewCriterion(t, outcome.Criteria, "S04", "not_applicable", 0)
	if outcome.Result != models.CampaignReviewFinalResultApproved {
		t.Fatalf("result = %q, want approved", outcome.Result)
	}
}

func assertCampaignReviewCriterion(
	t *testing.T,
	criteria []models.CampaignReviewCriterion,
	code, status string,
	points int,
) models.CampaignReviewCriterion {
	t.Helper()
	for _, criterion := range criteria {
		if criterion.Code == code {
			if criterion.Status != status || criterion.Points != points {
				t.Fatalf("%s = %s/%d, want %s/%d", code, criterion.Status, criterion.Points, status, points)
			}
			return criterion
		}
	}
	encoded, _ := json.Marshal(criteria)
	t.Fatalf("criterion %s missing from %s", code, encoded)
	return models.CampaignReviewCriterion{}
}
